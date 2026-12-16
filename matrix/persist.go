package matrix

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// PersistedState is the on-disk transcript. It is deliberately a plain JSON
// document: the client only needs ordered per-room rows, not an index or a
// query engine, and a text format keeps the file inspectable and portable.
type PersistedState struct {
	Version  int                  `json:"version"`
	UserID   string               `json:"user_id"`
	Server   string               `json:"server"`
	Since    string               `json:"since"`
	Rooms    []Room               `json:"rooms"`
	Messages map[string][]Message `json:"messages"`
	History  map[string]string    `json:"history"`
}

const (
	persistVersion      = 1
	maxPersistedPerRoom = 500
)

// encryptedHistory is the on-disk envelope when local history encryption is
// enabled. The key is derived from the access token in session.json, so the
// history file alone does not disclose message bodies.
type encryptedHistory struct {
	Version int    `json:"version"`
	Nonce   string `json:"nonce"`
	Data    string `json:"data"`
}

const encryptedPersistVersion = 2

// Persister owns one file per account/device pair. The name is a digest so
// user IDs containing ':' or '/' cannot escape the directory.
type Persister struct {
	path string
	key  []byte
}

// SetEncryptionKey derives a 32-byte AES key from the session token. Passing
// an empty string disables encryption (existing plaintext files keep working).
func (p *Persister) SetEncryptionKey(token string) {
	if token == "" {
		p.key = nil
		return
	}
	sum := sha256.Sum256([]byte("matrix-client/history/v1\x00" + token))
	p.key = sum[:]
}

func (p *Persister) Encrypted() bool { return len(p.key) == 32 }

func (p *Persister) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(p.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func PersisterPath(userID, deviceID string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	sum := sha256.Sum256([]byte(userID + "|" + deviceID))
	return filepath.Join(dir, "matrix-client", "history", hex.EncodeToString(sum[:8])+".json"), nil
}

func NewPersister(userID, deviceID string) (*Persister, error) {
	path, err := PersisterPath(userID, deviceID)
	if err != nil {
		return nil, err
	}
	return &Persister{path: path}, nil
}

func (p *Persister) Path() string { return p.path }

func (p *Persister) Load() (PersistedState, error) {
	var out PersistedState
	data, err := os.ReadFile(p.path)
	if err != nil {
		return out, err
	}
	var envelope encryptedHistory
	if err := json.Unmarshal(data, &envelope); err != nil {
		return out, fmt.Errorf("读取本地历史失败: %w", err)
	}
	if envelope.Version == encryptedPersistVersion || envelope.Data != "" {
		if !p.Encrypted() {
			return out, fmt.Errorf("本地历史已加密，但本次会话没有可用的解密密钥")
		}
		plain, err := p.decrypt(envelope)
		if err != nil {
			return out, err
		}
		data = plain
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("读取本地历史失败: %w", err)
	}
	if out.Version != persistVersion {
		return out, fmt.Errorf("本地历史版本不兼容: %d", out.Version)
	}
	return out, nil
}

func (p *Persister) decrypt(e encryptedHistory) ([]byte, error) {
	if e.Version != encryptedPersistVersion {
		return nil, fmt.Errorf("本地历史加密版本不兼容: %d", e.Version)
	}
	aead, err := p.aead()
	if err != nil {
		return nil, err
	}
	nonce, err := base64.StdEncoding.DecodeString(e.Nonce)
	if err != nil {
		return nil, fmt.Errorf("本地历史 nonce 损坏: %w", err)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(e.Data)
	if err != nil {
		return nil, fmt.Errorf("本地历史密文损坏: %w", err)
	}
	plain, err := aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("本地历史解密失败（令牌可能已更换）: %w", err)
	}
	return plain, nil
}

func (p *Persister) encrypt(plain []byte) ([]byte, error) {
	aead, err := p.aead()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return json.Marshal(encryptedHistory{
		Version: encryptedPersistVersion,
		Nonce:   base64.StdEncoding.EncodeToString(nonce),
		Data:    base64.StdEncoding.EncodeToString(aead.Seal(nil, nonce, plain, nil)),
	})
}

// Save is atomic: a crash between truncate and write must not leave a
// half-written transcript behind on the next launch.
func (p *Persister) Save(st PersistedState) error {
	st.Version = persistVersion
	if st.Messages == nil {
		st.Messages = map[string][]Message{}
	}
	if st.History == nil {
		st.History = map[string]string{}
	}
	trimmed := make(map[string][]Message, len(st.Messages))
	for id, rows := range st.Messages {
		if len(rows) > maxPersistedPerRoom {
			rows = append([]Message(nil), rows[len(rows)-maxPersistedPerRoom:]...)
		}
		trimmed[id] = rows
	}
	st.Messages = trimmed
	plain, err := json.Marshal(st)
	if err != nil {
		return err
	}
	data := plain
	if p.Encrypted() {
		data, err = p.encrypt(plain)
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0700); err != nil {
		return err
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, p.path)
}

func (p *Persister) Remove() error {
	err := os.Remove(p.path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
