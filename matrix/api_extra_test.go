package matrix

import (
	"context"
	"strings"
	"testing"
)

// The second-wave endpoints must all use the same auth/error path as the
// original transport; these tests pin their method, path and body shape.
func TestAPIExtraEndpoints(t *testing.T) {
	rec := &apiRecorder{reply: map[string]any{
		"room_id": "!r:example.org", "event_id": "$ev", "chunk": []any{},
		"start": "t0", "end": "t1", "next_batch": "nb", "pinned": []string{"$one", "$two"},
		"event": map[string]any{"event_id": "$ev", "type": "m.room.message"},
	}}
	c, srv := rec.server(t)
	defer srv.Close()
	ctx := context.Background()
	room := "!r:example.org"

	cases := []struct {
		name, method, path, body string
		call                     func() error
	}{
		{"forget", "POST", "/_matrix/client/v3/rooms/!r:example.org/forget", "{}",
			func() error { return c.ForgetRoom(ctx, room) }},
		{"ban", "POST", "/_matrix/client/v3/rooms/!r:example.org/ban", `"user_id":"@b:example.org"`,
			func() error { return c.BanUser(ctx, room, "@b:example.org", "spam") }},
		{"unban", "POST", "/_matrix/client/v3/rooms/!r:example.org/unban", `"user_id":"@b:example.org"`,
			func() error { return c.UnbanUser(ctx, room, "@b:example.org") }},
		{"report", "POST", "/_matrix/client/v3/rooms/!r:example.org/report/$ev", `"score":-100`,
			func() error { return c.ReportEvent(ctx, room, "$ev", "spam", -100) }},
		{"event", "GET", "/_matrix/client/v3/rooms/!r:example.org/event/$ev", "",
			func() error { _, err := c.GetEvent(ctx, room, "$ev"); return err }},
		{"context", "GET", "/_matrix/client/v3/rooms/!r:example.org/context/$ev?limit=20", "",
			func() error { _, err := c.Context(ctx, room, "$ev", 20); return err }},
		{"relations", "GET", "/_matrix/client/v1/rooms/!r:example.org/relations/$ev/m.replace?dir=f&limit=30", "",
			func() error { _, err := c.Relations(ctx, room, "$ev", "m.replace", "", "", "f", 30); return err }},
		{"publicRooms", "POST", "/_matrix/client/v3/publicRooms?server=example.org&since=nb", `"limit":20`,
			func() error { _, err := c.PublicRoomsPaged(ctx, "example.org", "", "nb", 20); return err }},
		{"displayname", "PUT", "/_matrix/client/v3/profile/@me:example.org/displayname", `"displayname":"Me"`,
			func() error { return c.SetDisplayName(ctx, c.UserID, "Me") }},
		{"avatar", "PUT", "/_matrix/client/v3/profile/@me:example.org/avatar_url", `"avatar_url":"mxc://example.org/x"`,
			func() error { return c.SetAvatarURL(ctx, c.UserID, "mxc://example.org/x") }},
		{"presence", "PUT", "/_matrix/client/v3/presence/@me:example.org/status", `"presence":"online"`,
			func() error { return c.SetPresence(ctx, c.UserID, "online", "hi") }},
		{"state", "GET", "/_matrix/client/v3/rooms/!r:example.org/state/m.room.pinned_events", "",
			func() error { _, err := c.GetRoomState(ctx, room, "m.room.pinned_events", ""); return err }},
		{"pinned", "PUT", "/_matrix/client/v3/rooms/!r:example.org/state/m.room.pinned_events", `"pinned":["$ev"]`,
			func() error { return c.SetPinnedEvents(ctx, room, []string{"$ev"}) }},
		{"topic", "PUT", "/_matrix/client/v3/rooms/!r:example.org/state/m.room.topic", `"topic":"new"`,
			func() error { return c.SetRoomTopic(ctx, room, "new") }},
		{"encryption", "PUT", "/_matrix/client/v3/rooms/!r:example.org/state/m.room.encryption", `"algorithm":"m.megolm.v1.aes-sha2"`,
			func() error { return c.EnableEncryption(ctx, room) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); err != nil {
				t.Fatalf("call failed: %v", err)
			}
			method, path, body := rec.last()
			// url.PathEscape encodes the leading "!" of a Matrix room ID.
			wantPath := strings.ReplaceAll(tc.path, "!", "%21")
			if method != tc.method || path != wantPath {
				t.Fatalf("got %s %s, want %s %s", method, path, tc.method, wantPath)
			}
			if tc.body != "" && !strings.Contains(body, tc.body) {
				t.Fatalf("body %q does not contain %q", body, tc.body)
			}
		})
	}
}

func TestAPIExtraResponseShapes(t *testing.T) {
	rec := &apiRecorder{reply: map[string]any{
		"chunk":         []any{},
		"next_batch":    "next-page",
		"prev_batch":    "prev-page",
		"pinned":        []string{"$one", "$two"},
		"event":         map[string]any{"event_id": "$anchor"},
		"events_before": []any{}, "events_after": []any{},
	}}
	c, srv := rec.server(t)
	defer srv.Close()
	ctx := context.Background()

	page, err := c.PublicRoomsPaged(ctx, "", "chat", "", 10)
	if err != nil || page.Next != "next-page" || page.Prev != "prev-page" {
		t.Fatalf("public rooms paging: %v %+v", err, page)
	}
	_, _, body := rec.last()
	if !strings.Contains(body, `"generic_search_term":"chat"`) {
		t.Fatalf("directory filter missing: %s", body)
	}
	rel, err := c.Relations(ctx, "!r:example.org", "$anchor", "m.replace", "", "", "f", 10)
	if err != nil || rel.NextBatch != "next-page" {
		t.Fatalf("relations: %v %+v", err, rel)
	}
	ctxPage, err := c.Context(ctx, "!r:example.org", "$anchor", 5)
	if err != nil || ctxPage.Event.EventID != "$anchor" {
		t.Fatalf("context: %v %+v", err, ctxPage)
	}
	pins, err := c.RoomPinnedEvents(ctx, "!r:example.org")
	if err != nil || len(pins) != 2 || pins[1] != "$two" {
		t.Fatalf("pinned events: %v %v", err, pins)
	}
}

func TestAPIExtraRejectsLocalEventIDs(t *testing.T) {
	c, err := NewClient("https://example.org", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ReportEvent(context.Background(), "!r:example.org", "local:txn", "spam", -100); err == nil {
		t.Fatal("reporting an optimistic event must fail before any HTTP call")
	}
	if err := c.MarkRead(context.Background(), "!r:example.org", "local:txn"); err != nil {
		t.Fatalf("read markers should be a no-op for local rows: %v", err)
	}
}
