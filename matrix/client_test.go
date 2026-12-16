package matrix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoginSyncAndSendOverHTTP(t *testing.T) {
	var mu sync.Mutex
	var synced, sent, marked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == apiPrefix+"/login":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["password"] != "secret" {
				t.Errorf("login body = %+v", body)
			}
			_, _ = w.Write([]byte(`{"user_id":"@me:example.org","access_token":"tok-1","device_id":"DEV"}`))
		case r.URL.Path == apiPrefix+"/sync":
			mu.Lock()
			synced = append(synced, r.URL.RawQuery)
			mu.Unlock()
			if got := r.Header.Get("Authorization"); got != "Bearer tok-1" {
				t.Errorf("sync auth = %q", got)
			}
			_, _ = w.Write([]byte(`{"next_batch":"s1","rooms":{"join":{"!r:example.org":{"timeline":{"events":[{"type":"m.room.message","event_id":"$e1","sender":"@a:example.org","origin_server_ts":1000,"content":{"msgtype":"m.text","body":"hi"}}]}}}}}`))
		case strings.HasPrefix(r.URL.Path, apiPrefix+"/rooms/") && strings.Contains(r.URL.Path, "/send/"):
			mu.Lock()
			sent = append(sent, r.URL.Path)
			mu.Unlock()
			if r.Method != http.MethodPut {
				t.Errorf("send method = %s", r.Method)
			}
			_, _ = w.Write([]byte(`{"event_id":"$e2"}`))
		case strings.HasSuffix(r.URL.Path, "/read_markers"):
			mu.Lock()
			marked = append(marked, r.URL.Path)
			mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errcode":"M_UNRECOGNIZED","error":"unknown path"}`))
		}
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Login(context.Background(), "@me:example.org", "secret"); err != nil {
		t.Fatal(err)
	}
	if c.Token != "tok-1" || c.UserID != "@me:example.org" {
		t.Fatalf("identity = %s / %s", c.UserID, c.Token)
	}
	resp, err := c.Sync(context.Background(), "")
	if err != nil || resp.NextBatch != "s1" {
		t.Fatalf("sync = %+v / %v", resp, err)
	}
	// A since-less long poll can return only recently changed rooms on a
	// real homeserver, so the initial poll must be immediate.
	if !strings.Contains(synced[0], "timeout=0") || !strings.Contains(synced[0], "filter=") {
		t.Errorf("initial sync query = %q", synced[0])
	}
	if _, err := c.Sync(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(synced[1], "since=s1") || !strings.Contains(synced[1], "timeout=30000") {
		t.Errorf("incremental sync query = %q", synced[1])
	}
	eventID, err := c.Send(context.Background(), "!r:example.org", "hello", "txn-9")
	if err != nil || eventID != "$e2" {
		t.Fatalf("send = %s / %v", eventID, err)
	}
	if !strings.Contains(sent[0], "/rooms/!r:example.org/send/m.room.message/txn-9") {
		t.Errorf("escaped send path = %q", sent[0])
	}
	if err := c.MarkRead(context.Background(), "!r:example.org", "$e2"); err != nil {
		t.Fatal(err)
	}
	if len(marked) != 1 {
		t.Errorf("read markers = %v", marked)
	}
}

func TestClientErrorsAndURLNormalisation(t *testing.T) {
	if _, err := NewClient("example.org", nil); err != nil {
		t.Fatal(err)
	}
	c, _ := NewClient("example.org", nil)
	if c.Server != "https://example.org" {
		t.Errorf("server = %q", c.Server)
	}
	if _, err := NewClient("ftp://example.org", nil); err == nil {
		t.Error("non-http scheme accepted")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(403)
		_, _ = w.Write([]byte(`{"errcode":"M_FORBIDDEN","error":"bad token"}`))
	}))
	defer srv.Close()
	c, _ = NewClient(srv.URL, nil)
	_, err := c.Whoami(context.Background())
	var me *MatrixError
	if !errorsAs(err, &me) || me.Code != "M_FORBIDDEN" || me.Status != 403 {
		t.Errorf("error = %v (%T)", err, err)
	}
}

func errorsAs(err error, target **MatrixError) bool {
	if e, ok := err.(*MatrixError); ok {
		*target = e
		return true
	}
	return false
}

func TestApplySyncBuildsRoomsMessagesAndUnread(t *testing.T) {
	s := NewStore()
	s.SetIdentity("@me:example.org", "https://example.org")
	sk, member := "", "@a:example.org"
	var j JoinedRoom
	j.State.Events = []Event{
		{Type: "m.room.name", StateKey: &sk, Content: map[string]any{"name": "设计组"}},
		{Type: "m.room.topic", StateKey: &sk, Content: map[string]any{"topic": "界面评审"}},
		{Type: "m.room.avatar", StateKey: &sk, Content: map[string]any{"url": "mxc://example.org/abc"}},
		{Type: "m.room.member", StateKey: &member, Content: map[string]any{"membership": "join", "displayname": "阿林"}},
	}
	j.Timeline.Events = []Event{
		{Type: "m.room.message", EventID: "$1", Sender: member, OriginServerTS: 1000,
			Content: map[string]any{"msgtype": "m.text", "body": "第一版"}},
		{Type: "m.room.message", EventID: "$2", Sender: "@me:example.org", OriginServerTS: 2000,
			Content: map[string]any{"msgtype": "m.text", "body": "收到"}},
		{Type: "m.room.message", EventID: "$1", Sender: member, OriginServerTS: 1000,
			Content: map[string]any{"msgtype": "m.text", "body": "重复事件"}},
		{Type: "m.reaction", EventID: "$3", Sender: member, OriginServerTS: 3000,
			Content: map[string]any{}},
	}
	j.Unread.NotificationCount = 4
	j.Unread.HighlightCount = 1
	j.Ephemeral.Events = []json.RawMessage{[]byte(`{"type":"m.typing","content":{"user_ids":["@a:example.org"]}}`)}
	resp := &SyncResponse{NextBatch: "s1"}
	resp.Rooms.Join = map[string]JoinedRoom{"!r:example.org": j}
	s.ApplySync(resp)

	st := s.Snapshot()
	if st.Since != "s1" || len(st.Rooms) != 1 {
		t.Fatalf("state = %+v", st)
	}
	r := st.Rooms[0]
	if r.Name != "设计组" || r.Topic != "界面评审" || r.Avatar != "mxc://example.org/abc" ||
		r.Unread != 4 || r.Highlight != 1 || len(r.Typing) != 1 || r.Typing[0] != "阿林" {
		t.Errorf("room = %+v", r)
	}
	msgs := st.Messages["!r:example.org"]
	if len(msgs) != 2 || msgs[0].Body != "第一版" || msgs[0].SenderName != "阿林" ||
		!msgs[1].Mine || r.LastBody != "收到" {
		t.Errorf("messages = %+v / last=%q", msgs, r.LastBody)
	}
	if st.Rooms[0].DisplayName["@a:example.org"] != "阿林" {
		t.Errorf("display names = %+v", st.Rooms[0].DisplayName)
	}
}

func TestSyncEchoResolvesOptimisticRow(t *testing.T) {
	s := NewStore()
	s.SetIdentity("@me:example.org", "https://example.org")
	s.AddLocalFormatted("!r:example.org", "hello", "<strong>hello</strong>", "txn-1")
	if got := len(s.Snapshot().Messages["!r:example.org"]); got != 1 {
		t.Fatalf("local echo missing: %d", got)
	}
	var j JoinedRoom
	j.Timeline.Events = []Event{{
		Type: "m.room.message", EventID: "$server", Sender: "@me:example.org",
		OriginServerTS: time.Now().UnixMilli(),
		Content: map[string]any{"msgtype": "m.text", "body": "hello",
			"format": FormatHTML, "formatted_body": "<strong>hello</strong>"},
	}}
	j.Timeline.Events[0].Unsigned.TransactionID = "txn-1"
	resp := &SyncResponse{NextBatch: "s2"}
	resp.Rooms.Join = map[string]JoinedRoom{"!r:example.org": j}
	s.ApplySync(resp)
	msgs := s.Snapshot().Messages["!r:example.org"]
	if len(msgs) != 1 || msgs[0].ID != "$server" || msgs[0].Pending || msgs[0].Formatted != "<strong>hello</strong>" {
		t.Fatalf("echo did not resolve the optimistic row: %+v", msgs)
	}
	// The /send response resolving the same txn must not duplicate the row.
	s.ResolveLocal("!r:example.org", "txn-1", "$server")
	if got := len(s.Snapshot().Messages["!r:example.org"]); got != 1 {
		t.Errorf("late resolve duplicated the row: %d", got)
	}
	// A second echo of the same event ID is still deduplicated.
	s.ApplySync(resp)
	if got := len(s.Snapshot().Messages["!r:example.org"]); got != 1 {
		t.Errorf("replayed echo duplicated the row: %d", got)
	}
}

func TestOptimisticSendStateAndSearch(t *testing.T) {
	s := NewStore()
	s.AddLocal("!a:example.org", "hi", "t1")
	ms := s.Snapshot().Messages["!a:example.org"]
	if len(ms) != 1 || !ms[0].Pending || !ms[0].Mine {
		t.Fatalf("local = %+v", ms)
	}
	s.ResolveLocal("!a:example.org", "t1", "$e")
	ms = s.Snapshot().Messages["!a:example.org"]
	if ms[0].Pending || ms[0].ID != "$e" {
		t.Errorf("resolved = %+v", ms[0])
	}
	s.AddLocal("!a:example.org", "fail me", "t2")
	s.FailLocal("!a:example.org", "t2")
	ms = s.Snapshot().Messages["!a:example.org"]
	if !ms[1].Failed || ms[1].Pending {
		t.Errorf("failed = %+v", ms[1])
	}
	s.MarkRead("!a:example.org")
	if s.Snapshot().Rooms[0].Unread != 0 {
		t.Error("unread not cleared")
	}
}

func TestDemoDataAndFilter(t *testing.T) {
	s := NewStore()
	LoadDemo(s, "@me:example.org")
	st := s.Snapshot()
	if len(st.Rooms) != 6 || !st.Rooms[0].Pinned || !st.Rooms[1].Pinned {
		t.Fatalf("demo rooms = %+v", st.Rooms)
	}
	names := make(map[string]bool, len(st.Rooms))
	for _, r := range st.Rooms {
		names[r.Name] = true
	}
	if !names["设计组"] || !names["栞娜"] || !names["Matrix HQ"] {
		t.Errorf("demo room names = %+v", names)
	}
	if got := len(st.Messages["!design:example.org"]); got != 7 {
		t.Errorf("demo messages = %d", got)
	}
	if got := s.FilterRooms("GO"); len(got) != 1 || got[0].Name != "Go 语言中文网" {
		t.Errorf("filter = %+v", got)
	}
	if got := s.FilterRooms("  "); len(got) != len(st.Rooms) {
		t.Errorf("empty filter = %d", len(got))
	}
	if DemoReply("在吗？") != "这个我确认一下再回你" || DemoReply("好的") != "收到～" {
		t.Error("demo reply is not deterministic")
	}
}
