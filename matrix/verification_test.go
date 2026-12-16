package matrix

import (
	"context"
	"testing"

	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

func TestVerificationCallbacksTrackStages(t *testing.T) {
	changes := 0
	v := &VerificationManager{changed: func() { changes++ }}
	if v.Snapshot().Stage != VerifyIdle {
		t.Fatal("new manager should be idle")
	}
	v.VerificationRequested(context.Background(), "txn1", "@peer:example.org", "DEV1")
	if got := v.Snapshot(); got.Stage != VerifyRequested || got.Peer != "@peer:example.org" || got.TxnID != "txn1" {
		t.Fatalf("requested = %+v", got)
	}
	v.VerificationReady(context.Background(), "txn1", "DEV1", true, false, nil)
	if got := v.Snapshot(); got.Stage != VerifyReady || !got.SupportsSAS {
		t.Fatalf("ready = %+v", got)
	}
	v.ShowSAS(context.Background(), "txn1", []rune{'🐶', '🎩'}, []string{"Dog", "Top Hat"}, []int{1, 2, 3})
	got := v.Snapshot()
	if got.Stage != VerifyEmoji || len(got.Emojis) != 2 || len(got.Decimals) != 3 {
		t.Fatalf("emoji = %+v", got)
	}
	// Snapshot must be detached: mutating it cannot alter the live transaction.
	got.Emojis[0] = '💣'
	if v.Snapshot().Emojis[0] != '🐶' {
		t.Fatal("snapshot leaked the emoji slice")
	}
	v.VerificationDone(context.Background(), "txn1", event.VerificationMethodSAS)
	if v.Snapshot().Stage != VerifyDone {
		t.Fatal("done stage missing")
	}
	v.VerificationCancelled(context.Background(), "txn1", event.VerificationCancelCodeUser, "")
	if got := v.Snapshot(); got.Stage != VerifyCancelled || got.Reason != "m.user" {
		t.Fatalf("cancel = %+v", got)
	}
	v.Dismiss(context.Background())
	if v.Snapshot().Stage != VerifyIdle {
		t.Fatal("dismiss did not clear the state")
	}
	if changes < 6 {
		t.Fatalf("UI change notifications = %d", changes)
	}
}

func TestVerificationTxnAndNoopPaths(t *testing.T) {
	v := &VerificationManager{}
	if v.txn(VerificationState{TxnID: "abc"}) != id.VerificationTransactionID("abc") {
		t.Fatal("txn id conversion failed")
	}
	if err := v.Start(context.Background(), ""); err == nil {
		t.Fatal("empty user should be rejected")
	}
	if err := v.Cancel(context.Background()); err != nil {
		t.Fatalf("cancel without transaction should be a no-op: %v", err)
	}
	v.Dismiss(context.Background())
}

func TestSessionVerificationWithoutCrypto(t *testing.T) {
	s := NewSession(nil, NewStore())
	if got := s.VerificationState(); got.Stage != VerifyIdle {
		t.Fatal("state should be idle without crypto")
	}
	if err := s.StartVerification(context.Background(), "@peer:example.org"); err == nil {
		t.Fatal("verification must fail clearly without E2EE")
	}
	if err := s.ConfirmSAS(context.Background()); err == nil {
		t.Fatal("confirm must fail clearly without E2EE")
	}
	s.DismissVerification(context.Background())
}

func TestSessionDMPeer(t *testing.T) {
	store := NewStore()
	store.SetIdentity("@me:example.org", "https://example.org")
	store.ApplySync(syncFromExtraJSON(t, `{
      "next_batch":"s1",
      "account_data":{"events":[
        {"type":"m.direct","content":{"@peer:example.org":["!dm:example.org"]}}
      ]},
      "rooms":{"join":{"!dm:example.org":{"state":{"events":[
        {"type":"m.room.member","state_key":"@me:example.org","event_id":"$m1","sender":"@me:example.org","origin_server_ts":1,"content":{"membership":"join","displayname":"Me"}},
        {"type":"m.room.member","state_key":"@peer:example.org","event_id":"$m2","sender":"@peer:example.org","origin_server_ts":2,"content":{"membership":"join","displayname":"Peer"}}
      ]}}}}
    }`))
	s := NewSession(nil, store)
	if got := s.DMPeer("!dm:example.org"); got != "@peer:example.org" {
		t.Fatalf("DM peer = %q", got)
	}
	if got := s.DMPeer("!other:example.org"); got != "" {
		t.Fatalf("non-DM peer = %q", got)
	}
}
