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

func spaceGraphFixture(t *testing.T) (*headlessEnv, widget.Widget, *Controller, *matrix.Store) {
	t.Helper()
	e := newHeadlessEnv(1280, 800)
	root, c, store := e.build(t)
	c.demo = false
	c.selected = "!r:example.org"
	rooms := []matrix.Room{
		{ID: "!r:example.org", Name: "当前空间", IsSpace: true,
			SpaceChildren: []string{"!c:example.org"}, SpaceParents: []string{"!p:example.org"}},
		{ID: "!c:example.org", Name: "已有子房间"},
		{ID: "!p:example.org", Name: "上级空间", IsSpace: true},
		{ID: "!a:example.org", Name: "可拖拽房间"},
	}
	for i := 0; i < 8; i++ {
		rooms = append(rooms, matrix.Room{ID: "!x" + itoa(i) + ":example.org", Name: "X" + itoa(i)})
	}
	join := map[string]any{}
	for _, r := range rooms {
		state := []any{map[string]any{
			"type": "m.room.name", "state_key": "", "event_id": "$name-" + r.ID,
			"sender": "@a:example.org", "origin_server_ts": 1,
			"content": map[string]any{"name": r.Name},
		}}
		if r.IsSpace {
			state = append(state, map[string]any{
				"type": "m.room.create", "state_key": "", "event_id": "$create-" + r.ID,
				"sender": "@me:example.org", "origin_server_ts": 1,
				"content": map[string]any{"type": "m.space"},
			})
		}
		for _, id := range r.SpaceChildren {
			state = append(state, map[string]any{
				"type": "m.space.child", "state_key": id, "event_id": "$child-" + id,
				"sender": "@a:example.org", "origin_server_ts": 1,
				"content": map[string]any{"via": []string{"example.org"}},
			})
		}
		for _, id := range r.SpaceParents {
			state = append(state, map[string]any{
				"type": "m.space.parent", "state_key": id, "event_id": "$parent-" + id,
				"sender": "@a:example.org", "origin_server_ts": 1,
				"content": map[string]any{"via": []string{"example.org"}},
			})
		}
		join[r.ID] = map[string]any{"state": map[string]any{"events": state}}
	}
	raw, err := json.Marshal(map[string]any{
		"next_batch": "s1", "rooms": map[string]any{"join": join},
	})
	if err != nil {
		t.Fatal(err)
	}
	var resp matrix.SyncResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	store.SetIdentity("@me:example.org", "https://example.org")
	store.ApplySync(&resp)
	c.refresh()
	return e, root, c, store
}

func TestSpaceGraphGeometryAndPaging(t *testing.T) {
	_, _, c, _ := spaceGraphFixture(t)
	c.showSpaceGraph()
	b := c.overlayBounds(c.width, c.height)
	if c.ovKind != ovSpaceGraph || len(c.spaceGraph.candidates) != len(c.rooms)-1 {
		t.Fatalf("graph = %+v", c.spaceGraph)
	}
	if c.spaceGraphPages() < 2 || len(c.visibleSpaceNodes()) != spaceGraphRowsPerPage {
		t.Fatalf("pages = %d, visible = %d", c.spaceGraphPages(), len(c.visibleSpaceNodes()))
	}
	for i := 0; i < spaceGraphRowsPerPage; i++ {
		if !inside(c.spaceCandidateRect(b, i), b) {
			t.Fatalf("candidate %d outside sheet", i)
		}
	}
	for zone := spaceZoneChild; zone <= spaceZoneParent; zone++ {
		if !inside(c.spaceZoneRect(b, zone), b) {
			t.Fatalf("zone %d outside sheet", zone)
		}
	}
	if !inside(c.spaceGraphBackRect(b), b) || !inside(c.spaceGraphPageRect(b, 1), b) {
		t.Fatal("navigation buttons outside sheet")
	}
	next := c.spaceGraphPageRect(b, 1)
	c.clickSpaceGraph(next.X+2, next.Y+2, b)
	if c.spaceGraph.page != 1 {
		t.Fatalf("page = %d", c.spaceGraph.page)
	}
	children, parents := c.spaceGraphLinks()
	if len(children) != 1 || children[0] != "!c:example.org" ||
		len(parents) != 1 || parents[0] != "!p:example.org" {
		t.Fatalf("links = %v / %v", children, parents)
	}
	if !inside(c.spaceRemoveRect(b, spaceZoneChild, 0), c.spaceLinkRect(b, spaceZoneChild, 0)) {
		t.Fatal("remove hit region drifted from its row")
	}
}

type spaceStateCapture struct {
	mu   sync.Mutex
	reqs []string
	body []map[string]any
}

func (s *spaceStateCapture) add(path string, body map[string]any) {
	s.mu.Lock()
	s.reqs = append(s.reqs, path)
	s.body = append(s.body, body)
	s.mu.Unlock()
}

func (s *spaceStateCapture) snapshot() ([]string, []map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.reqs...), append([]map[string]any(nil), s.body...)
}

func spaceStateServer() (*httptest.Server, *spaceStateCapture) {
	cap := &spaceStateCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(req.Body).Decode(&b)
		cap.add(req.Method+" "+req.URL.Path, b)
		_, _ = w.Write([]byte(`{"event_id":"$state"}`))
	}))
	return srv, cap
}

func drainFrames(e *headlessEnv, root widget.Widget, c *Controller, done func() bool) {
	deadline := time.Now().Add(2 * time.Second)
	for !done() && time.Now().Before(deadline) {
		e.frame(root, c)
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSpaceGraphDragWritesStateAndUpdatesStore(t *testing.T) {
	e, root, c, store := spaceGraphFixture(t)
	srv, cap := spaceStateServer()
	defer srv.Close()
	client, err := matrix.NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	client.UserID = "@me:example.org"
	c.session = matrix.NewSession(client, store)
	c.showSpaceGraph()
	b := c.overlayBounds(c.width, c.height)
	wantID := c.visibleSpaceNodes()[0].id
	from := c.spaceCandidateRect(b, 0)
	c.spaceGraphMouseDown(from.X+20, from.Y+20)
	if c.spaceGraph.drag == nil {
		t.Fatal("MouseDown on a candidate did not start a drag")
	}
	to := c.spaceZoneRect(b, spaceZoneChild)
	c.spaceGraphMouseMove(to.X+40, to.Y+50)
	if c.spaceGraph.drag.x != to.X+40 {
		t.Fatal("drag ghost did not follow the pointer")
	}
	c.spaceGraphMouseUp(to.X+40, to.Y+50)
	if c.spaceGraph.drag != nil || !c.spaceGraph.suppressClick {
		t.Fatal("drag not cleared / click not suppressed")
	}
	drainFrames(e, root, c, func() bool { return !c.spaceGraph.pending })
	if c.spaceGraph.pending {
		t.Fatal("pending flag never cleared")
	}
	reqs, bodies := cap.snapshot()
	if len(reqs) != 1 || !strings.HasSuffix(reqs[0], "/state/m.space.child/"+wantID) {
		t.Fatalf("state writes = %+v, want child %s", reqs, wantID)
	}
	via, _ := bodies[0]["via"].([]any)
	if len(via) != 1 || via[0] != "example.org" {
		t.Fatalf("via = %+v", bodies[0])
	}
	children, _ := c.spaceGraphLinks()
	if len(children) != 2 {
		t.Fatalf("new link not reflected in store: %v", children)
	}
	found := false
	for _, id := range children {
		if id == wantID {
			found = true
		}
	}
	if !found {
		t.Fatalf("dropped id %s missing from links %v", wantID, children)
	}
	// A synthetic click after a drag must not fall through to row activation.
	if !c.clickSpaceGraph(to.X+40, to.Y+50, b) || c.ovKind != ovSpaceGraph {
		t.Fatal("post-drag click changed the sheet")
	}
	// Parent zone only accepts spaces.
	nodes := c.visibleSpaceNodes()
	node := nodes[3]
	c.applySpaceDrop(spaceZoneParent, &node)
	if !strings.Contains(c.toastText(), "空间类型") {
		t.Fatalf("non-space parent not rejected: %q", c.toastText())
	}
}

func TestSpaceGraphRemoveLinkAndNavigation(t *testing.T) {
	e, root, c, store := spaceGraphFixture(t)
	srv, cap := spaceStateServer()
	defer srv.Close()
	client, err := matrix.NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	client.UserID = "@me:example.org"
	c.session = matrix.NewSession(client, store)
	c.showSpaceGraph()
	b := c.overlayBounds(c.width, c.height)
	rm := c.spaceRemoveRect(b, spaceZoneChild, 0)
	c.clickSpaceGraph(rm.X+5, rm.Y+5, b)
	drainFrames(e, root, c, func() bool { return !c.spaceGraph.pending })
	reqs, bodies := cap.snapshot()
	if len(reqs) != 1 || !strings.HasSuffix(reqs[0], "/state/m.space.child/!c:example.org") {
		t.Fatalf("remove writes = %+v", reqs)
	}
	if len(bodies[0]) != 0 {
		t.Fatalf("removal must write empty content, got %+v", bodies[0])
	}
	children, _ := c.spaceGraphLinks()
	if len(children) != 0 {
		t.Fatalf("link not removed: %v", children)
	}
	back := c.spaceGraphBackRect(b)
	c.clickSpaceGraph(back.X+5, back.Y+5, b)
	if c.ovKind != ovList {
		t.Fatal("back button did not open the batch sheet")
	}
}

// A drag released outside the overlay surface synthesizes no MouseClick. The
// suppression flag left behind must not swallow the next genuine click.
func TestSpaceGraphStaleSuppressClickDoesNotSwallowNextClick(t *testing.T) {
	_, _, c, _ := spaceGraphFixture(t)
	c.showSpaceGraph()
	b := c.overlayBounds(c.width, c.height)
	from := c.spaceCandidateRect(b, 0)
	c.spaceGraphMouseDown(from.X+20, from.Y+20)
	c.spaceGraphMouseMove(b.X-120, b.Y-120)
	c.spaceGraphMouseUp(b.X-120, b.Y-120)
	if !c.spaceGraph.suppressClick {
		t.Fatal("drag release did not arm click suppression")
	}

	next := c.spaceGraphPageRect(b, 1)
	c.spaceGraphMouseDown(next.X+2, next.Y+2)
	if c.spaceGraph.suppressClick {
		t.Fatal("stale suppression survived the next press")
	}
	if !c.clickSpaceGraph(next.X+2, next.Y+2, b) || c.spaceGraph.page != 1 {
		t.Fatal("next real click was swallowed")
	}

	// The drag's own synthetic click is still suppressed when it does arrive.
	c.spaceGraphMouseDown(from.X+20, from.Y+20)
	to := c.spaceZoneRect(b, spaceZoneChild)
	c.spaceGraphMouseMove(to.X+40, to.Y+50)
	c.spaceGraphMouseUp(to.X+40, to.Y+50)
	if !c.spaceGraph.suppressClick || !c.clickSpaceGraph(to.X+40, to.Y+50, b) {
		t.Fatal("drag's synthetic click was not suppressed")
	}
	if c.spaceGraph.suppressClick {
		t.Fatal("suppression flag was not consumed")
	}
}
