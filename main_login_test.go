package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"matrix-client/matrix"
	"matrix-client/panel"
)

// TestRealGUILogin verifies the exact bootstrap path used by the in-app
// login form against a real homeserver. Environment-gated like the other
// real tests; no address, token or account name lives in the repository.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN=<token> \
//	go test -tags goolm . -run TestRealGUILogin -v
func TestRealGUILogin(t *testing.T) {
	server := os.Getenv("MATRIX_TEST_HOMESERVER")
	token := os.Getenv("MATRIX_TEST_TOKEN")
	if server == "" || token == "" {
		t.Skip("set MATRIX_TEST_HOMESERVER and MATRIX_TEST_TOKEN to run")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx, cancel := context.WithCancel(context.Background())
	// The sync goroutine flushes history on shutdown; let it finish before
	// t.TempDir tries to remove the config tree (cleanups run LIFO).
	t.Cleanup(func() {
		cancel()
		time.Sleep(200 * time.Millisecond)
	})
	store := matrix.NewStore()
	settings := panel.DefaultSettings()
	settings.E2EE = false // crypto state is covered by matrix tests
	rt := &appRuntime{
		ctx: ctx, store: store,
		sessPath: filepath.Join(home, "session.json"),
		settings: settings,
	}
	who, err := rt.login(panel.LoginRequest{Server: server, Token: token})
	if err != nil {
		t.Fatalf("in-app login: %v", err)
	}
	if who == "" || rt.session == nil {
		t.Fatal("login did not install a session")
	}
	if store.Snapshot().Server == "" {
		t.Fatal("store identity was not set")
	}
	saved, err := loadSession(rt.sessPath)
	if err != nil || saved.Token != token || saved.Server == "" {
		t.Fatalf("saved session = %+v / %v", saved, err)
	}
	if info, err := os.Stat(rt.sessPath); err != nil ||
		(runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		// Windows derives FileMode from the read-only attribute (0666/0444)
		// and cannot represent owner-only bits.
		t.Fatalf("session perms = %v / %v", info, err)
	}
	// /sync must actually be running; give the first immediate poll a moment.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if store.Snapshot().Connected {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("sync loop did not connect")
}
