package matrix

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// syncFixture is a homeserver stub that records /sync queries and returns a
// minimal but valid response for every poll.
func syncFixture(t *testing.T, record func(url.Values)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if record != nil {
			record(r.URL.Query())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"next_batch":"s1"}`))
	}))
}

func TestSyncUsesOneFilterForEveryPoll(t *testing.T) {
	var filters []string
	sync := syncFixture(t, func(q url.Values) { filters = append(filters, q.Get("filter")) })
	defer sync.Close()
	c, err := NewClient(sync.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Sync(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Sync(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}
	if len(filters) != 2 || filters[0] != syncFilter || filters[1] != syncFilter {
		t.Errorf("filter changed between polls: %q", filters)
	}
	if !strings.Contains(syncFilter, `"lazy_load_members":true`) ||
		!strings.Contains(syncFilter, `"not_types":["m.push_rules"]`) {
		t.Errorf("filter does not bound the payload: %s", syncFilter)
	}
}

func TestSendRetriesRateLimitWithStableTxn(t *testing.T) {
	var calls atomic.Int32
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"errcode":"M_LIMIT_EXCEEDED","error":"Too Many Requests","retry_after_ms":1}`))
			return
		}
		_, _ = w.Write([]byte(`{"event_id":"$sent"}`))
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, nil)
	eventID, err := c.Send(context.Background(), "!r:example.org", "hello", "txn-stable")
	if err != nil || eventID != "$sent" {
		t.Fatalf("send = %q / %v", eventID, err)
	}
	if calls.Load() != 3 {
		t.Errorf("retry attempts = %d, want 3", calls.Load())
	}
	for _, p := range paths {
		if !strings.HasSuffix(p, "/send/m.room.message/txn-stable") {
			t.Errorf("txn id not stable across retries: %q", p)
		}
	}
}

func TestSendGivesUpOnNonRateLimitError(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errcode":"M_FORBIDDEN","error":"no"}`))
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, nil)
	if _, err := c.Send(context.Background(), "!r:example.org", "hi", "txn-1"); err == nil {
		t.Fatal("expected an error")
	}
	if calls.Load() != 1 {
		t.Errorf("non-retryable error was retried %d times", calls.Load())
	}
}

func TestMarkReadSkipsSyntheticEventIDs(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, nil)
	for _, id := range []string{"", "local:txn-1"} {
		if err := c.MarkRead(context.Background(), "!r:example.org", id); err != nil {
			t.Errorf("MarkRead(%q) = %v", id, err)
		}
	}
	if calls.Load() != 0 {
		t.Errorf("sent %d read marker requests for synthetic IDs", calls.Load())
	}
	if err := c.MarkRead(context.Background(), "!r:example.org", "$real"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Errorf("real event ID produced %d requests", calls.Load())
	}
}

func directEvent(roomID string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(
		`{"type":"m.direct","content":{"@a:example.org":[%q]}}`, roomID))
}

func roomSync(batch, roomID string) *SyncResponse {
	resp := &SyncResponse{NextBatch: batch}
	resp.Rooms.Join = map[string]JoinedRoom{roomID: {}}
	return resp
}

func TestAccountDataDirectFlagBeforeAndAfterJoin(t *testing.T) {
	const roomID = "!dm:example.org"
	// account_data can arrive before the room appears in rooms.join.
	early := NewStore()
	earlyResp := &SyncResponse{NextBatch: "s1"}
	earlyResp.AccountData.Events = []json.RawMessage{directEvent(roomID)}
	early.ApplySync(earlyResp)
	early.ApplySync(roomSync("s2", roomID))
	if r := early.Snapshot().Rooms[0]; !r.Direct {
		t.Error("m.direct stored before /sync rooms.join was not applied")
	}

	// ...or after the room is already known.
	late := NewStore()
	late.ApplySync(roomSync("s1", roomID))
	if late.Snapshot().Rooms[0].Direct {
		t.Error("room unexpectedly marked direct")
	}
	lateResp := &SyncResponse{NextBatch: "s2"}
	lateResp.AccountData.Events = []json.RawMessage{directEvent(roomID)}
	late.ApplySync(lateResp)
	if r := late.Snapshot().Rooms[0]; !r.Direct {
		t.Error("late m.direct account_data was ignored")
	}
}

func TestTypingSurvivesSyncWithoutTypingEDU(t *testing.T) {
	s := NewStore()
	s.SetIdentity("@me:example.org", "")
	resp := roomSync("s1", "!r:example.org")
	j := resp.Rooms.Join["!r:example.org"]
	j.Ephemeral.Events = []json.RawMessage{
		[]byte(`{"type":"m.typing","content":{"user_ids":["@a:example.org"]}}`),
	}
	resp.Rooms.Join["!r:example.org"] = j
	s.ApplySync(resp)
	if got := s.Snapshot().Rooms[0].Typing; len(got) != 1 {
		t.Fatalf("typing after EDU = %v", got)
	}
	// Same room appears in join for an unrelated event, with no m.typing EDU.
	next := roomSync("s2", "!r:example.org")
	s.ApplySync(next)
	if got := s.Snapshot().Rooms[0].Typing; len(got) != 1 {
		t.Errorf("typing was wiped by a sync without an EDU: %v", got)
	}
	// An explicit empty typing list does clear it.
	j = next.Rooms.Join["!r:example.org"]
	j.Ephemeral.Events = []json.RawMessage{
		[]byte(`{"type":"m.typing","content":{"user_ids":[]}}`),
	}
	next.Rooms.Join["!r:example.org"] = j
	s.ApplySync(next)
	if got := s.Snapshot().Rooms[0].Typing; len(got) != 0 {
		t.Errorf("empty typing EDU did not clear the list: %v", got)
	}
}

func TestMemberCountFollowsMembershipEvents(t *testing.T) {
	s := NewStore()
	resp := roomSync("s1", "!r:example.org")
	j := resp.Rooms.Join["!r:example.org"]
	for i, user := range []string{"@a:example.org", "@b:example.org", "@me:example.org"} {
		u := user
		j.State.Events = append(j.State.Events, Event{
			Type: "m.room.member", StateKey: &u,
			Content: map[string]any{"membership": "join", "displayname": fmt.Sprintf("user-%d", i)},
		})
	}
	resp.Rooms.Join["!r:example.org"] = j
	s.ApplySync(resp)
	if got := s.Snapshot().Rooms[0].Members; got != 3 {
		t.Fatalf("members = %d, want 3", got)
	}
	u := "@b:example.org"
	leave := roomSync("s2", "!r:example.org")
	j = leave.Rooms.Join["!r:example.org"]
	j.Timeline.Events = []Event{{
		Type: "m.room.member", StateKey: &u, Sender: u,
		Content: map[string]any{"membership": "leave"},
	}}
	leave.Rooms.Join["!r:example.org"] = j
	s.ApplySync(leave)
	if got := s.Snapshot().Rooms[0].Members; got != 2 {
		t.Errorf("members after leave = %d, want 2", got)
	}
}

// A /sync echo can be delivered by an outstanding long poll before the
// /send HTTP response resolves the optimistic row. It must still be rendered.
func TestSyncEchoWithoutPendingRowIsRendered(t *testing.T) {
	s := NewStore()
	s.SetIdentity("@me:example.org", "")
	resp := roomSync("s1", "!r:example.org")
	j := resp.Rooms.Join["!r:example.org"]
	j.Timeline.Events = []Event{{
		Type: "m.room.message", EventID: "$echo", Sender: "@me:example.org",
		OriginServerTS: 1000,
		Content:        map[string]any{"msgtype": "m.text", "body": "hello"},
	}}
	j.Timeline.Events[0].Unsigned.TransactionID = "txn-race"
	resp.Rooms.Join["!r:example.org"] = j
	s.ApplySync(resp)
	s.ResolveLocal("!r:example.org", "txn-race", "$echo")
	msgs := s.Snapshot().Messages["!r:example.org"]
	if len(msgs) != 1 || msgs[0].Body != "hello" || msgs[0].ID != "$echo" {
		t.Errorf("echo was swallowed by the race: %+v", msgs)
	}
}

func TestDerivedRoomNameIsDeterministic(t *testing.T) {
	names := map[string]string{
		"@a:example.org": "阿林", "@b:example.org": "小梅", "@c:example.org": "小伊",
	}
	want := derivedRoomName("!r:example.org", names, "@me:example.org")
	for i := 0; i < 100; i++ {
		if got := derivedRoomName("!r:example.org", names, "@me:example.org"); got != want {
			t.Fatalf("room name changed between calls: %q vs %q", got, want)
		}
	}
}

func TestSeenSetIsBounded(t *testing.T) {
	s := NewStore()
	resp := roomSync("s1", "!r:example.org")
	j := resp.Rooms.Join["!r:example.org"]
	for i := 0; i < maxSeenEvents+50; i++ {
		j.Timeline.Events = append(j.Timeline.Events, Event{
			Type: "m.room.message", EventID: fmt.Sprintf("$e%d", i),
			Sender: "@a:example.org", OriginServerTS: int64(i),
			Content: map[string]any{"msgtype": "m.text", "body": fmt.Sprintf("m%d", i)},
		})
	}
	resp.Rooms.Join["!r:example.org"] = j
	s.ApplySync(resp)
	if len(s.seen) > maxSeenEvents {
		t.Errorf("seen set grew to %d entries", len(s.seen))
	}
	msgs := s.Snapshot().Messages["!r:example.org"]
	if len(msgs) != maxMessagesPerRoom {
		t.Errorf("retained messages = %d, want %d", len(msgs), maxMessagesPerRoom)
	}
}

func TestSessionStopsOnInvalidToken(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errcode":"M_UNKNOWN_TOKEN","error":"Unrecognised access token"}`))
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, nil)
	s := NewSession(c, NewStore())
	done := make(chan struct{})
	go func() {
		s.Run(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("sync loop kept retrying an invalid token")
	}
	if calls.Load() != 1 {
		t.Errorf("invalid token was retried %d times", calls.Load())
	}
	if got := s.Store.Snapshot().LastError; got != "令牌已失效，请重新登录" {
		t.Errorf("status = %q", got)
	}
}

func TestSessionHonoursRetryAfterOnSyncRateLimit(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"errcode":"M_LIMIT_EXCEEDED","retry_after_ms":60}`))
			return
		}
		_, _ = w.Write([]byte(`{"next_batch":"s1"}`))
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, nil)
	s := NewSession(c, NewStore())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()
	deadline := time.After(3 * time.Second)
	for calls.Load() < 2 {
		select {
		case <-deadline:
			cancel()
			<-done
			t.Fatalf("only %d sync calls, retry_after_ms was not honoured", calls.Load())
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	<-done
}
