package matrix

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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

// Persister owns one file per account/device pair. The name is a digest so
// user IDs containing ':' or '/' cannot escape the directory.
type Persister struct{ path string }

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
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("读取本地历史失败: %w", err)
	}
	if out.Version != persistVersion {
		return out, fmt.Errorf("本地历史版本不兼容: %d", out.Version)
	}
	return out, nil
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
	data, err := json.Marshal(st)
	if err != nil {
		return err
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
