package matrix

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRealKeyBackupWrite verifies the write side of server-side key backup
// against a real homeserver: SSSS backup secret, signed backup version and
// session upload. No address, token, password or recovery key lives here.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN_A=<token> MATRIX_TEST_PASSWORD_A=<password> \
//	MATRIX_TEST_STATE_DIR=/tmp/matrix-e2ee-state \
//	go test -tags goolm ./matrix -run TestRealKeyBackupWrite -v
func TestRealKeyBackupWrite(t *testing.T) {
	server := os.Getenv("MATRIX_TEST_HOMESERVER")
	token := os.Getenv("MATRIX_TEST_TOKEN_A")
	password := os.Getenv("MATRIX_TEST_PASSWORD_A")
	if server == "" || token == "" || password == "" {
		t.Skip("set MATRIX_TEST_HOMESERVER, MATRIX_TEST_TOKEN_A and MATRIX_TEST_PASSWORD_A to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	c := loginReal(t, ctx, server, token, "", "")
	c.Password = password
	st := NewStore()
	st.SetIdentity(c.UserID, c.Server)
	stateRoot := os.Getenv("MATRIX_TEST_STATE_DIR")
	if stateRoot == "" {
		stateRoot = filepath.Join(os.TempDir(), "matrix-client-e2ee-test")
	}
	cr, err := NewCrypto(ctx, c, st, c.DeviceID,
		filepath.Join(stateRoot, stateKey(c.DeviceID), "crypto.json"))
	if err != nil {
		t.Fatalf("crypto init: %v", err)
	}
	// A freshly generated Olm account is not visible to /keys/query until
	// its device keys and one-time keys have been uploaded. The normal sync
	// loop does this from the OTK count; this test has no sync loop.
	// Pass -1 so mautrix asks the server for the real OTK count: repeated
	// real runs can leave this device at the server's 500-key cap, where
	// assuming 0 uploads another 50 keys and gets M_TOO_LARGE.
	if err := cr.machine.ShareKeys(ctx, -1); err != nil {
		t.Fatalf("share device keys: %v", err)
	}
	if key, err := cr.SetupCrossSigning(ctx); err != nil {
		if recovery := os.Getenv("MATRIX_TEST_RECOVERY_KEY"); recovery != "" {
			if err := cr.ImportRecoveryKey(ctx, recovery); err != nil {
				t.Fatalf("import recovery key: %v", err)
			}
		} else {
			t.Fatalf("cross-signing setup: %v", err)
		}
	} else if key == "" {
		t.Fatal("empty recovery key")
	}

	note, err := cr.EnableKeyBackup(ctx)
	if err != nil {
		t.Fatalf("enable key backup: %v", err)
	}
	t.Logf("backup: %s", note)
	if !strings.Contains(note, "版本") {
		t.Fatalf("unexpected backup result: %q", note)
	}
	// A second call must reuse the same trusted version rather than create
	// another one, and must not fail on an empty upload.
	again, err := cr.EnableKeyBackup(ctx)
	if err != nil {
		t.Fatalf("second key backup: %v", err)
	}
	if strings.Contains(again, "已新建备份版本") {
		t.Fatalf("second call created a new version: %q", again)
	}
	t.Logf("backup idempotent: %s", again)

	// The read side must be able to consume what the write side produced.
	if _, err := cr.RestoreKeyBackup(ctx); err != nil {
		t.Fatalf("restore after backup: %v", err)
	}
	if err := cr.VerifyDevice(ctx, string(c.DeviceID)); err != nil {
		t.Logf("verify device unavailable: %v", err)
	}
}
