package matrix

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/crypto"
	"maunium.net/go/mautrix/crypto/verificationhelper"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// VerificationStage mirrors the interactive SAS flow. The panel only ever
// reads a detached snapshot, so the UI can show the emoji list without ever
// touching Olm state or the verification helper.
type VerificationStage string

const (
	VerifyIdle      VerificationStage = ""
	VerifyRequested VerificationStage = "requested"
	VerifyReady     VerificationStage = "ready"
	VerifyEmoji     VerificationStage = "emoji"
	VerifyDone      VerificationStage = "done"
	VerifyCancelled VerificationStage = "cancelled"
)

// VerificationState is a copy of the active transaction for the UI.
type VerificationState struct {
	Stage       VerificationStage
	TxnID       string
	Peer        string
	PeerDevice  string
	Emojis      []rune
	EmojiNames  []string
	Decimals    []int
	SupportsSAS bool
	Reason      string
}

// VerificationManager adapts mautrix's verificationhelper to our own /sync
// loop. The helper expects a mautrix Syncer; we feed it the same /sync bytes
// the OlmMachine already consumed, so no second polling loop is needed.
type VerificationManager struct {
	mu         sync.RWMutex
	helper     *verificationhelper.VerificationHelper
	syncer     *mautrix.DefaultSyncer
	mach       *crypto.OlmMachine
	state      VerificationState
	changed    func()
	ensureKeys func(context.Context)
}

var _ verificationhelper.RequiredCallbacks = (*VerificationManager)(nil)
var _ verificationhelper.ShowSASCallbacks = (*VerificationManager)(nil)
var _ mautrix.CryptoHelper = (*mautrixCryptoAdapter)(nil)

// mautrixCryptoAdapter exposes our OlmMachine through the interface the
// mautrix client expects. Only the verification helper's in-room request
// path uses Encrypt; decryption and key requests keep going through our own
// Crypto/Store pipeline.
type mautrixCryptoAdapter struct {
	mach   *crypto.OlmMachine
	userID id.UserID
}

func (a *mautrixCryptoAdapter) Init(context.Context) error { return nil } // already loaded by NewCrypto
func (a *mautrixCryptoAdapter) Encrypt(ctx context.Context, roomID id.RoomID, evType event.Type, content any) (*event.EncryptedEventContent, error) {
	return a.mach.EncryptMegolmEvent(ctx, roomID, evType, content)
}
func (a *mautrixCryptoAdapter) Decrypt(ctx context.Context, evt *event.Event) (*event.Event, error) {
	return a.mach.DecryptMegolmEvent(ctx, evt)
}
func (a *mautrixCryptoAdapter) WaitForSession(ctx context.Context, roomID id.RoomID,
	senderKey id.SenderKey, sessionID id.SessionID, timeout time.Duration) bool {
	return a.mach.WaitForSession(ctx, roomID, senderKey, sessionID, timeout)
}
func (a *mautrixCryptoAdapter) RequestSession(ctx context.Context, roomID id.RoomID,
	senderKey id.SenderKey, sessionID id.SessionID, userID id.UserID, deviceID id.DeviceID) {
	if deviceID == "" {
		deviceID = "*"
	}
	_ = a.mach.SendRoomKeyRequest(ctx, roomID, senderKey, sessionID, "",
		map[id.UserID][]id.DeviceID{userID: {deviceID}, a.userID: {"*"}})
}

func newVerificationManager(ctx context.Context, mc *mautrix.Client, mach *crypto.OlmMachine,
	onChange func(), ensureKeys func(context.Context)) (*VerificationManager, error) {
	syncer := mautrix.NewDefaultSyncer()
	mc.Syncer = syncer
	mc.Crypto = &mautrixCryptoAdapter{mach: mach, userID: mc.UserID}
	v := &VerificationManager{syncer: syncer, mach: mach, changed: onChange, ensureKeys: ensureKeys}
	v.helper = verificationhelper.NewVerificationHelper(mc, mach, nil, v, false, false, true)
	if err := v.helper.Init(ctx); err != nil {
		return nil, fmt.Errorf("初始化交互式验证失败: %w", err)
	}
	return v, nil
}

func (v *VerificationManager) update(fn func(*VerificationState)) {
	v.mu.Lock()
	fn(&v.state)
	v.mu.Unlock()
	if v.changed != nil {
		v.changed()
	}
}

func (v *VerificationManager) Snapshot() VerificationState {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := v.state
	out.Emojis = append([]rune(nil), out.Emojis...)
	out.EmojiNames = append([]string(nil), out.EmojiNames...)
	out.Decimals = append([]int(nil), out.Decimals...)
	return out
}

// Dispatch forwards a /sync response to the verification event handlers.
func (v *VerificationManager) Dispatch(ctx context.Context, resp *mautrix.RespSync, since string) {
	if v == nil || resp == nil {
		return
	}
	_ = v.syncer.ProcessResponse(ctx, resp, since)
}

func (v *VerificationManager) VerificationRequested(_ context.Context,
	txnID id.VerificationTransactionID, from id.UserID, fromDevice id.DeviceID) {
	v.update(func(s *VerificationState) {
		*s = VerificationState{
			Stage: VerifyRequested, TxnID: string(txnID),
			Peer: string(from), PeerDevice: string(fromDevice),
		}
	})
}

func (v *VerificationManager) VerificationReady(_ context.Context,
	txnID id.VerificationTransactionID, otherDeviceID id.DeviceID,
	supportsSAS, _ bool, _ *verificationhelper.QRCode) {
	v.update(func(s *VerificationState) {
		s.Stage, s.TxnID = VerifyReady, string(txnID)
		s.PeerDevice, s.SupportsSAS = string(otherDeviceID), supportsSAS
	})
}

func (v *VerificationManager) VerificationCancelled(_ context.Context,
	txnID id.VerificationTransactionID, code event.VerificationCancelCode, reason string) {
	v.update(func(s *VerificationState) {
		s.Stage, s.TxnID = VerifyCancelled, string(txnID)
		s.Reason = strings.TrimSpace(reason)
		if s.Reason == "" {
			s.Reason = string(code)
		}
	})
}

func (v *VerificationManager) VerificationDone(_ context.Context,
	txnID id.VerificationTransactionID, _ event.VerificationMethod) {
	v.update(func(s *VerificationState) {
		s.Stage, s.TxnID, s.Reason = VerifyDone, string(txnID), ""
	})
}

func (v *VerificationManager) ShowSAS(_ context.Context, txnID id.VerificationTransactionID,
	emojis []rune, descriptions []string, decimals []int) {
	v.update(func(s *VerificationState) {
		s.Stage, s.TxnID = VerifyEmoji, string(txnID)
		s.Emojis = append([]rune(nil), emojis...)
		s.EmojiNames = append([]string(nil), descriptions...)
		s.Decimals = append([]int(nil), decimals...)
	})
}

func (v *VerificationManager) txn(s VerificationState) id.VerificationTransactionID {
	return id.VerificationTransactionID(s.TxnID)
}

// refreshPeerKeys re-queries /keys/query before each verification step.
// GetCrossSigningPublicKeys trusts the first cached master key, so a device
// that cached an older master key (for example after cross-signing was reset)
// would reject the MAC with "unknown key ID". FetchKeys stores the current
// master/self-signing/user-signing keys and the current device list.
func (v *VerificationManager) refreshPeerKeys(ctx context.Context, userID string) {
	if v.ensureKeys != nil {
		v.ensureKeys(ctx)
	}
	if userID == "" || v.mach == nil {
		return
	}
	_, _ = v.mach.FetchKeys(ctx, []id.UserID{id.UserID(userID)}, true)
}

func (v *VerificationManager) Start(ctx context.Context, userID string) error {
	if userID == "" {
		return fmt.Errorf("先指定要验证的用户")
	}
	v.refreshPeerKeys(ctx, userID)
	txn, err := v.helper.StartVerification(ctx, id.UserID(userID))
	if err != nil {
		return err
	}
	v.update(func(s *VerificationState) {
		*s = VerificationState{Stage: VerifyRequested, TxnID: string(txn), Peer: userID}
	})
	return nil
}

func (v *VerificationManager) StartInRoom(ctx context.Context, roomID, userID string) error {
	v.refreshPeerKeys(ctx, userID)
	txn, err := v.helper.StartInRoomVerification(ctx, id.RoomID(roomID), id.UserID(userID))
	if err != nil {
		return err
	}
	v.update(func(s *VerificationState) {
		*s = VerificationState{Stage: VerifyRequested, TxnID: string(txn), Peer: userID}
	})
	return nil
}

func (v *VerificationManager) Accept(ctx context.Context) error {
	s := v.Snapshot()
	v.refreshPeerKeys(ctx, s.Peer)
	return v.helper.AcceptVerification(ctx, v.txn(s))
}

func (v *VerificationManager) BeginSAS(ctx context.Context) error {
	s := v.Snapshot()
	v.refreshPeerKeys(ctx, s.Peer)
	return v.helper.StartSAS(ctx, v.txn(s))
}

func (v *VerificationManager) Confirm(ctx context.Context) error {
	s := v.Snapshot()
	v.refreshPeerKeys(ctx, s.Peer)
	return v.helper.ConfirmSAS(ctx, v.txn(s))
}

func (v *VerificationManager) Cancel(ctx context.Context) error {
	s := v.Snapshot()
	if s.TxnID == "" {
		return nil
	}
	return v.helper.CancelVerification(ctx, v.txn(s), event.VerificationCancelCodeUser, "用户取消验证")
}

func (v *VerificationManager) Dismiss(ctx context.Context) {
	s := v.Snapshot()
	if s.TxnID == "" {
		return
	}
	if v.helper != nil {
		_ = v.helper.DismissVerification(ctx, v.txn(s))
	}
	v.update(func(st *VerificationState) { *st = VerificationState{} })
}
