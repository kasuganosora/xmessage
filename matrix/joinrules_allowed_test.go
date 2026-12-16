package matrix

import (
	"context"
	"strings"
	"testing"
)

func TestSetJoinRulesAllowedWireShape(t *testing.T) {
	rec := &apiRecorder{reply: map[string]any{"event_id": "$state"}}
	c, srv := rec.server(t)
	defer srv.Close()
	ctx := context.Background()
	room := "!r:example.org"

	if err := c.SetJoinRulesAllowed(ctx, room, "restricted", []string{"!space:example.org"}); err != nil {
		t.Fatal(err)
	}
	method, path, body := rec.last()
	if method != "PUT" || path != apiPrefix+"/rooms/%21r:example.org/state/m.room.join_rules" {
		t.Fatalf("state write = %s %s", method, path)
	}
	if !strings.Contains(body, `"join_rule":"restricted"`) ||
		!strings.Contains(body, `"allowed":[{"room_id":"!space:example.org"}]`) {
		t.Fatalf("allowed body = %s", body)
	}
	if err := c.SetJoinRules(ctx, room, "invite"); err != nil {
		t.Fatal(err)
	}
	_, _, body = rec.last()
	if strings.Contains(body, "allowed") {
		t.Fatalf("non-restricted rule must drop the allowlist: %s", body)
	}
}

func TestJoinRulesReadsAllowlist(t *testing.T) {
	rec := &apiRecorder{reply: map[string]any{
		"join_rule": "knock_restricted",
		"allowed": []any{
			map[string]any{"room_id": "!a:example.org"},
			map[string]any{"room_id": "!b:example.org"},
			map[string]any{"room_id": ""},
			"malformed",
		},
	}}
	c, srv := rec.server(t)
	defer srv.Close()
	rule, ids, err := c.JoinRules(context.Background(), "!r:example.org")
	if err != nil || rule != "knock_restricted" || len(ids) != 2 ||
		ids[0] != "!a:example.org" || ids[1] != "!b:example.org" {
		t.Fatalf("join rules = %q %v / %v", rule, ids, err)
	}
}

func TestSetJoinRuleAllowedValidation(t *testing.T) {
	c, srv := (&apiRecorder{}).server(t)
	defer srv.Close()
	s := NewSession(c, NewStore())
	if err := s.SetJoinRuleAllowed(context.Background(), "!r:example.org", "restricted", nil); err == nil {
		t.Fatal("restricted without an allowlist must fail before HTTP")
	}
	// A non-restricted rule must not be rejected for a missing allowlist.
	// WriteRoomState checks local power levels, so use the Client path here.
	if err := c.SetJoinRulesAllowed(context.Background(), "!r:example.org", "public", nil); err != nil {
		t.Fatalf("public rule: %v", err)
	}
}

func TestStoreFoldsAllowedSpaces(t *testing.T) {
	st := NewStore()
	st.ApplySync(syncFromExtraJSON(t, `{
      "next_batch":"s1",
      "rooms":{"join":{"!r:example.org":{"state":{"events":[
        {"type":"m.room.join_rules","state_key":"","event_id":"$j","sender":"@a:example.org",
         "origin_server_ts":1,"content":{"join_rule":"restricted",
           "allowed":[{"room_id":"!a:example.org"},{"room_id":"!b:example.org"}]}}
      ]}}}}
    }`))
	r, ok := st.RoomByID("!r:example.org")
	if !ok || r.JoinRule != "restricted" || len(r.AllowedSpaces) != 2 {
		t.Fatalf("room = %+v / %v", r, ok)
	}
	// Snapshot must not alias the live slice.
	snap := st.Snapshot()
	snap.Rooms[0].AllowedSpaces[0] = "tampered"
	if r2, _ := st.RoomByID("!r:example.org"); r2.AllowedSpaces[0] != "!a:example.org" {
		t.Fatal("snapshot aliased the allowlist")
	}
	st.SetRoomAllowedSpaces("!r:example.org", []string{"!c:example.org"})
	if r3, _ := st.RoomByID("!r:example.org"); len(r3.AllowedSpaces) != 1 || r3.AllowedSpaces[0] != "!c:example.org" {
		t.Fatalf("local update = %+v", r3)
	}
}
