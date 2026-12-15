package matrix

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"maunium.net/go/mautrix/crypto"
	"maunium.net/go/mautrix/crypto/attachment"
	"maunium.net/go/mautrix/crypto/goolm"
	"maunium.net/go/mautrix/crypto/olm"
	"maunium.net/go/mautrix/id"
)

func TestCryptoStoreRoundTrip(t *testing.T) {
	goolmOnce.Do(goolm.Register)
	dir := t.TempDir()
	path := filepath.Join(dir, "crypto.json")
	fs, err := newFileStore(path)
	if err != nil {
		t.Fatal(err)
	}
	account := crypto.NewOlmAccount()
	if err := fs.PutAccount(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	_, identity := account.Keys()

	igs, err := crypto.NewInboundGroupSession(id.Curve25519("sender"), id.Ed25519("signing"),
		id.RoomID("!room:example.org"), "sessionkey", 0, 0, nil, false)
	if err != nil {
		t.Skipf("goolm inbound session unavailable: %v", err)
	}
	if err := fs.PutGroupSession(context.Background(), igs); err != nil {
		t.Fatal(err)
	}
	if err := fs.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".key"); err != nil {
		t.Fatalf("pickle key file missing: %v", err)
	}

	again, err := newFileStore(path)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := again.GetAccount(context.Background())
	if err != nil || loaded == nil {
		t.Fatalf("GetAccount = %v / %v", loaded, err)
	}
	_, gotIdentity := loaded.Keys()
	if gotIdentity != identity {
		t.Errorf("identity key changed across restart: %q -> %q", identity, gotIdentity)
	}
	sessions, err := again.GetSessions(context.Background(), id.SenderKey("sender"))
	if err != nil {
		t.Fatal(err)
	}
	_ = sessions
	if again.GroupSessions[id.RoomID("!room:example.org")] == nil {
		t.Error("inbound megolm session was not restored")
	}
}

func TestCryptoStoreRejectsCorruptState(t *testing.T) {
	goolmOnce.Do(goolm.Register)
	dir := t.TempDir()
	path := filepath.Join(dir, "crypto.json")
	if err := os.WriteFile(path, []byte(`{"version":999}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := newFileStore(path); err == nil {
		t.Error("unknown state version should be refused")
	}
}

func TestPickledOlmAccountRoundTrip(t *testing.T) {
	goolmOnce.Do(goolm.Register)
	acc := crypto.NewOlmAccount()
	pickled, err := acc.Internal.Pickle([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	back, err := olm.AccountFromPickled(pickled, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	_, a, _ := acc.Internal.IdentityKeys()
	_, b, _ := back.IdentityKeys()
	if a != b {
		t.Error("unpickled account has a different identity key")
	}
}

func TestDecryptAttachmentRoundTrip(t *testing.T) {
	cr := &Crypto{}
	ef := attachment.NewEncryptedFile()
	plain := []byte("the original file contents")
	cipher := ef.Encrypt(plain)
	if bytes.Equal(cipher, plain) {
		t.Fatal("ciphertext equals plaintext")
	}
	var file map[string]any
	raw, err := json.Marshal(map[string]any{
		"url": "mxc://example.org/cipher", "key": ef.Key,
		"iv": ef.InitVector, "hashes": ef.Hashes, "v": ef.Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	got, err := cr.DecryptAttachment(cipher, file)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("DecryptAttachment = %q / %v", got, err)
	}
	if _, err := cr.DecryptAttachment([]byte("tampered"), file); err == nil {
		t.Error("tampered ciphertext should be rejected")
	}
}

func TestCryptoStorePathIsPerDevice(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a, err := CryptoStorePath("@me:example.org", "DEVICE_A")
	if err != nil {
		t.Fatal(err)
	}
	b, err := CryptoStorePath("@me:example.org", "DEVICE_B")
	if err != nil {
		t.Fatal(err)
	}
	if a == b || filepath.Base(a) == "@me:example.org.json" {
		t.Errorf("crypto paths must differ per device and not leak IDs: %q / %q", a, b)
	}
}
