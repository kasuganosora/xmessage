package matrix

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"

	"github.com/rs/zerolog"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/crypto"
	"maunium.net/go/mautrix/crypto/attachment"
	"maunium.net/go/mautrix/crypto/goolm"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// Crypto owns the Olm/Megolm machine. It is the only component that knows
// about encryption; the transport, store and UI stay crypto-agnostic apart
// from the decrypt hook installed on Store.
//
// The goolm backend is pure Go, so no libolm/cgo is needed on any platform.
type Crypto struct {
	machine      *crypto.OlmMachine
	client       *mautrix.Client
	store        *fileStore
	path         string
	verification *VerificationManager

	mu          sync.RWMutex
	rooms       map[id.RoomID]bool
	members     map[id.RoomID]map[id.UserID]bool
	users       map[id.UserID][]id.RoomID
	lastErr     string // last decryption failure, for diagnostics and the UI
	recoveryKey string // SSSS recovery key, memory only; never persisted
	password    string // in-memory password for UIA, never persisted
}

// LastDecryptError returns the most recent decryption failure reason. An
// empty string means everything received so far was decryptable.
func (cr *Crypto) LastDecryptError() string {
	cr.mu.RLock()
	defer cr.mu.RUnlock()
	return cr.lastErr
}

func (cr *Crypto) setDecryptError(err error) {
	cr.mu.Lock()
	cr.lastErr = err.Error()
	cr.mu.Unlock()
}

var goolmOnce sync.Once

// CryptoStorePath derives a per-account, per-device state file. Hashing the
// identity keeps user and device IDs out of filenames, and a new device
// never inherits another device's Olm account.
func CryptoStorePath(userID, deviceID string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(userID + "\x00" + deviceID))
	return filepath.Join(dir, "matrix-client", "crypto", hex.EncodeToString(sum[:12])+".json"), nil
}

// NewCrypto initialises E2EE for one device. It must run before the first
// /sync so that to-device room keys are not delivered unprocessed.
func NewCrypto(ctx context.Context, c *Client, s *Store, deviceID, statePath string) (*Crypto, error) {
	goolmOnce.Do(goolm.Register)
	base, err := url.Parse(c.Server)
	if err != nil {
		return nil, err
	}
	if c.UserID == "" || deviceID == "" {
		return nil, fmt.Errorf("加密初始化缺少 user_id 或 device_id")
	}
	fs, err := newFileStore(statePath)
	if err != nil {
		return nil, err
	}
	mc := &mautrix.Client{
		HomeserverURL: base,
		UserID:        id.UserID(c.UserID),
		DeviceID:      id.DeviceID(deviceID),
		AccessToken:   c.Token,
		Client:        c.HTTP,
		Log:           zerolog.New(os.Stderr).Level(zerolog.WarnLevel),
	}
	cr := &Crypto{
		client: mc, store: fs, path: statePath, password: c.Password,
		rooms:   make(map[id.RoomID]bool),
		members: make(map[id.RoomID]map[id.UserID]bool),
		users:   make(map[id.UserID][]id.RoomID),
	}
	log := zerolog.New(os.Stderr).Level(zerolog.WarnLevel)
	cr.machine = crypto.NewOlmMachine(mc, &log, fs, cr)
	// The decrypt hook runs while the Store holds its lock. Device lookups
	// during decryption must therefore never fall back to a network fetch.
	cr.machine.DisableDecryptKeyFetching = true
	// Load() creates a fresh Olm account in memory when the state file has
	// none, but does not persist it: only ShareKeys calls PutAccount. A
	// homeserver can report a healthy one-time-key count for a long time, so
	// waiting for /sync to cross the refill threshold would leave the account
	// unsaved. Every restart would then invent a different identity key while
	// the server still advertises the original one, and to-device room keys
	// would be undecryptable ("no ciphertext for this device").
	stored, err := fs.GetAccount(ctx)
	if err != nil {
		return nil, err
	}
	if err := cr.machine.Load(ctx); err != nil {
		return nil, fmt.Errorf("加载 olm account 失败: %w", err)
	}
	if stored == nil {
		if err := cr.machine.ShareKeys(ctx, 0); err != nil {
			return nil, fmt.Errorf("上传设备密钥失败: %w", err)
		}
	}
	if err := cr.machine.FlushStore(ctx); err != nil {
		return nil, err
	}
	// Interactive SAS uses the same /sync bytes: the helper receives events
	// through a mautrix DefaultSyncer that our loop feeds explicitly.
	vm, err := newVerificationManager(ctx, mc, cr.machine, s.SignalChanged, cr.ensureCrossSigningKeys)
	if err != nil {
		return nil, err
	}
	cr.verification = vm
	s.SetDecryptor(cr.Decrypt)
	return cr, nil
}

// RoomEncrypted reports whether the room has an m.room.encryption state event.
func (cr *Crypto) RoomEncrypted(roomID string) bool {
	cr.mu.RLock()
	defer cr.mu.RUnlock()
	return cr.rooms[id.RoomID(roomID)]
}

// ProcessSync consumes the same /sync bytes the store will fold. It must run
// before ApplySync: to-device events carry the Megolm session keys needed to
// decrypt the timeline in that very response.
func (cr *Crypto) ProcessSync(ctx context.Context, resp *SyncResponse, since string) {
	if resp == nil || len(resp.Raw) == 0 {
		return
	}
	cr.absorbState(resp)
	var full mautrix.RespSync
	if err := json.Unmarshal(resp.Raw, &full); err != nil {
		return
	}
	cr.machine.ProcessSyncResponse(ctx, &full, since)
	cr.verification.Dispatch(ctx, &full, since)
	_ = cr.machine.FlushStore(ctx)
}

func (cr *Crypto) absorbState(resp *SyncResponse) {
	cr.mu.Lock()
	defer cr.mu.Unlock()
	for roomID, joined := range resp.Rooms.Join {
		rid := id.RoomID(roomID)
		set := cr.members[rid]
		if set == nil {
			set = make(map[id.UserID]bool)
			cr.members[rid] = set
		}
		// With lazy_load_members, membership events often arrive only on
		// the timeline. Both sources must feed the device share list, or
		// ShareGroupSession would encrypt for nobody but ourselves.
		events := append(append([]Event(nil), joined.State.Events...), joined.Timeline.Events...)
		for _, ev := range events {
			switch ev.Type {
			case "m.room.encryption":
				cr.rooms[rid] = true
			case "m.room.member":
				if ev.StateKey == nil {
					continue
				}
				u := id.UserID(*ev.StateKey)
				if ev.stringField("membership") == "join" {
					set[u] = true
				} else {
					delete(set, u)
				}
			}
		}
	}
	cr.users = make(map[id.UserID][]id.RoomID)
	for rid, set := range cr.members {
		if !cr.rooms[rid] {
			continue
		}
		for u := range set {
			cr.users[u] = append(cr.users[u], rid)
		}
	}
}

// IsEncrypted implements crypto.StateStore.
func (cr *Crypto) IsEncrypted(_ context.Context, roomID id.RoomID) (bool, error) {
	cr.mu.RLock()
	defer cr.mu.RUnlock()
	return cr.rooms[roomID], nil
}

func (cr *Crypto) GetEncryptionEvent(_ context.Context, _ id.RoomID) (*event.EncryptionEventContent, error) {
	return &event.EncryptionEventContent{Algorithm: id.AlgorithmMegolmV1}, nil
}

func (cr *Crypto) GetHistoryVisibility(_ context.Context, _ id.RoomID) (*event.HistoryVisibilityEventContent, error) {
	return &event.HistoryVisibilityEventContent{HistoryVisibility: event.HistoryVisibilityShared}, nil
}

func (cr *Crypto) FindSharedRooms(_ context.Context, userID id.UserID) ([]id.RoomID, error) {
	cr.mu.RLock()
	defer cr.mu.RUnlock()
	return append([]id.RoomID(nil), cr.users[userID]...), nil
}

// Decrypt is the Store's decrypt hook. It is called under Store.mu, so it
// must never call back into Store; it only touches crypto state.
func (cr *Crypto) Decrypt(roomID string, ev Event) (Event, bool) {
	raw, err := json.Marshal(ev.Content)
	if err != nil {
		return ev, false
	}
	wrapped := &event.Event{
		Type: event.EventEncrypted, RoomID: id.RoomID(roomID),
		ID: id.EventID(ev.EventID), Sender: id.UserID(ev.Sender),
		Timestamp: ev.OriginServerTS,
		Content:   event.Content{Raw: ev.Content, VeryRaw: raw},
	}
	// DecryptMegolmEvent reads Content.Parsed (*event.EncryptedEventContent),
	// not the raw map. Parsing here also validates the ciphertext shape.
	if err := wrapped.Content.ParseRaw(event.EventEncrypted); err != nil {
		cr.setDecryptError(err)
		return ev, false
	}
	plain, err := cr.machine.DecryptMegolmEvent(context.Background(), wrapped)
	if err != nil {
		cr.setDecryptError(err)
		noteMissingKey(roomID, ev, err)
		return ev, false
	}
	if plain == nil || len(plain.Content.Raw) == 0 {
		cr.setDecryptError(fmt.Errorf("解密结果缺少 content"))
		return ev, false
	}
	cr.mu.Lock()
	cr.lastErr = ""
	cr.mu.Unlock()
	return Event{
		Type: plain.Type.Type, EventID: ev.EventID, Sender: ev.Sender,
		OriginServerTS: ev.OriginServerTS, Content: plain.Content.Raw,
	}, true
}

// EncryptText builds the m.room.encrypted content for a plain text message,
// sharing a Megolm session with the room's devices first.
func (cr *Crypto) EncryptText(ctx context.Context, roomID, body string) (any, error) {
	return cr.EncryptTextFormatted(ctx, roomID, body, "")
}

// EncryptTextFormatted encrypts a message that may carry a formatted_body.
// The plaintext of m.room.encrypted is an ordinary m.room.message event, so
// E2EE and plaintext sends use exactly the same HTML subset.
func (cr *Crypto) EncryptTextFormatted(ctx context.Context, roomID, body, formatted string) (any, error) {
	rid := id.RoomID(roomID)
	users := cr.roomUsers(rid)
	// A room where /sync has not delivered membership state yet still needs
	// our own device in the share list, otherwise no session is created.
	if len(users) == 0 {
		users = []id.UserID{cr.client.UserID}
	}
	if err := cr.machine.ShareGroupSession(ctx, rid, users); err != nil {
		return nil, fmt.Errorf("建立加密会话失败: %w", err)
	}
	msg := &event.MessageEventContent{MsgType: event.MsgText, Body: body}
	if formatted != "" {
		msg.Format = event.FormatHTML
		msg.FormattedBody = formatted
	}
	content, err := cr.machine.EncryptMegolmEvent(ctx, rid, event.EventMessage, msg)
	if err != nil {
		return nil, fmt.Errorf("加密消息失败: %w", err)
	}
	_ = cr.machine.FlushStore(ctx)
	return content, nil
}

// EncryptAttachment encrypts the bytes, uploads the ciphertext, and returns
// an m.room.encrypted event whose plaintext is a media message with "file".
func (cr *Crypto) EncryptAttachment(ctx context.Context, roomID, filename, mimeType, kind string,
	plain []byte, upload func(string, string, []byte) (string, error), out *Attachment) (any, error) {
	rid := id.RoomID(roomID)
	users := cr.roomUsers(rid)
	if len(users) == 0 {
		users = []id.UserID{cr.client.UserID}
	}
	if err := cr.machine.ShareGroupSession(ctx, rid, users); err != nil {
		return nil, fmt.Errorf("建立加密会话失败: %w", err)
	}
	ef := attachment.NewEncryptedFile()
	cipher := ef.Encrypt(plain)
	uri, err := upload(filename, "application/octet-stream", cipher)
	if err != nil {
		return nil, fmt.Errorf("上传加密附件失败: %w", err)
	}
	msg := &event.MessageEventContent{
		MsgType: event.MessageType(kind), Body: filename, FileName: filename,
		File: &event.EncryptedFileInfo{EncryptedFile: *ef, URL: id.ContentURIString(uri)},
		Info: &event.FileInfo{MimeType: mimeType, Size: len(plain)},
	}
	if out != nil {
		out.Filename, out.MimeType, out.Size = filename, mimeType, int64(len(plain))
		out.Kind = kind
		out.URI = uri
		if raw, err := json.Marshal(msg.File); err == nil {
			_ = json.Unmarshal(raw, &out.EncryptedFile)
		}
	}
	content, err := cr.machine.EncryptMegolmEvent(ctx, rid, event.EventMessage, msg)
	if err != nil {
		return nil, fmt.Errorf("加密附件事件失败: %w", err)
	}
	_ = cr.machine.FlushStore(ctx)
	return content, nil
}

// DecryptAttachment turns the ciphertext bytes from the media repo into the
// original file using the "file" object of the decrypted media event.
func (cr *Crypto) DecryptAttachment(data []byte, file map[string]any) ([]byte, error) {
	raw, err := json.Marshal(file)
	if err != nil {
		return nil, err
	}
	var ef attachment.EncryptedFile
	if err := json.Unmarshal(raw, &ef); err != nil {
		return nil, err
	}
	if err := ef.PrepareForDecryption(); err != nil {
		return nil, err
	}
	return ef.Decrypt(data)
}

func (cr *Crypto) roomUsers(roomID id.RoomID) []id.UserID {
	cr.mu.RLock()
	defer cr.mu.RUnlock()
	out := make([]id.UserID, 0, len(cr.members[roomID]))
	for u := range cr.members[roomID] {
		out = append(out, u)
	}
	return out
}

// ensureCrossSigningKeys loads the private cross-signing keys from SSSS when
// the user has imported a recovery key this session. Cross-user SAS signs the
// peer's master key at the final step, which needs the user-signing key; if
// it is missing the helper would cancel with an opaque error.
func (cr *Crypto) ensureCrossSigningKeys(ctx context.Context) {
	cr.mu.RLock()
	key := cr.recoveryKey
	cr.mu.RUnlock()
	if key == "" || cr.machine.CrossSigningKeys != nil {
		return
	}
	_ = cr.machine.VerifyWithRecoveryKey(ctx, key)
}
