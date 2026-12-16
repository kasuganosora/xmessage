package matrix

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestRealSASVerification drives an actual emoji SAS verification between two
// devices of one account on a real homeserver, using the same /sync dispatch
// path the app uses. Self-verification is the flow that does not require the
// SSSS recovery key: cross-user verification signs the peer's master key and
// needs a user-signing private key (ImportRecoveryKey in the UI).
// Environment-gated; no address, token or account name in the repo.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN_A=<token-a> MATRIX_TEST_PASSWORD_A=<password-a> \
//	MATRIX_TEST_STATE_DIR=/tmp/matrix-e2ee-state \
//	go test -tags goolm ./matrix -run TestRealSASVerification -v
func TestRealSASVerification(t *testing.T) {
	server := os.Getenv("MATRIX_TEST_HOMESERVER")
	tokenA := os.Getenv("MATRIX_TEST_TOKEN_A")
	passA := os.Getenv("MATRIX_TEST_PASSWORD_A")
	if server == "" || tokenA == "" || passA == "" {
		t.Skip("set MATRIX_TEST_HOMESERVER, MATRIX_TEST_TOKEN_A and MATRIX_TEST_PASSWORD_A to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	alice := loginReal(t, ctx, server, tokenA, "", "")
	userA, err := alice.Whoami(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A fresh login is a second device of the same user. Its crypto state has
	// its own directory keyed by the new device ID.
	other, err := NewClient(server, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Login(ctx, userA, passA); err != nil {
		t.Fatalf("second device login: %v", err)
	}
	other.SyncTimeout = 2 * time.Second
	stateRoot := os.Getenv("MATRIX_TEST_STATE_DIR")
	if stateRoot == "" {
		stateRoot = filepath.Join(os.TempDir(), "matrix-client-sas-test")
	}
	storeA, storeOther := NewStore(), NewStore()
	crA, err := NewCrypto(ctx, alice, storeA, alice.DeviceID,
		filepath.Join(stateRoot, stateKey(alice.DeviceID), "crypto.json"))
	if err != nil {
		t.Fatalf("first crypto: %v", err)
	}
	crOther, err := NewCrypto(ctx, other, storeOther, other.DeviceID,
		filepath.Join(stateRoot, stateKey(other.DeviceID), "crypto.json"))
	if err != nil {
		t.Fatalf("second crypto: %v", err)
	}
	pollSync(t, ctx, alice, storeA, crA)
	pollSync(t, ctx, other, storeOther, crOther)
	if err := crA.verification.Start(ctx, userA); err != nil {
		t.Fatalf("start verification: %v", err)
	}
	t.Logf("sent verification request from %s to the account's other devices", alice.DeviceID)

	accepted, started, confirmed := false, false, false
	for attempt := 0; attempt < 30; attempt++ {
		pollSync(t, ctx, other, storeOther, crOther)
		pollSync(t, ctx, alice, storeA, crA)
		a, b := crA.verification.Snapshot(), crOther.verification.Snapshot()
		if !accepted && b.Stage == VerifyRequested {
			if err := crOther.verification.Accept(ctx); err != nil {
				t.Fatalf("accept: %v", err)
			}
			accepted = true
			t.Log("second device accepted the request")
		}
		if !started && a.Stage == VerifyReady {
			if err := crA.verification.BeginSAS(ctx); err != nil {
				t.Fatalf("start SAS: %v", err)
			}
			started = true
			t.Log("SAS started")
		}
		if !confirmed && a.Stage == VerifyEmoji && b.Stage == VerifyEmoji {
			if len(a.Emojis) == 0 || len(a.Emojis) != len(b.Emojis) {
				t.Fatalf("emoji lists differ in length: A=%d B=%d", len(a.Emojis), len(b.Emojis))
			}
			for i := range a.Emojis {
				if a.Emojis[i] != b.Emojis[i] {
					t.Fatalf("emoji %d differs: %q vs %q", i, a.Emojis[i], b.Emojis[i])
				}
			}
			if err := crA.verification.Confirm(ctx); err != nil {
				t.Fatalf("first confirm: %v", err)
			}
			if err := crOther.verification.Confirm(ctx); err != nil {
				t.Fatalf("second confirm: %v", err)
			}
			confirmed = true
			t.Logf("both sides confirmed %d emojis", len(a.Emojis))
		}
		if a.Stage == VerifyDone && b.Stage == VerifyDone {
			t.Log("SAS verification done on both devices")
			return
		}
		if a.Stage == VerifyCancelled || b.Stage == VerifyCancelled {
			t.Fatalf("verification cancelled: A=%s B=%s", a.Reason, b.Reason)
		}
	}
	a, b := crA.verification.Snapshot(), crOther.verification.Snapshot()
	t.Fatalf("verification did not finish: A=%s B=%s accepted=%v started=%v confirmed=%v",
		a.Stage, b.Stage, accepted, started, confirmed)
}
