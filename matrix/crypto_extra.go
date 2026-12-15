package matrix

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"maunium.net/go/mautrix/crypto"
	"maunium.net/go/mautrix/crypto/backup"
	"maunium.net/go/mautrix/crypto/ssss"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// Advanced E2EE: cross-signing, SSSS recovery, key backup and key requests.
// The decrypt hook runs under the Store lock, so anything that needs the
// network is queued here and executed from the sync loop afterwards.

type pendingKey struct {
	RoomID    id.RoomID
	Sender    id.UserID
	SessionID id.SessionID
	SenderKey id.SenderKey
}

var pendingKeys = struct {
	sync.Mutex
	queued map[string]pendingKey
}{queued: map[string]pendingKey{}}

func noteMissingKey(roomID string, ev Event, err error) {
	if !errors.Is(err, crypto.ErrNoSessionFound) {
		return
	}
	sessionID, _ := ev.Content["session_id"].(string)
	senderKey, _ := ev.Content["sender_key"].(string)
	if sessionID == "" {
		return
	}
	p := pendingKey{
		RoomID: id.RoomID(roomID), Sender: id.UserID(ev.Sender),
		SessionID: id.SessionID(sessionID), SenderKey: id.SenderKey(senderKey),
	}
	pendingKeys.Lock()
	if len(pendingKeys.queued) > 256 {
		pendingKeys.queued = map[string]pendingKey{}
	}
	pendingKeys.queued[sessionID] = p
	pendingKeys.Unlock()
}

// RequestMissingKeys asks our own other devices for Megolm sessions we could
// not decrypt. mautrix already answers incoming m.room_key_request events via
// ProcessSyncResponse; this closes the "ask" half of the loop.
func (cr *Crypto) RequestMissingKeys(ctx context.Context) {
	pendingKeys.Lock()
	batch := make([]pendingKey, 0, len(pendingKeys.queued))
	for k, v := range pendingKeys.queued {
		batch = append(batch, v)
		delete(pendingKeys.queued, k)
	}
	pendingKeys.Unlock()
	if len(batch) == 0 {
		return
	}
	devices, err := cr.machine.CryptoStore.GetDevices(ctx, cr.client.UserID)
	if err != nil {
		return
	}
	targets := make([]id.DeviceID, 0, len(devices))
	for deviceID := range devices {
		if deviceID != cr.client.DeviceID {
			targets = append(targets, deviceID)
		}
	}
	if len(targets) == 0 {
		return
	}
	for _, p := range batch {
		_ = cr.machine.SendRoomKeyRequest(ctx, p.RoomID, p.SenderKey, p.SessionID, "",
			map[id.UserID][]id.DeviceID{cr.client.UserID: targets})
	}
}

// SetupCrossSigning generates cross-signing keys and a SSSS recovery key,
// publishes them and signs this device. Synapse may require UIA for the
// publish step, in which case the error is returned to the UI verbatim.
func (cr *Crypto) SetupCrossSigning(ctx context.Context) (string, error) {
	var key string
	var err error
	if cr.password != "" {
		// Synapse requires interactive auth to publish cross-signing keys.
		// A password supplied on the command line is available in memory for
		// this session only, so no credential needs to be persisted.
		key, _, err = cr.machine.GenerateAndUploadCrossSigningKeysWithPassword(ctx, cr.password, "")
		if err == nil {
			err = cr.machine.SignOwnDevice(ctx, cr.machine.OwnIdentity())
		}
		if err == nil {
			err = cr.machine.SignOwnMasterKey(ctx)
		}
	} else {
		key, err = cr.machine.GenerateAndVerifyWithRecoveryKey(ctx)
	}
	if err != nil {
		return "", err
	}
	cr.mu.Lock()
	cr.recoveryKey = key
	cr.mu.Unlock()
	_ = cr.machine.FlushStore(ctx)
	return key, nil
}

// ExportRecoveryKey returns this session's recovery key. It is never written
// to disk: the caller must store it out of band.
func (cr *Crypto) ExportRecoveryKey() (string, error) {
	cr.mu.RLock()
	defer cr.mu.RUnlock()
	if cr.recoveryKey == "" {
		return "", fmt.Errorf("本设备没有恢复密钥，请先生成或导入")
	}
	return cr.recoveryKey, nil
}

// ImportRecoveryKey verifies a recovery key against SSSS, fetches the
// cross-signing keys and signs this device.
func (cr *Crypto) ImportRecoveryKey(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("恢复密钥不能为空")
	}
	if err := cr.machine.VerifyWithRecoveryKey(ctx, key); err != nil {
		return err
	}
	cr.mu.Lock()
	cr.recoveryKey = key
	cr.mu.Unlock()
	_ = cr.machine.FlushStore(ctx)
	return nil
}

func (cr *Crypto) ssssKey(ctx context.Context) (*ssss.Key, error) {
	cr.mu.RLock()
	recovery := cr.recoveryKey
	cr.mu.RUnlock()
	if recovery == "" {
		return nil, fmt.Errorf("请先导入恢复密钥")
	}
	keyID, data, err := cr.machine.SSSS.GetDefaultKeyData(ctx)
	if err != nil {
		return nil, err
	}
	key, err := data.VerifyRecoveryKey(keyID, recovery)
	if err != nil && !errors.Is(err, ssss.ErrUnverifiableKey) {
		return nil, err
	}
	return key, nil
}

// RestoreKeyBackup downloads and imports Megolm sessions from the server's
// key backup so old encrypted history becomes decryptable on a new device.
func (cr *Crypto) RestoreKeyBackup(ctx context.Context) (string, error) {
	key, err := cr.ssssKey(ctx)
	if err != nil {
		return "", err
	}
	raw, err := cr.machine.SSSS.GetDecryptedAccountData(ctx, event.AccountDataMegolmBackupKey, key)
	if err != nil {
		return "", fmt.Errorf("读取备份密钥失败: %w", err)
	}
	bk, err := backup.MegolmBackupKeyFromBytes(raw)
	if err != nil {
		return "", fmt.Errorf("备份密钥无效: %w", err)
	}
	version, err := cr.machine.DownloadAndStoreLatestKeyBackup(ctx, bk)
	if err != nil {
		return "", err
	}
	_ = cr.machine.FlushStore(ctx)
	return "已恢复密钥备份 " + string(version), nil
}

// ExportSeeds serialises the cross-signing seeds for an out-of-band backup.
func (cr *Crypto) ExportSeeds() (string, error) {
	seeds := cr.machine.ExportCrossSigningKeys()
	data, err := json.Marshal(seeds)
	if err != nil {
		return "", err
	}
	return base64.RawStdEncoding.EncodeToString(data), nil
}

func (cr *Crypto) ImportSeeds(ctx context.Context, encoded string) error {
	data, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return fmt.Errorf("密钥格式无效: %w", err)
	}
	var seeds crypto.CrossSigningSeeds
	if err := json.Unmarshal(data, &seeds); err != nil {
		return fmt.Errorf("密钥格式无效: %w", err)
	}
	if err := cr.machine.ImportCrossSigningKeys(seeds); err != nil {
		return err
	}
	_ = cr.machine.FlushStore(ctx)
	return nil
}

// Devices returns human-readable trust information for the local account's
// devices, including this one.
func (cr *Crypto) Devices(ctx context.Context) []string {
	devices, err := cr.machine.CryptoStore.GetDevices(ctx, cr.client.UserID)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(devices))
	for deviceID, d := range devices {
		trust := cr.machine.ResolveTrust(d)
		label := string(deviceID)
		if d != nil && d.Name != "" {
			label += " · " + d.Name
		}
		if string(deviceID) == string(cr.client.DeviceID) {
			label += " (本设备)"
		}
		out = append(out, label+" · "+trustString(trust))
	}
	sort.Strings(out)
	return out
}

func trustString(t id.TrustState) string {
	switch t {
	case id.TrustStateVerified:
		return "已验证"
	case id.TrustStateBlacklisted:
		return "已拉黑"
	case id.TrustStateUnknownDevice:
		return "未知设备"
	case id.TrustStateCrossSignedVerified, id.TrustStateCrossSignedTOFU:
		return "交叉签名信任"
	case id.TrustStateBackup:
		return "来自备份"
	default:
		return "未验证"
	}
}

// --- Session facade used by the crypto UI ---

func (s *Session) CryptoDevices() []string {
	if s.crypto == nil {
		return []string{"端到端加密未启用"}
	}
	return s.crypto.Devices(context.Background())
}

func (s *Session) SetupCrossSigning(ctx context.Context) (string, error) {
	if s.crypto == nil {
		return "", fmt.Errorf("端到端加密未启用")
	}
	return s.crypto.SetupCrossSigning(ctx)
}

func (s *Session) ExportRecoveryKey(ctx context.Context) (string, error) {
	if s.crypto == nil {
		return "", fmt.Errorf("端到端加密未启用")
	}
	return s.crypto.ExportRecoveryKey()
}

func (s *Session) ImportRecoveryKey(ctx context.Context, key string) error {
	if s.crypto == nil {
		return fmt.Errorf("端到端加密未启用")
	}
	return s.crypto.ImportRecoveryKey(ctx, key)
}

func (s *Session) RestoreKeyBackup(ctx context.Context) (string, error) {
	if s.crypto == nil {
		return "", fmt.Errorf("端到端加密未启用")
	}
	return s.crypto.RestoreKeyBackup(ctx)
}

func (s *Session) ExportSeeds(ctx context.Context) (string, error) {
	if s.crypto == nil {
		return "", fmt.Errorf("端到端加密未启用")
	}
	return s.crypto.ExportSeeds()
}

func (s *Session) ImportSeeds(ctx context.Context, encoded string) error {
	if s.crypto == nil {
		return fmt.Errorf("端到端加密未启用")
	}
	return s.crypto.ImportSeeds(ctx, encoded)
}
