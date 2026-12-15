package matrix

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// AccountBook keeps the saved logins so one process can be relaunched with
// another identity. Each account gets its own session file and therefore its
// own persisted transcript and crypto state.
type AccountBook struct {
	Active   string    `json:"active"`
	Accounts []Account `json:"accounts"`
}

type Account struct {
	UserID   string `json:"user_id"`
	Server   string `json:"server"`
	DeviceID string `json:"device_id,omitempty"`
	File     string `json:"file"`
}

func AccountsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "matrix-client", "accounts.json"), nil
}

func LoadAccounts() (AccountBook, error) {
	var b AccountBook
	path, err := AccountsPath()
	if err != nil {
		return b, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return b, err
	}
	if err := json.Unmarshal(data, &b); err != nil {
		return b, err
	}
	return b, nil
}

func (b *AccountBook) Save() error {
	path, err := AccountsPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0600)
}

// Upsert registers a login and makes it active. Accounts are keyed by user
// ID plus device ID so two devices of one user can coexist.
func (b *AccountBook) Upsert(a Account) {
	for i := range b.Accounts {
		if b.Accounts[i].UserID == a.UserID && b.Accounts[i].DeviceID == a.DeviceID {
			b.Accounts[i] = a
			b.Active = a.UserID + "|" + a.DeviceID
			return
		}
	}
	b.Accounts = append(b.Accounts, a)
	b.Active = a.UserID + "|" + a.DeviceID
}

func (b *AccountBook) Find(key string) (Account, bool) {
	for _, a := range b.Accounts {
		if a.UserID+"|"+a.DeviceID == key {
			return a, true
		}
	}
	return Account{}, false
}

// SessionFileFor derives a private session file name from the account key.
func SessionFileFor(key string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(dir, "matrix-client", "sessions", hex.EncodeToString(sum[:8])+".json"), nil
}
