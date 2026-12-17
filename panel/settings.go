package panel

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Settings is the app-level configuration. It deliberately holds no secrets:
// credentials live in session.json, encryption keys in the crypto store.
// The file sits in the OS config dir next to session.json with 0600 perms.
type Settings struct {
	Theme               string  `json:"theme"` // "light" or "dark"
	TextScale           float32 `json:"text_scale"`
	FontSDF             bool    `json:"font_sdf"`
	Notifications       bool    `json:"notifications"`
	NotifyPreview       bool    `json:"notify_preview"`
	SendTyping          bool    `json:"send_typing"`
	AutoMarkRead        bool    `json:"auto_mark_read"`
	E2EE                bool    `json:"e2ee"`
	MediaAutoDownload   bool    `json:"media_auto_download"`
	EncryptLocalHistory bool    `json:"encrypt_local_history"`
	EncryptSettings     bool    `json:"encrypt_settings"`
	SearchIndex         bool    `json:"search_index"`
	Backend             string  `json:"backend"`
}

func DefaultSettings() Settings {
	return Settings{
		Theme: "dark", TextScale: 1, FontSDF: false,
		Notifications: true, NotifyPreview: true,
		SendTyping: true, AutoMarkRead: true,
		E2EE: true, MediaAutoDownload: true,
		EncryptLocalHistory: false, EncryptSettings: false, SearchIndex: true,
		Backend: "auto",
	}
}

// normalize keeps a hand-edited (or older) settings file from producing a
// broken UI: unknown themes fall back to the default, scales are clamped.
func (s Settings) normalize() Settings {
	d := DefaultSettings()
	if s.Theme != "light" {
		s.Theme = d.Theme
	}
	if s.TextScale < 0.9 || s.TextScale > 1.4 {
		s.TextScale = d.TextScale
	}
	if s.Backend == "" {
		s.Backend = d.Backend
	}
	return s
}

func SettingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "matrix-client", "settings.json")
}

func LoadSettings() Settings {
	return loadSettingsFrom(SettingsPath())
}

func loadSettingsFrom(path string) Settings {
	s := DefaultSettings()
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			setSettingsLoadError(fmt.Errorf("读取设置失败：%w", err))
		} else {
			setSettingsLoadError(nil)
		}
		return s
	}
	plain, encrypted, err := decodeSettingsFile(path, data)
	if err != nil {
		// A decryption failure must not silently look like a fresh install.
		setSettingsLoadError(err)
		return DefaultSettings()
	}
	setSettingsLoadError(nil)
	if err := json.Unmarshal(plain, &s); err != nil {
		return DefaultSettings()
	}
	s = s.normalize()
	// The flag lives inside the encrypted payload; the on-disk shape alone
	// decides whether the next save should keep encrypting.
	s.EncryptSettings = encrypted
	return s
}

func SaveSettings(s Settings) error { return saveSettingsTo(SettingsPath(), s) }

func saveSettingsTo(path string, s Settings) error {
	s = s.normalize()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if s.EncryptSettings {
		key, err := loadOrCreateSettingsKey(settingsKeyPathFor(path))
		if err != nil {
			return err
		}
		data, err = encodeSettingsEnvelope(key, data)
		if err != nil {
			return err
		}
		data = append(data, '\n')
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
