package matrix

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPersisterEncryptsLocalHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	p := &Persister{path: path}
	p.SetEncryptionKey("an-access-token")
	st := PersistedState{
		UserID: "@me:example.org", Server: "https://example.org",
		Messages: map[string][]Message{"!r:example.org": {{ID: "$1", Body: "秘密内容"}}},
	}
	if err := p.Save(st); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "秘密内容") || !strings.Contains(string(raw), `"data"`) {
		t.Fatalf("history is not encrypted: %s", raw)
	}
	got, err := p.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Messages["!r:example.org"][0].Body != "秘密内容" {
		t.Fatalf("decrypted body = %+v", got.Messages)
	}
	// A different token cannot open the transcript.
	q := &Persister{path: path}
	q.SetEncryptionKey("another-token")
	if _, err := q.Load(); err == nil {
		t.Fatal("a different token must not decrypt the history")
	}
	// Missing key is an explicit error, not a silent empty transcript.
	r := &Persister{path: path}
	if _, err := r.Load(); err == nil {
		t.Fatal("loading encrypted history without a key must fail")
	}
}

func TestPersisterPlaintextStillWorks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	p := &Persister{path: path}
	st := PersistedState{UserID: "@me:example.org", Messages: map[string][]Message{}}
	if err := p.Save(st); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Load(); err != nil {
		t.Fatal(err)
	}
	// Turning encryption on rewrites the same file on the next save.
	p.SetEncryptionKey("token")
	if err := p.Save(st); err != nil {
		t.Fatal(err)
	}
	if !p.Encrypted() {
		t.Fatal("encryption flag missing")
	}
	if _, err := p.Load(); err != nil {
		t.Fatal(err)
	}
	p.SetEncryptionKey("")
	if p.Encrypted() {
		t.Fatal("empty token should disable encryption")
	}
}
