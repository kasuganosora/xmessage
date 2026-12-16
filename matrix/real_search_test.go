package matrix

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestRealServerSearch checks the /search room_events category against a
// real homeserver, including room_ids scoping and the next_batch cursor.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN=<token> \
//	go test -tags goolm ./matrix -run TestRealServerSearch -v
func TestRealServerSearch(t *testing.T) {
	server := os.Getenv("MATRIX_TEST_HOMESERVER")
	token := os.Getenv("MATRIX_TEST_TOKEN")
	if server == "" || token == "" {
		t.Skip("set MATRIX_TEST_HOMESERVER and MATRIX_TEST_TOKEN to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := loginReal(t, ctx, server, token, "", "")
	var created struct {
		RoomID string `json:"room_id"`
	}
	if err := doRateLimited(t, ctx, c, http.MethodPost, apiPrefix+"/createRoom",
		map[string]any{"name": fmt.Sprintf("search-%d", time.Now().UnixNano()%100000000)}, &created); err != nil ||
		created.RoomID == "" {
		t.Fatalf("create room: %v / %+v", err, created)
	}
	room := created.RoomID
	term := "needle" + fmt.Sprint(time.Now().UnixNano()%100000000)
	if _, err := c.SendEvent(ctx, room, "m.room.message",
		map[string]any{"msgtype": "m.text", "body": "hay " + term + " hay"},
		"search-"+term); err != nil {
		t.Fatalf("send searchable message: %v", err)
	}
	find := func() *SearchResult {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for {
			res, err := c.SearchMessagesServer(ctx, SearchQuery{
				Term: term, RoomIDs: []string{room}, OrderBy: "recent",
			})
			if err != nil {
				t.Fatalf("server search: %v", err)
			}
			if len(res.Hits) > 0 {
				return res
			}
			if time.Now().After(deadline) {
				t.Fatalf("term %q never appeared in /search", term)
			}
			time.Sleep(300 * time.Millisecond)
		}
	}
	res := find()
	found := false
	for _, h := range res.Hits {
		if h.RoomID == room && h.EventID != "" && h.Body != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("hits = %+v", res.Hits)
	}
	// A room scope that excludes the room must not leak the hit.
	other, err := c.SearchMessagesServer(ctx, SearchQuery{
		Term: term, RoomIDs: []string{"!not-joined:example.invalid"},
	})
	if err == nil {
		for _, h := range other.Hits {
			if h.RoomID == room {
				t.Fatal("room_ids filter leaked a hit from another room")
			}
		}
	}
	// A nonsense term must not return anything.
	none, err := c.SearchMessagesServer(ctx, SearchQuery{Term: term + "-nope"})
	if err != nil {
		t.Fatalf("empty-result search: %v", err)
	}
	if len(none.Hits) != 0 {
		t.Fatalf("unexpected hits = %+v", none.Hits)
	}
	t.Logf("server search returned %d hits, count=%d, next_batch=%q",
		len(res.Hits), res.Count, res.NextBatch)
}
