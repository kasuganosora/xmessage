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

type searchCapture struct {
	mu   sync.Mutex
	path string
	body map[string]any
}

func (s *searchCapture) set(path string, body map[string]any) {
	s.mu.Lock()
	s.path, s.body = path, body
	s.mu.Unlock()
}

func (s *searchCapture) get() (string, map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.path, s.body
}

func searchCategoriesBody(body map[string]any) map[string]any {
	cats, _ := body["search_categories"].(map[string]any)
	events, _ := cats["room_events"].(map[string]any)
	return events
}

func TestSearchMessagesServerWireShape(t *testing.T) {
	cap := &searchCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(req.Body).Decode(&b)
		cap.set(req.URL.Path, b)
		_, _ = w.Write([]byte(`{"search_categories":{"room_events":{` +
			`"count":2,"next_batch":"s2",` +
			`"highlights":["<em>needle</em>"],` +
			`"results":[{"rank":1.5,"result":{"event_id":"$hit","room_id":"!r:example.org",` +
			`"sender":"@b:example.org","origin_server_ts":1700000000000,` +
			`"content":{"msgtype":"m.text","body":"a Needle in the hay"}}}]}}}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	q := SearchQuery{Term: "  needle  ", RoomIDs: []string{"!r:example.org"}, OrderBy: "rank"}
	res, err := c.SearchMessagesServer(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	path, body := cap.get()
	if path != apiPrefix+"/search" {
		t.Fatalf("path = %s", path)
	}
	events := searchCategoriesBody(body)
	if events["search_term"] != "needle" || events["order_by"] != "rank" {
		t.Fatalf("events = %+v", events)
	}
	keys, _ := events["keys"].([]any)
	if len(keys) != 1 || keys[0] != "content.body" {
		t.Fatalf("keys = %+v", keys)
	}
	filter, _ := events["filter"].(map[string]any)
	if filter["limit"] != float64(searchPageSize) {
		t.Fatalf("filter = %+v", filter)
	}
	rooms, _ := filter["rooms"].([]any)
	if len(rooms) != 1 || rooms[0] != "!r:example.org" {
		t.Fatalf("rooms = %+v", rooms)
	}
	if _, ok := events["next_batch"]; ok {
		t.Fatal("first page must not carry next_batch")
	}
	if res.Count != 2 || res.NextBatch != "s2" || len(res.Hits) != 1 {
		t.Fatalf("result = %+v", res)
	}
	hit := res.Hits[0]
	if hit.EventID != "$hit" || hit.RoomID != "!r:example.org" ||
		hit.Body != "a Needle in the hay" || hit.TS != 1700000000000 ||
		hit.Highlight != "needle" {
		t.Fatalf("hit = %+v", hit)
	}
	if _, err := c.SearchMessagesServer(context.Background(),
		SearchQuery{Term: "needle", NextBatch: "s2"}); err != nil {
		t.Fatal(err)
	}
	_, body = cap.get()
	if searchCategoriesBody(body)["next_batch"] != "s2" {
		t.Fatalf("paging body = %+v", searchCategoriesBody(body))
	}
}

func TestSearchMessagesServerErrorsAndValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"errcode":"M_UNRECOGNIZED","error":"Unrecognized request"}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SearchMessagesServer(context.Background(), SearchQuery{Term: ""}); err == nil {
		t.Fatal("empty term must be rejected locally")
	}
	_, err = c.SearchMessagesServer(context.Background(), SearchQuery{Term: "x"})
	if err == nil || !strings.Contains(err.Error(), "/search") {
		t.Fatalf("M_UNRECOGNIZED = %v", err)
	}
}

// Results without an event ID (or room ID) cannot be opened with /context.
// They must not reach the UI as dead "goto:room|" rows.
func TestSearchMessagesServerDropsUnjumpableHits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte(`{"search_categories":{"room_events":{` +
			`"count":3,"results":[` +
			`{"rank":3,"result":{"room_id":"!r:example.org","content":{"body":"no event id"}}},` +
			`{"rank":2,"result":{"event_id":"$noroom","content":{"body":"no room id"}}},` +
			`{"rank":1,"result":{"event_id":"$ok","room_id":"!r:example.org",` +
			`"sender":"@b:example.org","origin_server_ts":1,` +
			`"content":{"body":"needle"}}}]}}}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.SearchMessagesServer(context.Background(), SearchQuery{Term: "needle"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) != 1 || res.Hits[0].EventID != "$ok" || res.Hits[0].RoomID != "!r:example.org" {
		t.Fatalf("hits = %+v", res.Hits)
	}
}
