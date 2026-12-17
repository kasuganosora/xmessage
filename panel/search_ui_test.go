package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kasuganosora/ui/widget"

	"matrix-client/matrix"
)

type searchServer struct {
	mu    sync.Mutex
	paths []string
	body  []map[string]any
}

func (s *searchServer) add(path string, body map[string]any) {
	s.mu.Lock()
	s.paths = append(s.paths, path)
	s.body = append(s.body, body)
	s.mu.Unlock()
}

func (s *searchServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.body)
}

func (s *searchServer) lastBody() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.body) == 0 {
		return nil
	}
	return s.body[len(s.body)-1]
}

func serverSearchFixture(t *testing.T) (*headlessEnv, widget.Widget, *Controller, *searchServer) {
	t.Helper()
	cap := &searchServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(req.Body).Decode(&b)
		cap.add(req.URL.Path, b)
		next := "s2"
		events := map[string]any{}
		cats, _ := b["search_categories"].(map[string]any)
		events, _ = cats["room_events"].(map[string]any)
		if _, ok := events["next_batch"]; ok {
			next = ""
		}
		out := map[string]any{"search_categories": map[string]any{"room_events": map[string]any{
			"count": 2, "next_batch": next, "highlights": []string{"<em>needle</em>"},
			"results": []any{map[string]any{"rank": 1.0, "result": map[string]any{
				"event_id": "$hit", "room_id": "!r:example.org", "sender": "@b:example.org",
				"origin_server_ts": 1700000000000,
				"content":          map[string]any{"msgtype": "m.text", "body": "a needle here"},
			}}},
		}}}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	client, err := matrix.NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	e := newHeadlessEnv(1280, 800)
	root, c, store := e.build(t)
	c.session = matrix.NewSession(client, store)
	c.selected = "!r:example.org"
	c.ovKind = ovSearch
	c.srvSearch.enabled = true
	return e, root, c, cap
}

func drainSearchFrames(e *headlessEnv, root widget.Widget, c *Controller, done func() bool) {
	deadline := time.Now().Add(2 * time.Second)
	for !done() && time.Now().Before(deadline) {
		e.frame(root, c)
		time.Sleep(5 * time.Millisecond)
	}
}

func TestServerSearchModeAndResults(t *testing.T) {
	e, root, c, cap := serverSearchFixture(t)
	c.ovInput = "needle"
	rows := c.searchRows(c.ovInput)
	if len(rows) != 3 || rows[0].Key != "search:mode" ||
		rows[1].Key != "search:scope" || rows[2].Key != "search:run" {
		t.Fatalf("control rows = %+v", rows)
	}
	c.searchAction("run")
	if !c.srvSearch.busy || cap.count() != 0 {
		t.Fatal("search must be queued, not run synchronously off the UI thread")
	}
	drainSearchFrames(e, root, c, func() bool { return !c.srvSearch.busy })
	if c.srvSearch.busy || c.srvSearch.term != "needle" || len(c.srvSearch.hits) != 1 {
		t.Fatalf("state = %+v", c.srvSearch)
	}
	body := cap.lastBody()
	events, _ := body["search_categories"].(map[string]any)["room_events"].(map[string]any)
	if events["search_term"] != "needle" || events["order_by"] != "recent" {
		t.Fatalf("events = %+v", events)
	}
	filter, _ := events["filter"].(map[string]any)
	rooms, _ := filter["rooms"].([]any)
	if len(rooms) != 1 || rooms[0] != "!r:example.org" {
		t.Fatalf("room scope = %+v", filter)
	}
	found := false
	for _, row := range c.ovRows {
		if row.Key == "goto:!r:example.org|$hit" {
			found = true
			if !strings.Contains(row.Sub, "命中 needle") {
				t.Fatalf("hit sub = %q", row.Sub)
			}
		}
	}
	if !found || c.ovRows[len(c.ovRows)-1].Key != "search:page" {
		t.Fatalf("rows = %+v", c.ovRows)
	}
	c.searchAction("page")
	drainSearchFrames(e, root, c, func() bool { return !c.srvSearch.busy })
	if len(c.srvSearch.hits) != 2 || cap.count() != 2 {
		t.Fatalf("paging hits = %d, requests = %d", len(c.srvSearch.hits), cap.count())
	}
	if cap.lastBody()["search_categories"].(map[string]any)["room_events"].(map[string]any)["next_batch"] != "s2" {
		t.Fatal("paging request did not carry next_batch")
	}
}

func TestServerSearchScopeModeAndReset(t *testing.T) {
	e, root, c, cap := serverSearchFixture(t)
	c.ovInput = "needle"
	c.searchAction("scope")
	if !c.srvSearch.allRooms {
		t.Fatal("scope did not switch")
	}
	c.searchAction("run")
	drainSearchFrames(e, root, c, func() bool { return !c.srvSearch.busy })
	events := cap.lastBody()["search_categories"].(map[string]any)["room_events"].(map[string]any)
	filter, _ := events["filter"].(map[string]any)
	if _, ok := filter["rooms"]; ok {
		t.Fatalf("all-rooms scope must not send rooms: %+v", filter)
	}
	c.ovInput = "changed"
	c.onModalChange("changed")
	if !strings.Contains(c.ovRows[len(c.ovRows)-1].Label, "关键词已改变") {
		t.Fatalf("stale results not marked: %+v", c.ovRows)
	}
	c.searchAction("mode")
	if c.srvSearch.enabled || c.srvSearch.term != "" || len(c.srvSearch.hits) != 0 {
		t.Fatalf("mode switch did not reset server state: %+v", c.srvSearch)
	}
}

// A malformed server hit must not become a clickable row with an empty anchor.
func TestServerSearchRowsNeverEmitDeadJumpRows(t *testing.T) {
	_, _, c, _ := serverSearchFixture(t)
	c.srvSearch.term = "needle"
	c.srvSearch.hits = []matrix.SearchHit{
		{RoomID: "!r:example.org", EventID: "", Sender: "@a:example.org", Body: "orphan"},
		{RoomID: "", EventID: "$noroom", Sender: "@a:example.org", Body: "orphan"},
		{RoomID: "!r:example.org", EventID: "$ok", Sender: "@b:example.org", Body: "needle"},
	}
	rows := c.serverSearchRows("needle")
	jumps := []string{}
	for _, r := range rows {
		if strings.HasPrefix(r.Key, "goto:") {
			jumps = append(jumps, r.Key)
		}
	}
	if len(jumps) != 1 || jumps[0] != "goto:!r:example.org|$ok" {
		t.Fatalf("jump rows = %+v, want only the usable hit", jumps)
	}
}
