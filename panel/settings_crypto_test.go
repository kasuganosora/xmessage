package panel

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncryptedSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s := DefaultSettings()
	s.EncryptSettings = true
	s.Theme = "dark"
	s.TextScale = 1.2
	s.Notifications = false
	if err := saveSettingsTo(path, s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"theme"`) || strings.Contains(string(raw), "dark") {
		t.Fatalf("encrypted settings file leaked plaintext: %s", raw)
	}
	var env settingsEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Version != settingsEnvelopeVersion ||
		env.Nonce == "" || env.Data == "" {
		t.Fatalf("envelope = %+v / %v", env, err)
	}
	keyInfo, err := os.Stat(settingsKeyPathFor(path))
	if err != nil {
		t.Fatal(err)
	}
	requireOwnerOnlyPerm(t, keyInfo)
	if keyInfo.Size() != settingsKeySize {
		t.Fatalf("key file = %v / %d bytes", keyInfo.Mode().Perm(), keyInfo.Size())
	}
	got := loadSettingsFrom(path)
	if err := SettingsLoadError(); err != nil {
		t.Fatalf("unexpected load error: %v", err)
	}
	if got != s {
		t.Fatalf("round trip mismatch: %+v, want %+v", got, s)
	}
	// Two saves must use different nonces but the same key.
	first := env.Nonce
	if err := saveSettingsTo(path, s); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	if env.Nonce == first {
		t.Fatal("nonce reused across encrypted saves")
	}
	if got := loadSettingsFrom(path); got != s {
		t.Fatalf("second round trip = %+v", got)
	}
}

func TestEncryptedSettingsToggleAndPlaintextFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	// Encrypt, then turn the toggle off: the file becomes plaintext again.
	s := DefaultSettings()
	s.EncryptSettings = true
	s.Theme = "dark"
	if err := saveSettingsTo(path, s); err != nil {
		t.Fatal(err)
	}
	got := loadSettingsFrom(path)
	if !got.EncryptSettings || got.Theme != "dark" {
		t.Fatalf("encrypted load = %+v", got)
	}
	got.EncryptSettings = false
	if err := saveSettingsTo(path, got); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !isSettingsEnvelope(raw) && !strings.Contains(string(raw), `"theme": "dark"`) {
		t.Fatalf("plaintext save = %s", raw)
	}
	if got := loadSettingsFrom(path); got.EncryptSettings || got.Theme != "dark" {
		t.Fatalf("plaintext load = %+v", got)
	}
}

func TestEncryptedSettingsMissingKeyAndTampering(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s := DefaultSettings()
	s.EncryptSettings = true
	s.Theme = "dark"
	if err := saveSettingsTo(path, s); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(settingsKeyPathFor(path)); err != nil {
		t.Fatal(err)
	}
	if got := loadSettingsFrom(path); got != DefaultSettings() {
		t.Fatalf("missing key must fall back to defaults: %+v", got)
	}
	if err := SettingsLoadError(); err == nil || !strings.Contains(err.Error(), "settings.key") {
		t.Fatalf("missing key error = %v", err)
	}
	// Restore the key and check tamper detection on the ciphertext.
	key := make([]byte, settingsKeySize)
	for i := range key {
		key[i] = byte(i + 1)
	}
	if err := os.WriteFile(settingsKeyPathFor(path), key, 0600); err != nil {
		t.Fatal(err)
	}
	if err := SettingsLoadError(); err == nil {
		t.Fatal("SettingsLoadError is global state; check before load")
	}
	if got := loadSettingsFrom(path); got != DefaultSettings() {
		t.Fatalf("wrong key must fall back to defaults: %+v", got)
	}
	if err := SettingsLoadError(); err == nil || !strings.Contains(err.Error(), "解密失败") {
		t.Fatalf("tamper/wrong key error = %v", err)
	}
}

func TestSettingsEncryptToggleFromUI(t *testing.T) {
	c := testController()
	c.settings = DefaultSettings()
	var saved Settings
	c.settingsSaver = func(s Settings) error { saved = s; return nil }
	c.settingsAction("encrypt_settings")
	if !c.settings.EncryptSettings || !saved.EncryptSettings {
		t.Fatalf("toggle = %+v / saved %+v", c.settings, saved)
	}
	rows := c.appSettingsRows()
	found := false
	for _, row := range rows {
		if row.Key == "set:encrypt_settings" && strings.Contains(row.Label, "开启") {
			found = true
		}
	}
	if !found {
		t.Fatal("settings sheet does not show the encryption state")
	}
	setSettingsLoadError(nil)
}
