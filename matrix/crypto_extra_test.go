package matrix

import (
	"context"
	"fmt"
	"testing"

	"maunium.net/go/mautrix/crypto"
	"maunium.net/go/mautrix/id"
)

func TestTrustString(t *testing.T) {
	cases := map[id.TrustState]string{
		id.TrustStateVerified:             "已验证",
		id.TrustStateBlacklisted:          "已拉黑",
		id.TrustStateUnknownDevice:        "未知设备",
		id.TrustStateCrossSignedVerified:  "交叉签名信任",
		id.TrustStateBackup:               "来自备份",
		id.TrustStateCrossSignedUntrusted: "未验证",
	}
	for state, want := range cases {
		if got := trustString(state); got != want {
			t.Errorf("trust %d: got %q want %q", state, got, want)
		}
	}
}

func TestNoteMissingKeyQueuesOnlyNoSession(t *testing.T) {
	pendingKeys.Lock()
	pendingKeys.queued = map[string]pendingKey{}
	pendingKeys.Unlock()
	ev := Event{Type: "m.room.encrypted", Sender: "@b:example.org", Content: map[string]any{
		"session_id": "sess1", "sender_key": "key1",
	}}
	noteMissingKey("!r:example.org", ev, fmt.Errorf("other failure"))
	pendingKeys.Lock()
	n := len(pendingKeys.queued)
	pendingKeys.Unlock()
	if n != 0 {
		t.Fatal("unrelated failure queued a key request")
	}
	noteMissingKey("!r:example.org", ev, fmt.Errorf("wrapped: %w", crypto.ErrNoSessionFound))
	pendingKeys.Lock()
	p, ok := pendingKeys.queued["sess1"]
	pendingKeys.Unlock()
	if !ok || p.RoomID != "!r:example.org" || p.SessionID != "sess1" || p.SenderKey != "key1" {
		t.Fatalf("missing key not queued: %+v", p)
	}
	pendingKeys.Lock()
	pendingKeys.queued = map[string]pendingKey{}
	pendingKeys.Unlock()
}

func TestCryptoFacadeWithoutCrypto(t *testing.T) {
	s := &Session{}
	ctx := context.Background()
	if lines := s.CryptoDevices(); len(lines) == 0 {
		t.Fatal("expected a diagnostic line")
	}
	if _, err := s.SetupCrossSigning(ctx); err == nil {
		t.Fatal("setup must fail without crypto")
	}
	if _, err := s.ExportRecoveryKey(ctx); err == nil {
		t.Fatal("export must fail without crypto")
	}
	if err := s.ImportRecoveryKey(ctx, "key"); err == nil {
		t.Fatal("import must fail without crypto")
	}
	if _, err := s.RestoreKeyBackup(ctx); err == nil {
		t.Fatal("backup restore must fail without crypto")
	}
	if _, err := s.ExportSeeds(ctx); err == nil {
		t.Fatal("seed export must fail without crypto")
	}
	if err := s.ImportSeeds(ctx, "abc"); err == nil {
		t.Fatal("seed import must fail without crypto")
	}
}

func TestRecoveryKeyIsNotWritableWithoutValue(t *testing.T) {
	cr := &Crypto{}
	if _, err := cr.ExportRecoveryKey(); err == nil {
		t.Fatal("empty recovery key must not be exported")
	}
	if err := cr.ImportRecoveryKey(context.Background(), ""); err == nil {
		t.Fatal("empty recovery key must be rejected")
	}
}
