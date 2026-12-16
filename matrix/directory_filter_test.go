package matrix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

type directoryCapture struct {
	mu   sync.Mutex
	path string
	body map[string]any
}

func TestPublicRoomsFilteredWireShape(t *testing.T) {
	cap := &directoryCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(req.Body).Decode(&b)
		cap.mu.Lock()
		cap.path, cap.body = req.URL.RequestURI(), b
		cap.mu.Unlock()
		_, _ = w.Write([]byte(`{"chunk":[],"total_room_count_estimate":0}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	check := func(q DirectoryQuery, wantTypes []any, wantSearch string) {
		t.Helper()
		if _, err := c.PublicRoomsFiltered(context.Background(), q); err != nil {
			t.Fatal(err)
		}
		cap.mu.Lock()
		path, body := cap.path, cap.body
		cap.mu.Unlock()
		filter, _ := body["filter"].(map[string]any)
		if wantSearch != "" && filter["generic_search_term"] != wantSearch {
			t.Fatalf("search = %+v", filter)
		}
		types, _ := filter["room_types"].([]any)
		if len(types) != len(wantTypes) {
			t.Fatalf("room_types = %+v, want %+v (body %+v, path %s)", types, wantTypes, body, path)
		}
		for i := range wantTypes {
			if types[i] != wantTypes[i] {
				t.Fatalf("room_types[%d] = %v, want %v", i, types[i], wantTypes[i])
			}
		}
	}
	base := DirectoryQuery{Server: "example.org", Search: "chat", Since: "s1", Limit: 50}
	check(base, nil, "chat")
	cap.mu.Lock()
	p := cap.path
	cap.mu.Unlock()
	if p != "/_matrix/client/v3/publicRooms?server=example.org&since=s1" {
		t.Fatalf("path = %s", p)
	}
	check(DirectoryQuery{RoomType: "m.space"}, []any{"m.space"}, "")
	check(DirectoryQuery{RoomType: "room"}, []any{nil}, "")
	check(DirectoryQuery{RoomType: "bogus", Limit: 999}, nil, "")
	cap.mu.Lock()
	limit := cap.body["limit"]
	cap.mu.Unlock()
	if limit != float64(20) {
		t.Fatalf("invalid limit not normalised: %v", limit)
	}
}

func TestPublicRoomsPagedStaysCompatible(t *testing.T) {
	cap := &directoryCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(req.Body).Decode(&b)
		cap.mu.Lock()
		cap.path, cap.body = req.URL.RequestURI(), b
		cap.mu.Unlock()
		_, _ = w.Write([]byte(`{"chunk":[]}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.PublicRoomsPaged(context.Background(), "example.org", "chat", "", 20); err != nil {
		t.Fatal(err)
	}
	cap.mu.Lock()
	defer cap.mu.Unlock()
	filter, _ := cap.body["filter"].(map[string]any)
	if filter["generic_search_term"] != "chat" {
		t.Fatalf("paged body = %+v", cap.body)
	}
	if _, ok := filter["room_types"]; ok {
		t.Fatalf("paged call must not add room_types: %+v", filter)
	}
}
