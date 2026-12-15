package matrix

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"maunium.net/go/mautrix/crypto/goolm"
)

// A freshly created Olm account must be persisted and uploaded before the
// first /sync. Otherwise the machine holds an account that neither the state
// file nor the homeserver knows about, and restarts silently rotate the
// identity key under a device ID that is already registered.
func TestNewCryptoPersistsFreshOlmAccount(t *testing.T) {
	goolmOnce.Do(goolm.Register)
	var uploads []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != apiPrefix+"/keys/upload" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode upload: %v", err)
		}
		uploads = append(uploads, body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"one_time_key_counts":{"signed_curve25519":50}}`)
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	c.Token, c.UserID, c.DeviceID = "test-token", "@me:example.org", "DEVICE"
	st := NewStore()
	st.SetIdentity(c.UserID, c.Server)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "crypto.json")

	cr, err := NewCrypto(ctx, c, st, c.DeviceID, path)
	if err != nil {
		t.Fatalf("first NewCrypto: %v", err)
	}
	_ = cr
	if len(uploads) != 1 {
		t.Fatalf("first start made %d key uploads, want 1", len(uploads))
	}
	if uploads[0]["device_keys"] == nil {
		t.Error("initial device keys were not uploaded")
	}
	fs, err := newFileStore(path)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := fs.GetAccount(ctx)
	if err != nil || acc == nil {
		t.Fatalf("olm account was not persisted: %v / %v", acc, err)
	}
	_, identity := acc.Keys()

	// A restart with the same device must reuse the persisted account.
	cr2, err := NewCrypto(ctx, c, st, c.DeviceID, path)
	if err != nil {
		t.Fatalf("second NewCrypto: %v", err)
	}
	_ = cr2
	if len(uploads) != 1 {
		t.Errorf("restart uploaded keys again: %d uploads", len(uploads))
	}
	fs2, err := newFileStore(path)
	if err != nil {
		t.Fatal(err)
	}
	acc2, err := fs2.GetAccount(ctx)
	if err != nil || acc2 == nil {
		t.Fatalf("olm account lost after restart: %v / %v", acc2, err)
	}
	_, identity2 := acc2.Keys()
	if identity2 != identity {
		t.Errorf("identity key rotated across restart: %q -> %q", identity, identity2)
	}
}
