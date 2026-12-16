package panel

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// Optional at-rest encryption for the settings file. Credentials never live
// in settings.json, but preferences (theme, notification behaviour, E2EE
// toggles) are still local state worth protecting from casual reads and
// unencrypted backups. The key is a per-install random 32-byte file with
// 0600 perms, created lazily on the first encrypted save. It cannot be
// derived from the login token: settings are loaded before credentials are
// known, and a token change after re-login would make them unreadable.

const settingsKeySize = 32
const settingsEnvelopeVersion = 2

type settingsEnvelope struct {
	Version int    `json:"version"`
	Nonce   string `json:"nonce"`
	Data    string `json:"data"`
}

var settingsErrMu sync.Mutex
var lastSettingsErr error

// SettingsLoadError reports why the last load fell back to defaults. A
// decryption failure must never look like "no settings yet".
func SettingsLoadError() error {
	settingsErrMu.Lock()
	defer settingsErrMu.Unlock()
	return lastSettingsErr
}

func setSettingsLoadError(err error) {
	settingsErrMu.Lock()
	lastSettingsErr = err
	settingsErrMu.Unlock()
}

func settingsKeyPathFor(settingsPath string) string {
	return filepath.Join(filepath.Dir(settingsPath), "settings.key")
}

func readSettingsKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(key) != settingsKeySize {
		return nil, fmt.Errorf("设置加密密钥长度无效（%d 字节）", len(key))
	}
	return key, nil
}

// loadOrCreateSettingsKey is only used when saving an encrypted file.
func loadOrCreateSettingsKey(path string) ([]byte, error) {
	key, err := readSettingsKey(path)
	if err == nil {
		return key, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	key = make([]byte, settingsKeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, key, 0600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return nil, err
	}
	return key, nil
}

func settingsAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func encodeSettingsEnvelope(key []byte, plain []byte) ([]byte, error) {
	aead, err := settingsAEAD(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	env := settingsEnvelope{
		Version: settingsEnvelopeVersion,
		Nonce:   base64.StdEncoding.EncodeToString(nonce),
		Data:    base64.StdEncoding.EncodeToString(aead.Seal(nil, nonce, plain, nil)),
	}
	return json.MarshalIndent(env, "", "  ")
}

func decodeSettingsEnvelope(key []byte, raw []byte) ([]byte, error) {
	var env settingsEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	if env.Version != settingsEnvelopeVersion {
		return nil, fmt.Errorf("设置加密文件版本不支持：%d", env.Version)
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return nil, err
	}
	data, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return nil, err
	}
	aead, err := settingsAEAD(key)
	if err != nil {
		return nil, err
	}
	if len(nonce) != aead.NonceSize() {
		return nil, errors.New("设置加密文件的 nonce 长度无效")
	}
	plain, err := aead.Open(nil, nonce, data, nil)
	if err != nil {
		return nil, fmt.Errorf("设置文件解密失败（密钥不匹配或文件被改动）：%w", err)
	}
	return plain, nil
}

// isSettingsEnvelope recognises the encrypted shape without trying to parse
// it as Settings (a plaintext settings file has none of these fields).
func isSettingsEnvelope(raw []byte) bool {
	var probe struct {
		Version int    `json:"version"`
		Nonce   string `json:"nonce"`
		Data    string `json:"data"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return false
	}
	return probe.Version == settingsEnvelopeVersion && probe.Nonce != "" && probe.Data != ""
}

// decodeSettingsFile returns the plaintext settings JSON for both file
// shapes. A missing key file is an explicit error, never a silent reset.
func decodeSettingsFile(path string, raw []byte) ([]byte, bool, error) {
	if !isSettingsEnvelope(raw) {
		return raw, false, nil
	}
	key, err := readSettingsKey(settingsKeyPathFor(path))
	if err != nil {
		return nil, true, fmt.Errorf("读取设置加密密钥失败：%w（删除或恢复 settings.key 后可重新读取）", err)
	}
	plain, err := decodeSettingsEnvelope(key, raw)
	return plain, true, err
}
