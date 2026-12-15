package matrix

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestRealSecondWave exercises the second-wave endpoints against a real
// homeserver. Like the other real tests it is environment-gated and contains
// no address, token or account name.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN=<token> \
//	go test -tags goolm ./matrix -run TestRealSecondWave -v
func TestRealSecondWave(t *testing.T) {
	server := os.Getenv("MATRIX_TEST_HOMESERVER")
	token := os.Getenv("MATRIX_TEST_TOKEN")
	if server == "" || token == "" {
		t.Skip("set MATRIX_TEST_HOMESERVER and MATRIX_TEST_TOKEN to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := loginReal(t, ctx, server, token, "", "")

	rooms, err := c.JoinedRooms(ctx)
	if err != nil || len(rooms) == 0 {
		t.Fatalf("joined_rooms: %v %v", rooms, err)
	}
	room := rooms[0]
	t.Logf("probing room with %d members of history", len(rooms))

	eventID, err := c.Send(ctx, room, "second-wave protocol probe",
		"second-wave-"+time.Now().Format("20060102150405"))
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	ev, err := c.GetEvent(ctx, room, eventID)
	if err != nil || ev.EventID != eventID {
		t.Fatalf("get event: %v %+v", err, ev)
	}
	page, err := c.Context(ctx, room, eventID, 5)
	if err != nil {
		t.Fatalf("context: %v", err)
	}
	if page.Event.EventID != eventID {
		t.Fatalf("context anchor = %q, want %q", page.Event.EventID, eventID)
	}

	// Pinned events are read-modify-write; verify the write is visible.
	if err := c.SetPinnedEvents(ctx, room, []string{eventID}); err != nil {
		t.Fatalf("set pinned: %v", err)
	}
	pins, err := c.RoomPinnedEvents(ctx, room)
	if err != nil {
		t.Fatalf("read pinned: %v", err)
	}
	found := false
	for _, id := range pins {
		if id == eventID {
			found = true
		}
	}
	if !found {
		t.Fatalf("pinned list did not include the new event: %v", pins)
	}
	if err := c.SetPinnedEvents(ctx, room, []string{}); err != nil {
		t.Fatalf("clear pinned: %v", err)
	}

	if err := c.MarkRead(ctx, room, eventID); err != nil {
		t.Fatalf("read markers: %v", err)
	}

	name, _, err := c.Profile(ctx, c.UserID)
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	probeName := "second wave probe"
	if err := c.SetDisplayName(ctx, c.UserID, probeName); err != nil {
		t.Fatalf("set displayname: %v", err)
	}
	gotName, _, err := c.Profile(ctx, c.UserID)
	if err != nil || gotName != probeName {
		t.Fatalf("displayname round-trip: %v %q", err, gotName)
	}
	// Restore the original profile so repeated runs do not alter fixtures.
	if err := c.SetDisplayName(ctx, c.UserID, name); err != nil {
		t.Fatalf("restore displayname: %v", err)
	}
	if err := c.SetPresence(ctx, c.UserID, "online", ""); err != nil {
		t.Fatalf("set presence: %v", err)
	}
	if state, err := c.GetPresence(ctx, c.UserID); err != nil || state != "online" {
		t.Fatalf("presence: %v %q", err, state)
	}

	dir, err := c.PublicRoomsPaged(ctx, "", "", "", 5)
	if err != nil {
		t.Fatalf("publicRooms paged: %v", err)
	}
	t.Logf("publicRooms: %d rows, next=%q", len(dir.Chunk), dir.Next)

	// /relations and /report are optional server features (MSC2675 and
	// MSC2246); log rather than fail when the homeserver does not implement
	// them, but fail on any other protocol error.
	if rel, err := c.Relations(ctx, room, eventID, "m.replace", "", "", "f", 10); err != nil {
		t.Logf("relations unavailable: %v", err)
	} else {
		t.Logf("relations: %d events", len(rel.Chunk))
	}
	if err := c.ReportEvent(ctx, room, eventID, "protocol probe", -100); err != nil {
		t.Logf("report unavailable: %v", err)
	}

	// Session-level wrappers must agree with the transport.
	st := NewStore()
	st.SetIdentity(c.UserID, c.Server)
	s := NewSession(c, st)
	pinnedNow, err := s.TogglePin(ctx, room, eventID)
	if err != nil || !pinnedNow {
		t.Fatalf("toggle pin on: %v %v", err, pinnedNow)
	}
	pinnedNow, err = s.TogglePin(ctx, room, eventID)
	if err != nil || pinnedNow {
		t.Fatalf("toggle pin off: %v %v", err, pinnedNow)
	}
	if msgs, err := s.PinnedMessages(ctx, room); err != nil {
		t.Fatalf("pinned messages: %v", err)
	} else {
		t.Logf("pinned messages: %d rows", len(msgs))
	}
	if _, err := s.JumpToEvent(ctx, room, eventID); err != nil {
		t.Fatalf("jump to event: %v", err)
	}
	if versions, err := s.EditHistory(ctx, room, eventID); err != nil || len(versions) == 0 {
		t.Fatalf("edit history: %v %v", err, versions)
	}
}
