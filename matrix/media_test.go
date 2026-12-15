package matrix

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"maunium.net/go/mautrix/crypto/attachment"
)

func TestParseMXC(t *testing.T) {
	for _, tc := range []struct {
		uri, server, id string
		ok              bool
	}{
		{"mxc://example.org/abc123", "example.org", "abc123", true},
		{"mxc://example.internal:8448/A_B-c", "example.internal:8448", "A_B-c", true},
		{"https://example.org/abc", "", "", false},
		{"mxc://example.org", "", "", false},
		{"mxc:///abc", "", "", false},
		{"mxc://example.org/a/b", "", "", false},
		{"mxc://example.org/..", "", "", false},
		{"mxc://../abc", "", "", false},
	} {
		server, id, err := ParseMXC(tc.uri)
		if (err == nil) != tc.ok {
			t.Errorf("ParseMXC(%q) err=%v, want ok=%v", tc.uri, err, tc.ok)
			continue
		}
		if tc.ok && (server != tc.server || id != tc.id) {
			t.Errorf("ParseMXC(%q) = %q / %q", tc.uri, server, id)
		}
	}
}

func TestUploadDownloadRoundTrip(t *testing.T) {
	body := []byte("fake-png-bytes")
	var uploaded []byte
	var uploadType, uploadName string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/_matrix/media/v3/upload"):
			uploaded, _ = io.ReadAll(r.Body)
			uploadType = r.Header.Get("Content-Type")
			uploadName = r.URL.Query().Get("filename")
			_, _ = w.Write([]byte(`{"content_uri":"mxc://example.org/media123"}`))
		case strings.HasPrefix(r.URL.Path, "/_matrix/client/v1/media/download/"):
			if r.URL.Path != "/_matrix/client/v1/media/download/example.org/media123" {
				t.Errorf("unexpected download path %q", r.URL.Path)
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(body)
		case strings.HasPrefix(r.URL.Path, "/_matrix/client/v1/media/thumbnail/"):
			if r.URL.Query().Get("width") != "320" || r.URL.Query().Get("method") != "scale" {
				t.Errorf("unexpected thumbnail query %q", r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("thumb"))
		case strings.HasPrefix(r.URL.Path, "/_matrix/media/v3/"):
			t.Errorf("legacy media endpoint should not be used: %q", r.URL.Path)
			w.WriteHeader(404)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	uri, err := c.Upload(context.Background(), "pic.png", "image/png", body)
	if err != nil || uri != "mxc://example.org/media123" {
		t.Fatalf("Upload = %q / %v", uri, err)
	}
	if string(uploaded) != string(body) || uploadType != "image/png" || uploadName != "pic.png" {
		t.Errorf("upload request = %q / %q / %q", uploaded, uploadType, uploadName)
	}
	got, ct, err := c.DownloadMedia(context.Background(), uri, 0, 0)
	if err != nil || string(got) != string(body) || ct != "image/png" {
		t.Errorf("DownloadMedia = %q / %q / %v", got, ct, err)
	}
	thumb, _, err := c.DownloadMedia(context.Background(), uri, 320, 240)
	if err != nil || string(thumb) != "thumb" {
		t.Errorf("thumbnail = %q / %v", thumb, err)
	}
	if _, err := c.Upload(context.Background(), "empty", "", nil); err == nil {
		t.Error("empty upload should fail")
	}
}

func TestDownloadMediaFallback(t *testing.T) {
	var legacyHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/_matrix/client/v1/media/download/") {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"errcode":"M_NOT_FOUND","error":"Not found"}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/_matrix/media/v3/download/") {
			legacyHits++
			_, _ = w.Write([]byte("legacy"))
			return
		}
		t.Errorf("unexpected path %q", r.URL.Path)
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, srv.Client())
	got, _, err := c.DownloadMedia(context.Background(), "mxc://example.org/abc", 0, 0)
	if err != nil || string(got) != "legacy" || legacyHits != 1 {
		t.Fatalf("fallback = %q / %v / hits=%d", got, err, legacyHits)
	}
}

func TestDownloadMediaDoesNotMaskServerErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		_, _ = w.Write([]byte(`{"errcode":"M_UNKNOWN","error":"boom"}`))
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, srv.Client())
	if _, _, err := c.DownloadMedia(context.Background(), "mxc://example.org/abc", 0, 0); err == nil {
		t.Fatal("a 500 must be surfaced, not retried on the legacy endpoint")
	}
}

func TestUploadRejectsInvalidResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"content_uri":"https://example.org/abc"}`))
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, srv.Client())
	if _, err := c.Upload(context.Background(), "f", "", []byte("x")); err == nil {
		t.Error("non-mxc content_uri should be rejected")
	}
}

func TestParseAttachmentPlainAndEncrypted(t *testing.T) {
	plain := map[string]any{
		"msgtype": "m.image", "body": "pic.png", "filename": "照片.png",
		"url":  "mxc://example.org/abc",
		"info": map[string]any{"mimetype": "image/png", "size": float64(1234), "w": float64(80), "h": float64(40)},
	}
	a := parseAttachment(plain, "m.image")
	if a == nil || a.URI != "mxc://example.org/abc" || a.Filename != "照片.png" ||
		a.MimeType != "image/png" || a.Size != 1234 || a.Width != 80 || a.Height != 40 {
		t.Fatalf("plain attachment = %+v", a)
	}
	if a.EncryptedFile != nil {
		t.Error("plain attachment must not be marked encrypted")
	}

	enc := map[string]any{
		"msgtype": "m.file", "body": "report.pdf", "filename": "report.pdf",
		"file": map[string]any{"url": "mxc://example.org/cipher", "key": map[string]any{}, "iv": "iv", "v": "v2"},
		"info": map[string]any{"mimetype": "application/pdf", "size": float64(99)},
	}
	b := parseAttachment(enc, "m.file")
	if b == nil || b.URI != "mxc://example.org/cipher" || b.EncryptedFile == nil ||
		b.MimeType != "application/pdf" || b.Size != 99 {
		t.Fatalf("encrypted attachment = %+v", b)
	}

	bad := parseAttachment(map[string]any{"url": "../../etc/passwd"}, "m.file")
	if bad == nil || bad.URI != "" {
		t.Errorf("unsafe URI should be dropped: %+v", bad)
	}
	if parseAttachment(map[string]any{}, "m.text") != nil {
		t.Error("text event must not produce an attachment")
	}
}

func TestEventMessageAttachmentBody(t *testing.T) {
	ev := Event{Type: "m.room.message", EventID: "$e1", Sender: "@a:example.org",
		Content: map[string]any{
			"msgtype": "m.image", "body": "pic.png", "url": "mxc://example.org/abc",
		}}
	msg, ok := eventMessage(ev, nil, "")
	if !ok || msg.Kind != "m.image" || msg.Attachment == nil || msg.Body != "[图片] pic.png" {
		t.Fatalf("eventMessage = %+v / %v", msg, ok)
	}
}

func TestSendAttachmentBuildsMediaEvent(t *testing.T) {
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/_matrix/media/v3/upload"):
			_, _ = w.Write([]byte(`{"content_uri":"mxc://example.org/media123"}`))
		case strings.Contains(r.URL.Path, "/send/m.room.message/"):
			_ = json.NewDecoder(r.Body).Decode(&sent)
			_, _ = w.Write([]byte(`{"event_id":"$sent"}`))
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, srv.Client())
	st := NewStore()
	st.SetIdentity("@me:example.org", srv.URL)
	st.EnsureRooms([]string{"!room:example.org"})
	sess := NewSession(c, st)

	dir := t.TempDir()
	path := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(path, []byte("png-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sess.SendAttachment(context.Background(), "!room:example.org", path); err != nil {
		t.Fatal(err)
	}
	if sent["msgtype"] != "m.image" || sent["url"] != "mxc://example.org/media123" ||
		sent["filename"] != "pic.png" || sent["body"] != "pic.png" {
		t.Errorf("sent content = %+v", sent)
	}
	info, _ := sent["info"].(map[string]any)
	if info == nil || info["mimetype"] != "image/png" || info["size"] != float64(9) {
		t.Errorf("sent info = %+v", info)
	}
	rows := st.Snapshot().Messages["!room:example.org"]
	if len(rows) != 1 || rows[0].ID != "$sent" || rows[0].Pending || rows[0].Attachment == nil {
		t.Fatalf("optimistic row after resolve = %+v", rows)
	}
	if rows[0].Body != "[图片] pic.png" || rows[0].Attachment.URI != "mxc://example.org/media123" {
		t.Errorf("resolved media row was not updated: %+v", rows[0])
	}
	if err := sess.SendAttachment(context.Background(), "!room:example.org", dir+"/missing.png"); err == nil {
		t.Error("missing file should fail")
	}
}

func encryptedFileObject(t *testing.T, uri string, plain []byte) (map[string]any, []byte) {
	t.Helper()
	ef := attachment.NewEncryptedFile()
	cipher := ef.Encrypt(plain)
	raw, err := json.Marshal(map[string]any{
		"url": uri, "key": ef.Key, "iv": ef.InitVector,
		"hashes": ef.Hashes, "v": ef.Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	return file, cipher
}

func TestParseAttachmentEncryptedThumbnail(t *testing.T) {
	a := parseAttachment(map[string]any{
		"msgtype": "m.image", "body": "pic.png",
		"file":           map[string]any{"url": "mxc://example.org/cipher", "iv": "file-iv"},
		"thumbnail_file": map[string]any{"url": "mxc://example.org/thumb", "iv": "thumb-iv"},
		"info":           map[string]any{"mimetype": "image/png", "size": float64(10)},
	}, "m.image")
	if a == nil || a.URI != "mxc://example.org/cipher" || a.ThumbnailURI != "mxc://example.org/thumb" ||
		a.EncryptedFile["iv"] != "file-iv" || a.ThumbnailFile["iv"] != "thumb-iv" ||
		a.MimeType != "image/png" || a.Size != 10 {
		t.Fatalf("encrypted attachment = %+v", a)
	}
	bad := parseAttachment(map[string]any{
		"msgtype": "m.image",
		"file":    map[string]any{"url": "../../etc/passwd"},
	}, "m.image")
	if bad == nil || bad.URI != "" {
		t.Errorf("unsafe encrypted URI should be dropped: %+v", bad)
	}
}

func TestFetchAttachmentUsesThumbnailKey(t *testing.T) {
	body := []byte("full-file-bytes")
	thumb := []byte("thumbnail-bytes")
	file, cipherBody := encryptedFileObject(t, "mxc://example.org/cipher", body)
	tfile, cipherThumb := encryptedFileObject(t, "mxc://example.org/thumb", thumb)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/media/download/example.org/cipher"):
			_, _ = w.Write(cipherBody)
		case strings.Contains(r.URL.Path, "/media/thumbnail/example.org/thumb"):
			_, _ = w.Write(cipherThumb)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, srv.Client())
	sess := NewSession(c, NewStore())
	sess.AttachCrypto(&Crypto{})
	msg := Message{Attachment: &Attachment{
		URI: "mxc://example.org/cipher", ThumbnailURI: "mxc://example.org/thumb",
		EncryptedFile: file, ThumbnailFile: tfile, MimeType: "image/png",
	}}
	ctx := context.Background()
	got, _, err := sess.FetchAttachment(ctx, msg, false)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("full attachment = %q / %v", got, err)
	}
	got, _, err = sess.FetchAttachment(ctx, msg, true)
	if err != nil || !bytes.Equal(got, thumb) {
		t.Fatalf("thumbnail = %q / %v", got, err)
	}
	// Without E2EE the client must refuse to hand out ciphertext.
	sess.AttachCrypto(nil)
	for _, thumbnail := range []bool{false, true} {
		if _, _, err := sess.FetchAttachment(ctx, msg, thumbnail); err == nil {
			t.Errorf("encrypted attachment (thumbnail=%v) must not return ciphertext", thumbnail)
		}
	}
}

func TestSnapshotDetachesThumbnailFile(t *testing.T) {
	st := NewStore()
	st.EnsureRooms([]string{"!room:example.org"})
	st.AddLocalAttachment("!room:example.org", &Attachment{
		Kind: "m.image", ThumbnailFile: map[string]any{"iv": "original"},
	}, "txn1")
	rows := st.Snapshot().Messages["!room:example.org"]
	if len(rows) != 1 || rows[0].Attachment == nil {
		t.Fatal("no optimistic attachment row")
	}
	rows[0].Attachment.ThumbnailFile["iv"] = "mutated"
	if got := st.Snapshot().Messages["!room:example.org"][0].Attachment.ThumbnailFile["iv"]; got != "original" {
		t.Errorf("snapshot aliased the live thumbnail key: %v", got)
	}
}

func TestAttachmentKindAndMime(t *testing.T) {
	for mime, want := range map[string]string{
		"image/png": "m.image", "video/mp4": "m.video",
		"audio/ogg": "m.audio", "application/pdf": "m.file",
	} {
		if got := AttachmentKind(mime); got != want {
			t.Errorf("AttachmentKind(%q) = %q, want %q", mime, got, want)
		}
	}
	if got := GuessMimeType("x.png", []byte("anything")); got != "image/png" {
		t.Errorf("GuessMimeType = %q", got)
	}
}
