package matrix

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/crypto"
	"maunium.net/go/mautrix/crypto/backup"
	"maunium.net/go/mautrix/crypto/goolm"
	"maunium.net/go/mautrix/crypto/olm"
	"maunium.net/go/mautrix/id"
)

// The write path must produce a session_data blob that the read side can
// decrypt with the same backup key (the real homeserver test covers version
// creation and idempotency; this one covers the encrypted payload).
func TestUploadGroupSessionsPayload(t *testing.T) {
	goolm.Register()
	var captured []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPut || req.URL.Path != "/_matrix/client/v3/room_keys/keys" {
			t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
		}
		if req.URL.Query().Get("version") != "1" {
			t.Errorf("version query = %q", req.URL.Query().Get("version"))
		}
		captured, _ = io.ReadAll(req.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"count":1,"etag":"e"}`)
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	mc := &mautrix.Client{
		HomeserverURL: base, AccessToken: "token", UserID: "@me:example.org",
		DeviceID: "DEV", Client: srv.Client(),
	}
	ms := crypto.NewMemoryStore(nil)
	cr := &Crypto{client: mc, machine: crypto.NewOlmMachine(mc, nil, ms, nil)}

	ogs, err := olm.NewOutboundGroupSession()
	if err != nil {
		t.Fatal(err)
	}
	igs, err := crypto.NewInboundGroupSession(
		id.SenderKey("sender-key"), id.Ed25519("signing-key"), id.RoomID("!r:example.org"),
		ogs.Key(), time.Hour, 100, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := ms.PutGroupSession(context.Background(), igs); err != nil {
		t.Fatal(err)
	}
	bk, err := backup.NewMegolmBackupKey()
	if err != nil {
		t.Fatal(err)
	}
	n, err := cr.uploadGroupSessions(context.Background(), "1", bk)
	if err != nil || n != 1 {
		t.Fatalf("upload: n=%d err=%v", n, err)
	}
	var payload mautrix.ReqKeyBackup
	if err := json.Unmarshal(captured, &payload); err != nil {
		t.Fatalf("decode request: %v (body %s)", err, captured)
	}
	room, ok := payload.Rooms[id.RoomID("!r:example.org")]
	if !ok || len(room.Sessions) != 1 {
		t.Fatalf("room sessions missing: %+v", payload.Rooms)
	}
	var data mautrix.ReqKeyBackupData
	for _, d := range room.Sessions {
		data = d
	}
	// A fresh session's first known index is 0; the request must carry the
	// session's own value rather than a hardcoded one.
	if data.FirstMessageIndex != 0 {
		t.Fatalf("first_message_index = %d", data.FirstMessageIndex)
	}
	var enc backup.EncryptedSessionData[backup.MegolmSessionData]
	if err := json.Unmarshal(data.SessionData, &enc); err != nil {
		t.Fatalf("decode session_data: %v", err)
	}
	plain, err := enc.Decrypt(bk)
	if err != nil {
		t.Fatalf("decrypt session_data: %v", err)
	}
	if plain.Algorithm != id.AlgorithmMegolmV1 || plain.SessionKey == "" {
		t.Fatalf("decrypted session: %+v", plain)
	}
	// Uploaded sessions are marked so a second run does not re-upload them.
	left, err := ms.GetGroupSessionsWithoutKeyBackupVersion(context.Background(), "1").AsList()
	if err != nil || len(left) != 0 {
		t.Fatalf("sessions not marked as backed up: %v %d", err, len(left))
	}
}
