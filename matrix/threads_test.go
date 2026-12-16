package matrix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Thread protocol shape: MSC3440 root relation + inner m.in_reply_to, a
// legacy fallback quote, and the is_falling_back marker that tells modern
// clients not to render the quote twice.
func TestThreadContentShape(t *testing.T) {
	content := ThreadContent("answer", "$root", "$prev", "quoted\nbody")
	rel, ok := content["m.relates_to"].(map[string]any)
	if !ok {
		t.Fatalf("missing relation: %+v", content)
	}
	if rel["rel_type"] != relThread || rel["event_id"] != "$root" {
		t.Fatalf("root relation wrong: %+v", rel)
	}
	if rel["is_falling_back"] != true {
		t.Fatalf("fallback marker missing: %+v", rel)
	}
	in, ok := rel["m.in_reply_to"].(map[string]any)
	if !ok || in["event_id"] != "$prev" {
		t.Fatalf("inner reply wrong: %+v", rel)
	}
	want := "> quoted\n> body\n\nanswer"
	if content["body"] != want {
		t.Fatalf("fallback body = %q, want %q", content["body"], want)
	}
	parsed := ParseRelation(content)
	if parsed.Type != relThread || parsed.EventID != "$root" || parsed.InReplyTo != "$prev" {
		t.Fatalf("ParseRelation = %+v", parsed)
	}
	if got := stripReplyFallback(content["body"].(string)); got != "answer" {
		t.Fatalf("fallback stripping = %q", got)
	}
}

func TestParseRelationKeepsThreadRoot(t *testing.T) {
	content := map[string]any{"m.relates_to": map[string]any{
		"rel_type": "m.thread", "event_id": "$root",
		"m.in_reply_to": map[string]any{"event_id": "$latest"},
	}}
	r := ParseRelation(content)
	if r.Type != "m.thread" || r.EventID != "$root" || r.InReplyTo != "$latest" {
		t.Fatalf("thread relation = %+v", r)
	}
	plain := ParseRelation(map[string]any{"m.relates_to": map[string]any{
		"m.in_reply_to": map[string]any{"event_id": "$quoted"},
	}})
	if plain.Type != relInReplyTo || plain.EventID != "$quoted" {
		t.Fatalf("plain reply = %+v", plain)
	}
}

const threadSyncFixture = `{
  "next_batch": "s1",
  "rooms": {"join": {"!r:example.org": {
    "timeline": {"events": [
      {"type":"m.room.message","event_id":"$root","sender":"@a:example.org","origin_server_ts":100,
       "content":{"msgtype":"m.text","body":"root body"}},
      {"type":"m.room.message","event_id":"$r1","sender":"@b:example.org","origin_server_ts":200,
       "content":{"msgtype":"m.text","body":"> <@a:example.org> root body\n\nreply one",
         "m.relates_to":{"rel_type":"m.thread","event_id":"$root","m.in_reply_to":{"event_id":"$root"}}}},
      {"type":"m.room.message","event_id":"$r2","sender":"@a:example.org","origin_server_ts":300,
       "content":{"msgtype":"m.text","body":"> quote\n\nreply two",
         "m.relates_to":{"rel_type":"m.thread","event_id":"$root","m.in_reply_to":{"event_id":"$r1"}}}}
    ]}
  }}}
}`

func TestStoreThreadFolding(t *testing.T) {
	st := NewStore()
	st.SetIdentity("@me:example.org", "https://example.org")
	st.ApplySync(syncFromExtraJSON(t, threadSyncFixture))
	rows := st.Snapshot().Messages["!r:example.org"]
	if len(rows) != 3 {
		t.Fatalf("rows = %d: %+v", len(rows), rows)
	}
	if rows[0].ThreadCount != 2 || rows[0].ThreadRoot != "" {
		t.Fatalf("root row = %+v", rows[0])
	}
	if rows[1].ThreadRoot != "$root" || rows[1].ReplyTo != "$root" || rows[1].Body != "reply one" {
		t.Fatalf("first reply = %+v", rows[1])
	}
	if rows[2].ReplyTo != "$r1" || rows[2].Body != "reply two" {
		t.Fatalf("second reply = %+v", rows[2])
	}
	thread := st.ThreadMessages("!r:example.org", "$root")
	if len(thread) != 3 || thread[0].ID != "$root" || thread[2].ID != "$r2" {
		t.Fatalf("thread rows = %+v", thread)
	}
	if id, body := st.LastThreadEvent("!r:example.org", "$root"); id != "$r2" || body != "reply two" {
		t.Fatalf("last thread event = %q %q", id, body)
	}
	if id, _ := st.LastThreadEvent("!r:example.org", "$missing"); id != "$missing" {
		t.Fatalf("empty thread should fall back to root, got %q", id)
	}
}

func TestStoreThreadCountSurvivesHistoryMerge(t *testing.T) {
	st := NewStore()
	st.ApplySync(syncFromExtraJSON(t, threadSyncFixture))
	// A /messages page that only carries the root must not wipe the count
	// derived from the replies already in the store.
	st.PrependHistory("!r:example.org", []Event{{
		Type: "m.room.message", EventID: "$older", Sender: "@a:example.org",
		OriginServerTS: 50, Content: map[string]any{"msgtype": "m.text", "body": "older"},
	}}, "t0")
	for _, m := range st.Snapshot().Messages["!r:example.org"] {
		if m.ID == "$root" && m.ThreadCount != 2 {
			t.Fatalf("thread count after merge = %d", m.ThreadCount)
		}
	}
}

func TestMergeThreadMessages(t *testing.T) {
	local := []Message{{ID: "$root", TS: 100}, {ID: "$r2", TS: 300, Body: "local"}}
	remote := []Message{{ID: "$r1", TS: 200}, {ID: "$r2", TS: 300, Body: "remote"}}
	out := MergeThreadMessages(local, remote)
	if len(out) != 3 {
		t.Fatalf("merged = %+v", out)
	}
	if out[0].ID != "$root" || out[1].ID != "$r1" || out[2].ID != "$r2" || out[2].Body != "local" {
		t.Fatalf("merge order/dedup wrong: %+v", out)
	}
}

func TestMessageFromEventDoesNotMutateStore(t *testing.T) {
	st := NewStore()
	st.ApplySync(syncFromExtraJSON(t, threadSyncFixture))
	before := len(st.Snapshot().Messages["!r:example.org"])
	m, ok := st.MessageFromEvent("!r:example.org", Event{
		Type: "m.room.message", EventID: "$remote", Sender: "@c:example.org",
		OriginServerTS: 400,
		Content: map[string]any{"msgtype": "m.text", "body": "> quote\n\nremote reply",
			"m.relates_to": map[string]any{
				"rel_type": "m.thread", "event_id": "$root",
				"m.in_reply_to": map[string]any{"event_id": "$r2"},
			}},
	})
	if !ok || m.ThreadRoot != "$root" || m.ReplyTo != "$r2" || m.Body != "remote reply" {
		t.Fatalf("converted = %+v / %v", m, ok)
	}
	if after := len(st.Snapshot().Messages["!r:example.org"]); after != before {
		t.Fatalf("store mutated: %d -> %d", before, after)
	}
}

// Synapse 1.167 rejects the v3 unstable /relations path but serves the
// stable v1 path. Older servers do the opposite; Relations must handle both.
func TestRelationsPrefixFallback(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		paths = append(paths, req.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(req.URL.Path, "/_matrix/client/v1/") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errcode":"M_UNRECOGNIZED","error":"Unrecognized request"}`))
			return
		}
		_, _ = w.Write([]byte(`{"chunk":[],"next_batch":"nb"}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	page, err := c.Relations(context.Background(), "!r:example.org", "$root", "m.thread", "", "", "f", 10)
	if err != nil || page.NextBatch != "nb" {
		t.Fatalf("fallback failed: %v %+v", err, page)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 2 || !strings.HasPrefix(paths[0], "/_matrix/client/v1/") ||
		!strings.HasPrefix(paths[1], "/_matrix/client/v3/") {
		t.Fatalf("paths = %v", paths)
	}
}

func TestSessionThreadReplyWireShape(t *testing.T) {
	var mu sync.Mutex
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.Method == http.MethodPut && strings.Contains(req.URL.Path, "/send/") {
			var content map[string]any
			_ = json.NewDecoder(req.Body).Decode(&content)
			mu.Lock()
			sent = content
			mu.Unlock()
			_, _ = w.Write([]byte(`{"event_id":"$reply"}`))
			return
		}
		if strings.Contains(req.URL.Path, "/relations/") {
			_, _ = w.Write([]byte(`{"chunk":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := NewStore()
	st.ApplySync(syncFromExtraJSON(t, threadSyncFixture))
	s := NewSession(c, st)
	if _, err := s.SendThreadReply(context.Background(), "!r:example.org", "$root", "  third  "); err != nil {
		t.Fatalf("SendThreadReply: %v", err)
	}
	mu.Lock()
	content := sent
	mu.Unlock()
	rel, _ := content["m.relates_to"].(map[string]any)
	if rel == nil || rel["rel_type"] != "m.thread" || rel["event_id"] != "$root" {
		t.Fatalf("sent content = %+v", content)
	}
	in, _ := rel["m.in_reply_to"].(map[string]any)
	if in == nil || in["event_id"] != "$r2" {
		t.Fatalf("inner reply = %+v", rel)
	}
	body, _ := content["body"].(string)
	if !strings.HasSuffix(body, "third") || !strings.Contains(body, "reply two") {
		t.Fatalf("fallback body = %q", body)
	}
	if _, err := s.SendThreadReply(context.Background(), "!r:example.org", "local:1", "x"); err == nil {
		t.Fatal("local echo must not be usable as a thread root")
	}
	// /relations now returns real rows for ThreadReplies.
	srv.Close()
}

func TestThreadRelationTypeConstant(t *testing.T) {
	if ThreadRelationType != relThread {
		t.Fatalf("constant mismatch: %q vs %q", ThreadRelationType, relThread)
	}
}
