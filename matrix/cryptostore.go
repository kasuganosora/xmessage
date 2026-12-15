package matrix

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"maunium.net/go/mautrix/crypto"
	"maunium.net/go/mautrix/crypto/olm"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// fileStore persists the OlmMachine's crypto material so a restart does not
// lose the keys needed to decrypt history. Olm objects are pickled with the
// device-local pickle key (AES-256 + HMAC, implemented by goolm); everything
// else is plain metadata. The state file and the key file are both 0600.
//
// It embeds crypto.MemoryStore to satisfy crypto.Store. MemoryStore calls the
// save callback while holding its own lock, so flush only reads exported
// fields and never calls back into the store's methods.
type fileStore struct {
	*crypto.MemoryStore
	path    string
	key     []byte
	mu      sync.Mutex
	loading bool
}

type storedAccount struct {
	Shared           bool                `json:"shared"`
	KeyBackupVersion id.KeyBackupVersion `json:"key_backup_version"`
	Pickle           []byte              `json:"pickle"`
}

type storedOlmSession struct {
	Pickle            []byte    `json:"pickle"`
	CreationTime      time.Time `json:"creation_time"`
	LastEncryptedTime time.Time `json:"last_encrypted_time"`
	LastDecryptedTime time.Time `json:"last_decrypted_time"`
	MaxAge            int64     `json:"max_age"`
}

type storedInboundSession struct {
	Pickle           []byte               `json:"pickle"`
	SigningKey       id.Ed25519           `json:"signing_key"`
	SenderKey        id.Curve25519        `json:"sender_key"`
	RoomID           id.RoomID            `json:"room_id"`
	ForwardingChains []string             `json:"forwarding_chains"`
	RatchetSafety    crypto.RatchetSafety `json:"ratchet_safety"`
	ReceivedAt       time.Time            `json:"received_at"`
	MaxAge           int64                `json:"max_age"`
	MaxMessages      int                  `json:"max_messages"`
	SharedHistory    *bool                `json:"shared_history"`
	IsScheduled      bool                 `json:"is_scheduled"`
	KeyBackupVersion id.KeyBackupVersion  `json:"key_backup_version"`
	KeySource        id.KeySource         `json:"key_source"`
	SourceUser       id.UserID            `json:"source_user"`
}

type storedOutboundSession struct {
	Pickle            []byte                     `json:"pickle"`
	Users             map[string]crypto.OGSState `json:"users"`
	MaxMessages       int                        `json:"max_messages"`
	MessageCount      int                        `json:"message_count"`
	SharedHistory     *bool                      `json:"shared_history"`
	RoomID            id.RoomID                  `json:"room_id"`
	Shared            bool                       `json:"shared"`
	CreationTime      time.Time                  `json:"creation_time"`
	LastEncryptedTime time.Time                  `json:"last_encrypted_time"`
	LastDecryptedTime time.Time                  `json:"last_decrypted_time"`
	MaxAge            int64                      `json:"max_age"`
}

type storedIndex struct {
	SessionID string `json:"session_id"`
	Index     uint   `json:"index"`
	EventID   string `json:"event_id"`
	Timestamp int64  `json:"timestamp"`
}

type diskState struct {
	Version             int                                                               `json:"version"`
	Account             *storedAccount                                                    `json:"account,omitempty"`
	Sessions            map[id.SenderKey][]storedOlmSession                               `json:"sessions"`
	GroupSessions       map[id.RoomID]map[id.SessionID]storedInboundSession               `json:"group_sessions"`
	Withheld            map[id.RoomID]map[id.SessionID]*event.RoomKeyWithheldEventContent `json:"withheld"`
	OutGroupSessions    map[id.RoomID]storedOutboundSession                               `json:"out_group_sessions"`
	SharedGroupSessions map[id.UserID]map[id.IdentityKey]map[id.SessionID]struct{}        `json:"shared_group_sessions"`
	MessageIndices      []storedIndex                                                     `json:"message_indices"`
	Devices             map[id.UserID]map[id.DeviceID]*id.Device                          `json:"devices"`
	CrossSigningKeys    map[id.UserID]map[id.CrossSigningUsage]id.CrossSigningKey         `json:"cross_signing_keys"`
	KeySignatures       map[id.UserID]map[id.Ed25519]map[id.UserID]map[id.Ed25519]string  `json:"key_signatures"`
	OutdatedUsers       map[id.UserID]struct{}                                            `json:"outdated_users"`
	Secrets             map[id.Secret]string                                              `json:"secrets"`
	OlmHashes           [][32]byte                                                        `json:"olm_hashes"`
}

const cryptoStoreVersion = 1

func newFileStore(path string) (*fileStore, error) {
	keyPath := path + ".key"
	key, err := os.ReadFile(keyPath)
	if os.IsNotExist(err) {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, fmt.Errorf("生成 pickle 密钥失败: %w", err)
		}
		if err := writePrivateFile(keyPath, key); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("读取 pickle 密钥失败: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("pickle 密钥长度无效")
	}
	fs := &fileStore{path: path, key: key}
	fs.MemoryStore = crypto.NewMemoryStore(fs.flush)
	if err := fs.load(); err != nil {
		return nil, err
	}
	return fs, nil
}

func writePrivateFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Chmod(path, 0o600)
}

// flush is the MemoryStore save callback: it runs under MemoryStore's lock.
func (fs *fileStore) flush() error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.loading {
		return nil
	}
	ms := fs.MemoryStore
	st := diskState{
		Version:             cryptoStoreVersion,
		Sessions:            make(map[id.SenderKey][]storedOlmSession),
		GroupSessions:       make(map[id.RoomID]map[id.SessionID]storedInboundSession),
		Withheld:            ms.WithheldGroupSessions,
		OutGroupSessions:    make(map[id.RoomID]storedOutboundSession),
		SharedGroupSessions: ms.SharedGroupSessions,
		Devices:             ms.Devices,
		CrossSigningKeys:    ms.CrossSigningKeys,
		KeySignatures:       ms.KeySignatures,
		OutdatedUsers:       ms.OutdatedUsers,
		Secrets:             ms.Secrets,
	}
	if ms.OlmHashes != nil {
		st.OlmHashes = ms.OlmHashes.AsList()
	}
	if ms.Account != nil {
		pickled, err := ms.Account.Internal.Pickle(fs.key)
		if err != nil {
			return fmt.Errorf("pickle account 失败: %w", err)
		}
		st.Account = &storedAccount{
			Shared: ms.Account.Shared, KeyBackupVersion: ms.Account.KeyBackupVersion, Pickle: pickled,
		}
	}
	for sender, list := range ms.Sessions {
		for _, sess := range list {
			pickled, err := sess.Internal.Pickle(fs.key)
			if err != nil {
				return fmt.Errorf("pickle olm 会话失败: %w", err)
			}
			st.Sessions[sender] = append(st.Sessions[sender], storedOlmSession{
				Pickle: pickled, CreationTime: sess.CreationTime,
				LastEncryptedTime: sess.LastEncryptedTime, LastDecryptedTime: sess.LastDecryptedTime,
				MaxAge: int64(sess.MaxAge),
			})
		}
	}
	for room, sessions := range ms.GroupSessions {
		if st.GroupSessions[room] == nil {
			st.GroupSessions[room] = make(map[id.SessionID]storedInboundSession)
		}
		for sid, gs := range sessions {
			pickled, err := gs.Internal.Pickle(fs.key)
			if err != nil {
				return fmt.Errorf("pickle megolm 会话失败: %w", err)
			}
			st.GroupSessions[room][sid] = storedInboundSession{
				Pickle: pickled, SigningKey: gs.SigningKey, SenderKey: gs.SenderKey,
				RoomID: gs.RoomID, ForwardingChains: gs.ForwardingChains,
				RatchetSafety: gs.RatchetSafety, ReceivedAt: gs.ReceivedAt,
				MaxAge: gs.MaxAge, MaxMessages: gs.MaxMessages, SharedHistory: gs.SharedHistory,
				IsScheduled: gs.IsScheduled, KeyBackupVersion: gs.KeyBackupVersion,
				KeySource: gs.KeySource, SourceUser: gs.SourceUser,
			}
		}
	}
	for room, ogs := range ms.OutGroupSessions {
		pickled, err := ogs.Internal.Pickle(fs.key)
		if err != nil {
			return fmt.Errorf("pickle 出站 megolm 会话失败: %w", err)
		}
		users := make(map[string]crypto.OGSState, len(ogs.Users))
		for ud, state := range ogs.Users {
			users[string(ud.UserID)+"\x00"+string(ud.DeviceID)] = state
		}
		st.OutGroupSessions[room] = storedOutboundSession{
			Pickle: pickled, Users: users, MaxMessages: ogs.MaxMessages,
			MessageCount: ogs.MessageCount, SharedHistory: ogs.SharedHistory,
			RoomID: ogs.RoomID, Shared: ogs.Shared,
			CreationTime: ogs.CreationTime, LastEncryptedTime: ogs.LastEncryptedTime,
			LastDecryptedTime: ogs.LastDecryptedTime, MaxAge: int64(ogs.MaxAge),
		}
	}
	// MessageIndices uses an unexported key/value type. Reflection can read
	// its fields (Interface() on unexported fields is forbidden), so the disk
	// format carries the same values explicitly and replay detection survives
	// a restart without unsafe tricks.
	st.MessageIndices = readMessageIndices(ms)
	data, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("序列化加密状态失败: %w", err)
	}
	return writePrivateFile(fs.path, data)
}

func (fs *fileStore) load() error {
	data, err := os.ReadFile(fs.path)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("读取加密状态失败: %w", err)
	}
	var st diskState
	if err := json.Unmarshal(data, &st); err != nil {
		return fmt.Errorf("解析加密状态失败: %w", err)
	}
	if st.Version != cryptoStoreVersion {
		return fmt.Errorf("加密状态版本不兼容: %d", st.Version)
	}
	ms := fs.MemoryStore
	if st.Account != nil {
		acc, err := olm.AccountFromPickled(st.Account.Pickle, fs.key)
		if err != nil {
			return fmt.Errorf("恢复 olm account 失败: %w", err)
		}
		ms.Account = &crypto.OlmAccount{
			Internal: acc, Shared: st.Account.Shared, KeyBackupVersion: st.Account.KeyBackupVersion,
		}
	}
	for sender, list := range st.Sessions {
		for _, item := range list {
			sess, err := olm.SessionFromPickled(item.Pickle, fs.key)
			if err != nil {
				return fmt.Errorf("恢复 olm 会话失败: %w", err)
			}
			ms.Sessions[sender] = append(ms.Sessions[sender], &crypto.OlmSession{
				Internal: sess,
				ExpirationMixin: crypto.ExpirationMixin{
					TimeMixin: crypto.TimeMixin{
						CreationTime: item.CreationTime, LastEncryptedTime: item.LastEncryptedTime,
						LastDecryptedTime: item.LastDecryptedTime,
					},
					MaxAge: time.Duration(item.MaxAge),
				},
			})
		}
	}
	for room, sessions := range st.GroupSessions {
		if ms.GroupSessions[room] == nil {
			ms.GroupSessions[room] = make(map[id.SessionID]*crypto.InboundGroupSession)
		}
		for sid, item := range sessions {
			igs, err := olm.InboundGroupSessionFromPickled(item.Pickle, fs.key)
			if err != nil {
				return fmt.Errorf("恢复 megolm 会话失败: %w", err)
			}
			ms.GroupSessions[room][sid] = &crypto.InboundGroupSession{
				Internal: igs, SigningKey: item.SigningKey, SenderKey: item.SenderKey,
				RoomID: item.RoomID, ForwardingChains: item.ForwardingChains,
				RatchetSafety: item.RatchetSafety, ReceivedAt: item.ReceivedAt,
				MaxAge: item.MaxAge, MaxMessages: item.MaxMessages,
				SharedHistory: item.SharedHistory, IsScheduled: item.IsScheduled,
				KeyBackupVersion: item.KeyBackupVersion, KeySource: item.KeySource,
				SourceUser: item.SourceUser,
			}
		}
	}
	for room, item := range st.OutGroupSessions {
		ogs, err := olm.OutboundGroupSessionFromPickled(item.Pickle, fs.key)
		if err != nil {
			return fmt.Errorf("恢复出站 megolm 会话失败: %w", err)
		}
		users := make(map[crypto.UserDevice]crypto.OGSState, len(item.Users))
		for k, v := range item.Users {
			parts := strings.SplitN(k, "\x00", 2)
			if len(parts) == 2 {
				users[crypto.UserDevice{UserID: id.UserID(parts[0]), DeviceID: id.DeviceID(parts[1])}] = v
			}
		}
		ms.OutGroupSessions[room] = &crypto.OutboundGroupSession{
			Internal: ogs, MaxMessages: item.MaxMessages, MessageCount: item.MessageCount,
			SharedHistory: item.SharedHistory, RoomID: item.RoomID, Shared: item.Shared,
			Users: users,
			ExpirationMixin: crypto.ExpirationMixin{
				TimeMixin: crypto.TimeMixin{
					CreationTime: item.CreationTime, LastEncryptedTime: item.LastEncryptedTime,
					LastDecryptedTime: item.LastDecryptedTime,
				},
				MaxAge: time.Duration(item.MaxAge),
			},
		}
	}
	if len(st.Withheld) > 0 {
		ms.WithheldGroupSessions = st.Withheld
	}
	if st.SharedGroupSessions != nil {
		ms.SharedGroupSessions = st.SharedGroupSessions
	}
	if st.Devices != nil {
		ms.Devices = st.Devices
	}
	if st.CrossSigningKeys != nil {
		ms.CrossSigningKeys = st.CrossSigningKeys
	}
	if st.KeySignatures != nil {
		ms.KeySignatures = st.KeySignatures
	}
	if st.OutdatedUsers != nil {
		ms.OutdatedUsers = st.OutdatedUsers
	}
	if st.Secrets != nil {
		ms.Secrets = st.Secrets
	}
	for _, item := range st.OlmHashes {
		ms.OlmHashes.Add(item)
	}
	// ValidateMessageIndex is the store's own insertion path for these keys;
	// it calls save(), so the loading guard keeps it from overwriting the
	// state file with a half-restored snapshot.
	fs.loading = true
	for _, item := range st.MessageIndices {
		_, _ = ms.ValidateMessageIndex(context.Background(), id.SessionID(item.SessionID),
			id.EventID(item.EventID), item.Index, item.Timestamp)
	}
	fs.loading = false
	return nil
}

func readMessageIndices(ms *crypto.MemoryStore) []storedIndex {
	out := make([]storedIndex, 0, len(ms.MessageIndices))
	for key, value := range ms.MessageIndices {
		kv, vv := reflect.ValueOf(key), reflect.ValueOf(value)
		out = append(out, storedIndex{
			SessionID: kv.FieldByName("SessionID").String(),
			Index:     uint(kv.FieldByName("Index").Uint()),
			EventID:   vv.FieldByName("EventID").String(),
			Timestamp: vv.FieldByName("Timestamp").Int(),
		})
	}
	return out
}

// Flush implements crypto.Store explicitly so callers can force a save.
func (fs *fileStore) Flush(ctx context.Context) error {
	return fs.MemoryStore.Flush(ctx)
}
