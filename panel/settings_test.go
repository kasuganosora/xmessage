package panel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsRoundTripAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "settings.json")
	s := DefaultSettings()
	s.Theme = "dark"
	s.TextScale = 1.2
	s.Notifications = false
	if err := saveSettingsTo(path, s); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("settings perms = %v, want 0600", info.Mode().Perm())
	}
	got := loadSettingsFrom(path)
	if got.Theme != "dark" || got.TextScale != 1.2 || got.Notifications {
		t.Fatalf("round trip mismatch: %+v", got)
	}
	if !got.E2EE || !got.SendTyping || !got.AutoMarkRead {
		t.Fatal("defaults for untouched fields were lost")
	}
}

func TestSettingsNormalizeRepairsHandEditedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"theme":"neon","text_scale":9,"backend":""}`), 0600); err != nil {
		t.Fatal(err)
	}
	got := loadSettingsFrom(path)
	if got.Theme != "light" || got.TextScale != 1 || got.Backend != "auto" {
		t.Fatalf("normalize = %+v", got)
	}
	if err := os.WriteFile(path, []byte(`{broken`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := loadSettingsFrom(path); got != DefaultSettings() {
		t.Fatalf("corrupt file should fall back to defaults: %+v", got)
	}
}

func TestSettingsRowsCoverEveryToggle(t *testing.T) {
	c := testController()
	c.settings = DefaultSettings()
	rows := c.appSettingsRows()
	want := []string{"theme", "scale", "notifications", "notify_preview", "send_typing",
		"auto_mark_read", "media_auto_download", "search_index", "font_sdf", "e2ee",
		"encrypt_local_history", "encrypt_settings", "backend", "pushrules", "login", "reset"}
	if len(rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(rows), len(want))
	}
	for i, key := range want {
		if rows[i].Key != "set:"+key {
			t.Fatalf("row %d = %q, want set:%s", i, rows[i].Key, key)
		}
	}
}

func TestSettingsActionsApplyAndPersist(t *testing.T) {
	c := testController()
	c.settings = DefaultSettings()
	var saved Settings
	c.settingsSaver = func(s Settings) error { saved = s; return nil }

	c.settingsAction("theme")
	if c.settings.Theme != "dark" || light != darkPalette {
		t.Fatal("dark theme was not applied")
	}
	c.settingsAction("theme")
	if light != lightPalette {
		t.Fatal("light theme was not restored")
	}
	for _, key := range []string{"notifications", "send_typing", "auto_mark_read", "e2ee", "encrypt_local_history"} {
		c.settingsAction(key)
	}
	if c.settings.Notifications || c.settings.SendTyping || c.settings.AutoMarkRead ||
		c.settings.E2EE || !c.settings.EncryptLocalHistory {
		t.Fatalf("toggles did not land: %+v", c.settings)
	}
	if saved.Theme != "light" || saved.EncryptLocalHistory != true {
		t.Fatalf("saver did not receive final settings: %+v", saved)
	}
	c.settingsAction("reset")
	if c.settings != DefaultSettings() {
		t.Fatalf("reset = %+v", c.settings)
	}
}

func TestScaleCycle(t *testing.T) {
	got := []string{}
	s := float32(1)
	for i := 0; i < 4; i++ {
		s = nextScale(s)
		got = append(got, scaleLabel(s))
	}
	if strings.Join(got, ",") != "较大,最大,较小,标准" {
		t.Fatalf("scale cycle = %v", got)
	}
}
