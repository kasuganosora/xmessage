package matrix

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/crypto/backup"
	"maunium.net/go/mautrix/crypto/signatures"
	"maunium.net/go/mautrix/crypto/ssss"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// Write side of server-side key backup and device verification. The read
// side (download + import) lives in crypto_extra.go.

// EnableKeyBackup makes sure a trusted backup version exists and uploads all
// inbound Megolm sessions that have not been backed up yet. The backup key is
// kept in SSSS (m.megolm_backup.v1), which requires the in-memory recovery
// key; no key material is written to disk by this path.
func (cr *Crypto) EnableKeyBackup(ctx context.Context) (string, error) {
	ssss, err := cr.ssssKey(ctx)
	if err != nil {
		return "", err
	}
	bk, created, err := cr.backupKey(ctx, ssss)
	if err != nil {
		return "", err
	}
	pub := id.Ed25519(base64.RawStdEncoding.EncodeToString(bk.PublicKey().Bytes()))
	version, err := cr.backupVersion(ctx, pub)
	if err != nil {
		return "", err
	}
	n, err := cr.uploadGroupSessions(ctx, version, bk)
	if err != nil {
		return "", err
	}
	_ = cr.machine.SetKeyBackupVersion(ctx, version)
	_ = cr.machine.FlushStore(ctx)
	note := ""
	if created {
		note = "（已新建备份版本）"
	}
	return fmt.Sprintf("密钥备份已启用%s · 版本 %s · 本次上传 %d 个会话", note, version, n), nil
}

// backupKey reads the SSSS backup secret or creates and stores a new one.
func (cr *Crypto) backupKey(ctx context.Context, key *ssss.Key) (*backup.MegolmBackupKey, bool, error) {
	raw, err := cr.machine.SSSS.GetDecryptedAccountData(ctx, event.AccountDataMegolmBackupKey, key)
	if err == nil && len(raw) > 0 {
		if bk, berr := backup.MegolmBackupKeyFromBytes(raw); berr == nil {
			return bk, false, nil
		}
	}
	bk, err := backup.NewMegolmBackupKey()
	if err != nil {
		return nil, false, err
	}
	if err := cr.machine.SSSS.SetEncryptedAccountData(ctx,
		event.AccountDataMegolmBackupKey, bk.Bytes(), key); err != nil {
		return nil, false, fmt.Errorf("写入备份密钥到 SSSS 失败: %w", err)
	}
	return bk, true, nil
}

// backupVersion returns the current trusted version, or creates one signed by
// the cross-signing master key when no matching version exists.
func (cr *Crypto) backupVersion(ctx context.Context, pub id.Ed25519) (id.KeyBackupVersion, error) {
	current, err := cr.client.GetKeyBackupLatestVersion(ctx)
	if err == nil && current.Algorithm == id.KeyBackupAlgorithmMegolmBackupV1 &&
		current.AuthData.PublicKey == pub {
		return current.Version, nil
	}
	auth := backup.MegolmAuthData{PublicKey: pub}
	if keys := cr.machine.CrossSigningKeys; keys != nil && keys.MasterKey != nil {
		// Sign the auth_data object without the signatures field, as the
		// spec's canonical JSON signing rules require.
		sig, signErr := keys.MasterKey.SignJSON(map[string]any{"public_key": pub})
		if signErr != nil {
			return "", signErr
		}
		auth.Signatures = signatures.NewSingleSignature(cr.client.UserID,
			id.KeyAlgorithmEd25519, keys.MasterKey.PublicKey().String(), sig)
	}
	out, err := cr.client.CreateKeyBackupVersion(ctx,
		&mautrix.ReqRoomKeysVersionCreate[backup.MegolmAuthData]{
			Algorithm: id.KeyBackupAlgorithmMegolmBackupV1,
			AuthData:  auth,
		})
	if err != nil {
		return "", fmt.Errorf("创建密钥备份版本失败: %w", err)
	}
	return out.Version, nil
}

func (cr *Crypto) uploadGroupSessions(ctx context.Context, version id.KeyBackupVersion,
	bk *backup.MegolmBackupKey) (int, error) {
	sessions, err := cr.machine.CryptoStore.GetGroupSessionsWithoutKeyBackupVersion(ctx, version).AsList()
	if err != nil {
		return 0, err
	}
	if len(sessions) == 0 {
		return 0, nil
	}
	req := &mautrix.ReqKeyBackup{Rooms: make(map[id.RoomID]mautrix.ReqRoomKeyBackup)}
	for _, s := range sessions {
		exported, err := s.Internal.Export(s.Internal.FirstKnownIndex())
		if err != nil {
			continue
		}
		data := backup.MegolmSessionData{
			Algorithm:          id.AlgorithmMegolmV1,
			ForwardingKeyChain: s.ForwardingChains,
			SenderClaimedKeys:  backup.SenderClaimedKeys{Ed25519: s.SigningKey},
			SenderKey:          s.SenderKey,
			SessionKey:         string(exported),
			SharedHistory:      s.SharedHistory,
		}
		encrypted, err := backup.EncryptSessionData(bk, data)
		if err != nil {
			return 0, err
		}
		raw, err := json.Marshal(encrypted)
		if err != nil {
			return 0, err
		}
		room := req.Rooms[s.RoomID]
		if room.Sessions == nil {
			room.Sessions = make(map[id.SessionID]mautrix.ReqKeyBackupData)
		}
		room.Sessions[s.ID()] = mautrix.ReqKeyBackupData{
			FirstMessageIndex: int(s.Internal.FirstKnownIndex()),
			ForwardedCount:    len(s.ForwardingChains),
			IsVerified:        false,
			SessionData:       raw,
		}
		req.Rooms[s.RoomID] = room
	}
	if len(req.Rooms) == 0 {
		return 0, nil
	}
	if _, err := cr.client.PutKeysInBackup(ctx, version, req); err != nil {
		return 0, fmt.Errorf("上传会话密钥失败: %w", err)
	}
	for _, s := range sessions {
		s.KeyBackupVersion = version
		_ = cr.machine.CryptoStore.PutGroupSession(ctx, s)
	}
	return len(sessions), nil
}

// VerifyDevice signs one of our own devices with the self-signing key, making
// it cross-signed trusted. It replaces the read-only trust listing with an
// actionable path when cross-signing has been set up.
func (cr *Crypto) VerifyDevice(ctx context.Context, deviceID string) error {
	if deviceID == "" {
		return fmt.Errorf("设备 ID 不能为空")
	}
	if cr.machine.CrossSigningKeys == nil || cr.machine.CrossSigningKeys.SelfSigningKey == nil {
		return fmt.Errorf("本设备没有自签名密钥，请先生成或导入交叉签名密钥")
	}
	device, err := cr.machine.GetOrFetchDevice(ctx, cr.client.UserID, id.DeviceID(deviceID))
	if err != nil || device == nil {
		return fmt.Errorf("找不到设备 %s", deviceID)
	}
	if err := cr.machine.SignOwnDevice(ctx, device); err != nil {
		return err
	}
	_ = cr.machine.FlushStore(ctx)
	return nil
}

// --- Session facade ---

func (s *Session) EnableKeyBackup(ctx context.Context) (string, error) {
	if s.crypto == nil {
		return "", fmt.Errorf("端到端加密未启用")
	}
	return s.crypto.EnableKeyBackup(ctx)
}

func (s *Session) VerifyCryptoDevice(ctx context.Context, deviceID string) error {
	if s.crypto == nil {
		return fmt.Errorf("端到端加密未启用")
	}
	return s.crypto.VerifyDevice(ctx, deviceID)
}
