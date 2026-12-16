package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	uimath "github.com/kasuganosora/ui/math"

	"matrix-client/matrix"
)

func TestDirectoryFilterGeometryAndSharedInput(t *testing.T) {
	c := formController(t)
	c.showDirectoryFilter()
	if c.ovKind != ovDirectory {
		t.Fatal("filter sheet did not open")
	}
	b := c.overlayBounds(c.width, c.height)
	rects := []uimath.Rect{
		c.directoryFieldRect(b, 0), c.directoryFieldRect(b, 1),
		c.directoryTypeRect(b), c.directoryLimitRect(b),
		c.directoryApplyRect(b), c.directoryResetRect(b),
	}
	for i, r := range rects {
		if !inside(r, b) {
			t.Fatalf("control %d outside sheet: %+v", i, r)
		}
	}
	if c.overlayPages() != 1 {
		t.Fatal("filter sheet must not use generic paging")
	}
	// The shared Input widget must sit on the active field.
	if !inside(c.modalInput.Bounds(), c.directoryFieldRect(b, c.dirFilter.field)) {
		t.Fatalf("input %+v not on field %d", c.modalInput.Bounds(), c.dirFilter.field)
	}
	c.selectDirectoryField(dirFieldServer)
	if !inside(c.modalInput.Bounds(), c.directoryFieldRect(b, dirFieldServer)) {
		t.Fatal("input did not follow the active field")
	}
}

func TestDirectoryFilterCommitsAndCycles(t *testing.T) {
	c := formController(t)
	c.showDirectoryFilter()
	b := c.overlayBounds(c.width, c.height)
	c.selectDirectoryField(dirFieldServer)
	c.modalInput.SetValue("  example.org  ")
	c.clickDirectoryFilter(c.directoryFieldRect(b, 1).X+5, c.directoryFieldRect(b, 1).Y+5, b)
	if c.dirFilter.server != "example.org" || c.modalInput.Value() != "" {
		t.Fatalf("server = %q, input = %q", c.dirFilter.server, c.modalInput.Value())
	}
	c.modalInput.SetValue("chat rooms")
	c.clickDirectoryFilter(c.directoryTypeRect(b).X+5, c.directoryTypeRect(b).Y+5, b)
	if c.dirFilter.search != "chat rooms" || c.dirFilter.roomType != "m.space" {
		t.Fatalf("filter = %+v", c.dirFilter)
	}
	c.clickDirectoryFilter(c.directoryTypeRect(b).X+5, c.directoryTypeRect(b).Y+5, b)
	if c.dirFilter.roomType != "room" {
		t.Fatalf("type = %q", c.dirFilter.roomType)
	}
	c.clickDirectoryFilter(c.directoryLimitRect(b).X+5, c.directoryLimitRect(b).Y+5, b)
	if c.dirFilter.limit != 50 {
		t.Fatalf("limit = %d", c.dirFilter.limit)
	}
	q := c.dirFilter.query("s2")
	if q.Server != "example.org" || q.Search != "chat rooms" ||
		q.RoomType != "room" || q.Limit != 50 || q.Since != "s2" {
		t.Fatalf("query = %+v", q)
	}
	c.clickDirectoryFilter(c.directoryResetRect(b).X+5, c.directoryResetRect(b).Y+5, b)
	if c.dirFilter != defaultDirectoryFilter() {
		t.Fatalf("reset = %+v", c.dirFilter)
	}
}

type directoryServer struct {
	mu   sync.Mutex
	body map[string]any
	path string
}

func (d *directoryServer) snapshot() (string, map[string]any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.path, d.body
}

func TestDirectoryFilterResultsKeepQuery(t *testing.T) {
	ds := &directoryServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(req.Body).Decode(&b)
		ds.mu.Lock()
		ds.path, ds.body = req.URL.RequestURI(), b
		ds.mu.Unlock()
		_, _ = w.Write([]byte(`{"chunk":[{"room_id":"!s:example.org","name":"Space","num_joined_members":3,"room_type":"m.space"}],"next_batch":"s2"}`))
	}))
	defer srv.Close()
	client, err := matrix.NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	e := newHeadlessEnv(1280, 800)
	root, c, _ := e.build(t)
	c.session = matrix.NewSession(client, c.store)
	c.dirFilter = directoryFilter{server: "example.org", search: "chat", roomType: "m.space", limit: 10}
	c.showDirectoryFilter()
	b := c.overlayBounds(c.width, c.height)
	c.clickDirectoryFilter(c.directoryApplyRect(b).X+5, c.directoryApplyRect(b).Y+5, b)
	deadline := time.Now().Add(2 * time.Second)
	for c.ovKind != ovList && time.Now().Before(deadline) {
		e.frame(root, c)
		time.Sleep(5 * time.Millisecond)
	}
	if c.ovKind != ovList {
		t.Fatal("directory results never opened (postUI task lost)")
	}
	path, body := ds.snapshot()
	if path != "/_matrix/client/v3/publicRooms?server=example.org" || body["limit"] != float64(10) {
		t.Fatalf("request = %s %+v", path, body)
	}
	filter, _ := body["filter"].(map[string]any)
	if filter["generic_search_term"] != "chat" {
		t.Fatalf("filter = %+v", filter)
	}
	types, _ := filter["room_types"].([]any)
	if len(types) != 1 || types[0] != "m.space" {
		t.Fatalf("room_types = %+v", types)
	}
	if len(c.ovRows) != 3 || c.ovRows[0].Key != "dir:filter" ||
		c.ovRows[1].Key != "join:!s:example.org" ||
		c.ovRows[2].Key != "page:public|example.org|s2" {
		t.Fatalf("rows = %+v", c.ovRows)
	}
	if !strings.Contains(c.ovRows[1].Sub, "空间") {
		t.Fatalf("space row sub = %q", c.ovRows[1].Sub)
	}
	// Paging must reuse the same filter rather than dropping it.
	c.extraAction(c.ovRows[2].Key)
	deadline = time.Now().Add(2 * time.Second)
	for !strings.Contains(ds.snapshotPath(), "since=s2") && time.Now().Before(deadline) {
		e.frame(root, c)
		time.Sleep(5 * time.Millisecond)
	}
	path, body = ds.snapshot()
	if !strings.Contains(path, "since=s2") {
		t.Fatalf("paged request = %s", path)
	}
	filter, _ = body["filter"].(map[string]any)
	if filter["generic_search_term"] != "chat" {
		t.Fatalf("paging dropped the keyword: %+v", filter)
	}
}

func (d *directoryServer) snapshotPath() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.path
}
