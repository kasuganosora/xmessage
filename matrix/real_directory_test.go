package matrix

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestRealDirectoryFilter checks the dedicated filter panel's wire shape
// against a real homeserver: room_types ["m.space"] and room_types [null]
// must return different, correctly typed chunks, and the keyword must be
// applied on top of the same filter object.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN=<token> \
//	go test -tags goolm ./matrix -run TestRealDirectoryFilter -v
func TestRealDirectoryFilter(t *testing.T) {
	server := os.Getenv("MATRIX_TEST_HOMESERVER")
	token := os.Getenv("MATRIX_TEST_TOKEN")
	if server == "" || token == "" {
		t.Skip("set MATRIX_TEST_HOMESERVER and MATRIX_TEST_TOKEN to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := loginReal(t, ctx, server, token, "", "")
	suffix := fmt.Sprint(time.Now().UnixNano() % 100000000)
	name := "dirfilter-" + suffix

	var created struct {
		RoomID string `json:"room_id"`
	}
	if err := doRateLimited(t, ctx, c, http.MethodPost, apiPrefix+"/createRoom",
		map[string]any{"name": name + "-room", "preset": "public_chat", "visibility": "public"},
		&created); err != nil || created.RoomID == "" {
		t.Fatalf("create room: %v / %+v", err, created)
	}
	room := created.RoomID
	var space struct {
		RoomID string `json:"room_id"`
	}
	if err := doRateLimited(t, ctx, c, http.MethodPost, apiPrefix+"/createRoom",
		map[string]any{"name": name + "-space", "preset": "public_chat", "visibility": "public",
			"creation_content": map[string]any{"type": "m.space"}}, &space); err != nil || space.RoomID == "" {
		t.Fatalf("create space: %v / %+v", err, space)
	}

	// Some homeservers only publish rooms when an explicit directory
	// visibility write is allowed by room_list_publication_rules.
	for _, id := range []string{room, space.RoomID} {
		if err := c.SetDirectoryVisibility(ctx, id, "public"); err != nil {
			t.Skipf("this server does not allow publishing rooms: %v", err)
		}
	}

	check := func(q DirectoryQuery, wantID string, wantType string) {
		t.Helper()
		page, err := c.PublicRoomsFiltered(ctx, q)
		if err != nil {
			t.Fatalf("filtered directory %+v: %v", q, err)
		}
		found := false
		for _, r := range page.Chunk {
			if r.ID != wantID {
				continue
			}
			found = true
			if r.RoomType != wantType {
				t.Fatalf("%s room_type = %q, want %q", r.ID, r.RoomType, wantType)
			}
		}
		if !found {
			t.Fatalf("%s missing from %d results for %+v", wantID, len(page.Chunk), q)
		}
	}
	base := DirectoryQuery{Search: name, Limit: 50}
	check(base, room, "")
	check(base, space.RoomID, "m.space")
	spaces := base
	spaces.RoomType = "m.space"
	page, err := c.PublicRoomsFiltered(ctx, spaces)
	if err != nil {
		t.Fatalf("space-only query: %v", err)
	}
	for _, r := range page.Chunk {
		if r.RoomType != "m.space" {
			t.Fatalf("space-only query returned %s (%q)", r.ID, r.RoomType)
		}
	}
	rooms := base
	rooms.RoomType = "room"
	page, err = c.PublicRoomsFiltered(ctx, rooms)
	if err != nil {
		t.Fatalf("room-only query: %v", err)
	}
	for _, r := range page.Chunk {
		if r.RoomType == "m.space" {
			t.Fatalf("room-only query returned space %s", r.ID)
		}
	}
	t.Logf("directory filter verified: room=%s space=%s", room, space.RoomID)
}
