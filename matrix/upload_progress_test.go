package matrix

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProgressReaderReportsBytes(t *testing.T) {
	var calls []int64
	r := &progressReader{r: strings.NewReader("abcdefghij"), cap: 10,
		fn: func(sent, total int64) { calls = append(calls, sent) }}
	buf := make([]byte, 3)
	for {
		_, err := r.Read(buf)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(calls) != 4 || calls[len(calls)-1] != 10 {
		t.Fatalf("progress calls = %v", calls)
	}
}

func TestUploadWithProgressAndCancellation(t *testing.T) {
	var seen []int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !strings.HasSuffix(req.URL.Path, "/upload") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		// A real homeserver rejects chunked uploads; the progress reader must
		// still produce an explicit Content-Length.
		if req.ContentLength != 4096 {
			t.Errorf("Content-Length = %d, want 4096", req.ContentLength)
		}
		for _, enc := range req.TransferEncoding {
			if enc == "chunked" {
				t.Error("upload used chunked transfer encoding")
			}
		}
		body, _ := io.ReadAll(req.Body)
		if len(body) != 4096 {
			t.Errorf("uploaded body = %d bytes", len(body))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"content_uri": "mxc://example.org/abc"})
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	uri, err := c.UploadWithProgress(context.Background(), "a.txt", "text/plain",
		[]byte(strings.Repeat("x", 4096)), func(sent, total int64) {
			seen = append(seen, sent)
			if total != 4096 {
				t.Errorf("total = %d", total)
			}
		})
	if err != nil || uri != "mxc://example.org/abc" {
		t.Fatalf("upload = %q / %v", uri, err)
	}
	if len(seen) == 0 || seen[len(seen)-1] != 4096 {
		t.Fatalf("progress = %v", seen)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.UploadWithProgress(ctx, "a.txt", "text/plain", []byte("x"), nil); err == nil {
		t.Fatal("cancelled upload must fail")
	}
}
