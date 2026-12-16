package matrix

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const governanceSyncFixture = `{
  "next_batch": "s9",
  "rooms": {"join": {
    "!r:example.org": {
      "state": {"events": [
        {"type":"m.room.create","state_key":"","event_id":"$create","sender":"@a:example.org",
         "origin_server_ts":1,"content":{"creator":"@a:example.org","room_version":"10","type":"m.space"}},
        {"type":"m.room.power_levels","state_key":"","event_id":"$power","sender":"@a:example.org",
         "origin_server_ts":2,"content":{"users":{"@a:example.org":100,"@me:example.org":50},
           "state_default":50,"events_default":0,"ban":75,"kick":50,"invite":50}},
        {"type":"m.room.join_rules","state_key":"","event_id":"$join","sender":"@a:example.org",
         "origin_server_ts":3,"content":{"join_rule":"public"}},
        {"type":"m.room.history_visibility","state_key":"","event_id":"$hist","sender":"@a:example.org",
         "origin_server_ts":4,"content":{"history_visibility":"world_readable"}},
        {"type":"m.room.guest_access","state_key":"","event_id":"$guest","sender":"@a:example.org",
         "origin_server_ts":5,"content":{"guest_access":"can_join"}},
        {"type":"m.room.canonical_alias","state_key":"","event_id":"$alias","sender":"@a:example.org",
         "origin_server_ts":6,"content":{"alias":"#r:example.org","alt_aliases":["#old:example.org"]}},
        {"type":"m.space.parent","state_key":"!parent:example.org","event_id":"$sp","sender":"@a:example.org",
         "origin_server_ts":7,"content":{"via":["example.org"]}},
        {"type":"m.space.child","state_key":"!child:example.org","event_id":"$sc","sender":"@a:example.org",
         "origin_server_ts":8,"content":{"via":["example.org"]}}
      ]},
      "timeline": {"events": [
        {"type":"m.room.tombstone","state_key":"","event_id":"$tomb","sender":"@a:example.org",
         "origin_server_ts":9,"content":{"replacement_room":"!new:example.org","body":"请迁移"}}
      ]}
    }
  }}
}`

func TestSyncFoldsGovernanceState(t *testing.T) {
	s := NewStore()
	s.SetIdentity("@me:example.org", "https://example.org")
	s.ApplySync(syncFromExtraJSON(t, governanceSyncFixture))
	r, ok := s.RoomByID("!r:example.org")
	if !ok {
		t.Fatal("joined room missing")
	}
	if r.Power.UserLevel("@a:example.org") != 100 || r.Power.UserLevel("@me:example.org") != 50 ||
		r.Power.Ban != 75 || r.Power.StateDefault != 50 || r.Power.Kick != 50 {
		t.Fatalf("power levels not folded: %+v", r.Power)
	}
	if r.JoinRule != "public" || r.HistoryVisibility != "world_readable" ||
		r.GuestAccess != "can_join" || r.CanonicalAlias != "#r:example.org" {
		t.Errorf("governance fields not folded: %+v", r)
	}
	if len(r.AltAliases) != 1 || r.AltAliases[0] != "#old:example.org" {
		t.Errorf("alt aliases = %v", r.AltAliases)
	}
	if !r.IsSpace || r.RoomVersion != "10" || r.Creator != "@a:example.org" {
		t.Errorf("create event not folded: %+v", r)
	}
	if r.Tombstone != "!new:example.org" || r.TombstoneBody != "请迁移" {
		t.Errorf("tombstone = %q / %q", r.Tombstone, r.TombstoneBody)
	}
	if len(r.SpaceParents) != 1 || len(r.SpaceChildren) != 1 {
		t.Errorf("space relations = %v / %v", r.SpaceParents, r.SpaceChildren)
	}
	rows := s.Snapshot().Messages["!r:example.org"]
	want := "[房间升级] 请迁移"
	if len(rows) != 1 || rows[0].Body != want {
		t.Fatalf("tombstone system message = %+v, want %q", rows, want)
	}
}

func TestGovernanceSnapshotIsDetached(t *testing.T) {
	s := NewStore()
	s.SetIdentity("@me:example.org", "https://example.org")
	s.ApplySync(syncFromExtraJSON(t, governanceSyncFixture))
	st := s.Snapshot()
	for i := range st.Rooms {
		st.Rooms[i].Power.Users["@a:example.org"] = 0
		st.Rooms[i].Power.Events["m.room.name"] = 1
		st.Rooms[i].AltAliases[0] = "changed"
		st.Rooms[i].SpaceChildren[0] = "changed"
	}
	again, _ := s.RoomByID("!r:example.org")
	if again.Power.UserLevel("@a:example.org") != 100 || len(again.Power.Events) != 0 ||
		again.AltAliases[0] != "#old:example.org" || again.SpaceChildren[0] != "!child:example.org" {
		t.Fatalf("snapshot aliases leaked into the store: %+v", again)
	}
}

func TestApplyRoomStateAndRestoreDefaults(t *testing.T) {
	s := NewStore()
	s.SetIdentity("@me:example.org", "https://example.org")
	s.EnsureRooms([]string{"!r:example.org"})
	evs := []Event{
		{Type: "m.room.join_rules", StateKey: strPtr(""), Content: map[string]any{"join_rule": "knock"}},
		{Type: "m.room.power_levels", StateKey: strPtr(""),
			Content: map[string]any{"users": map[string]any{"@me:example.org": 100}}},
		{Type: "m.space.child", StateKey: strPtr("!child:example.org"), Content: map[string]any{}},
	}
	s.ApplyRoomState("!r:example.org", evs)
	s.SetRoomPublished("!r:example.org", true)
	r, _ := s.RoomByID("!r:example.org")
	if r.JoinRule != "knock" || r.Power.UserLevel("@me:example.org") != 100 ||
		!r.Published || len(r.SpaceChildren) != 1 {
		t.Fatalf("full state not applied: %+v", r)
	}

	// A persisted snapshot from an older build has no governance state.
	restored := NewStore()
	restored.Restore(PersistedState{
		UserID: "@me:example.org", Server: "https://example.org",
		Rooms: []Room{{ID: "!r:example.org", Name: "old"}},
	})
	r2, _ := restored.RoomByID("!r:example.org")
	if r2.Power.StateDefault != 50 || r2.Power.Ban != 50 || r2.Power.Users == nil {
		t.Fatalf("restored room did not get spec defaults: %+v", r2.Power)
	}
}

func strPtr(v string) *string { return &v }

// A room version 12 homeserver can omit the creator from
// m.room.power_levels.users while still authorizing them at 100.
func TestImplicitCreatorPower(t *testing.T) {
	s := NewStore()
	s.SetIdentity("@me:example.org", "https://example.org")
	s.ApplyRoomState("!r:example.org", []Event{
		{Type: "m.room.create", StateKey: strPtr(""), Sender: "@me:example.org",
			Content: map[string]any{"room_version": "12"}},
		{Type: "m.room.power_levels", StateKey: strPtr(""), Sender: "@me:example.org",
			Content: map[string]any{"users": map[string]any{}, "users_default": float64(0),
				"state_default": float64(50), "ban": float64(50), "kick": float64(50),
				"invite": float64(50), "redact": float64(50), "events_default": float64(0)}},
	})
	r, _ := s.RoomByID("!r:example.org")
	if r.Creator != "@me:example.org" || r.RoomVersion != "12" {
		t.Fatalf("create event = %+v", r)
	}
	if got := r.EffectivePower("@me:example.org"); got != 100 {
		t.Fatalf("creator effective power = %d, want 100", got)
	}
	if got := r.EffectivePower("@other:example.org"); got != 0 {
		t.Fatalf("other effective power = %d, want 0", got)
	}
	if !r.Power.AllowedState(r.EffectivePower("@me:example.org"), "m.room.join_rules") {
		t.Fatal("creator must pass the state_default check")
	}
	// An explicit lower level always wins over the implicit creator level.
	r.Power.Users["@me:example.org"] = 25
	if got := r.EffectivePower("@me:example.org"); got != 25 {
		t.Fatalf("explicit entry ignored: %d", got)
	}
}

const powerSyncFixture = `{
  "next_batch": "s1",
  "rooms": {
    "join": {
      "!r:example.org": {
        "state": {"events": [
          {"type":"m.room.power_levels","state_key":"","event_id":"$p","sender":"@a:example.org",
           "content":{"users":{"@a:example.org":100},"state_default":50,"ban":50}}
        ]}
      }
    }
  }
}`

func TestSessionPowerChecksLocally(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"users":{"@me:example.org":0},"state_default":50,"ban":50,
			"kick":50,"invite":50,"redact":50,"events_default":0,"users_default":0}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Token, c.UserID, c.DeviceID = "token", "@me:example.org", "DEV"
	s := NewStore()
	s.SetIdentity(c.UserID, c.Server)
	sess := NewSession(c, s)
	s.ApplySync(syncFromExtraJSON(t, powerSyncFixture))
	if sess.CanManage("!r:example.org", "m.room.join_rules") {
		t.Error("a level-0 user must not be allowed to change room settings")
	}
	if err := sess.SetJoinRule(context.Background(), "!r:example.org", "public"); err == nil {
		t.Error("state write should have been rejected locally")
	}
	if calls != 0 {
		t.Errorf("rejected action reached the server %d times", calls)
	}
}
