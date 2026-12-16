package matrix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRoomGovernanceEndpoints(t *testing.T) {
	rec := &apiRecorder{reply: map[string]any{
		"room_id": "!r:example.org", "event_id": "$ev",
		"visibility": "public", "replacement_room": "!new:example.org",
	}}
	c, srv := rec.server(t)
	defer srv.Close()
	ctx := context.Background()
	room := "!r:example.org"
	pl := DefaultPowerLevels()

	cases := []struct {
		name, method, path, body string
		call                     func() error
	}{
		{"state", "GET", "/_matrix/client/v3/rooms/!r:example.org/state", "",
			func() error {
				var raw json.RawMessage
				return c.do(ctx, http.MethodGet, roomPath(room)+"/state", nil, &raw)
			}},
		{"power", "GET", "/_matrix/client/v3/rooms/!r:example.org/state/m.room.power_levels", "",
			func() error { _, err := c.RoomPowerLevels(ctx, room); return err }},
		{"setPower", "PUT", "/_matrix/client/v3/rooms/!r:example.org/state/m.room.power_levels", `"state_default":50`,
			func() error { return c.SetPowerLevels(ctx, room, pl) }},
		{"joinRules", "PUT", "/_matrix/client/v3/rooms/!r:example.org/state/m.room.join_rules", `"join_rule":"public"`,
			func() error { return c.SetJoinRules(ctx, room, "public") }},
		{"history", "PUT", "/_matrix/client/v3/rooms/!r:example.org/state/m.room.history_visibility", `"history_visibility":"shared"`,
			func() error { return c.SetHistoryVisibility(ctx, room, "shared") }},
		{"guest", "PUT", "/_matrix/client/v3/rooms/!r:example.org/state/m.room.guest_access", `"guest_access":"can_join"`,
			func() error { return c.SetGuestAccess(ctx, room, "can_join") }},
		{"canonical", "PUT", "/_matrix/client/v3/rooms/!r:example.org/state/m.room.canonical_alias", `"alias":"#r:example.org"`,
			func() error { return c.SetCanonicalAlias(ctx, room, "#r:example.org", nil) }},
		{"spaceChild", "PUT", "/_matrix/client/v3/rooms/!r:example.org/state/m.space.child/!c:example.org", `"via"`,
			func() error { return c.SetSpaceChild(ctx, room, "!c:example.org", []string{"example.org"}) }},
		{"visibilityGet", "GET", "/_matrix/client/v3/directory/list/room/!r:example.org", "",
			func() error { _, err := c.DirectoryVisibility(ctx, room); return err }},
		{"visibilityPut", "PUT", "/_matrix/client/v3/directory/list/room/!r:example.org", `"visibility":"public"`,
			func() error { return c.SetDirectoryVisibility(ctx, room, "public") }},
		{"aliasGet", "GET", "/_matrix/client/v3/directory/room/%23r:example.org", "",
			func() error { _, err := c.ResolveAlias(ctx, "#r:example.org"); return err }},
		{"aliasPut", "PUT", "/_matrix/client/v3/directory/room/%23r:example.org", `"room_id":"!r:example.org"`,
			func() error { return c.SetAlias(ctx, "#r:example.org", room) }},
		{"aliasDelete", "DELETE", "/_matrix/client/v3/directory/room/%23r:example.org", "",
			func() error { return c.DeleteAlias(ctx, "#r:example.org") }},
		{"hierarchy", "GET", "/_matrix/client/v1/rooms/!r:example.org/hierarchy", "",
			func() error { _, err := c.RoomHierarchy(ctx, room, 2); return err }},
		{"upgrade", "POST", "/_matrix/client/v3/rooms/!r:example.org/upgrade", `"new_version":"10"`,
			func() error { _, err := c.UpgradeRoom(ctx, room, "10"); return err }},
		{"knock", "POST", "/_matrix/client/v3/knock/!r:example.org", "{}",
			func() error { _, err := c.KnockRoom(ctx, room); return err }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); err != nil {
				t.Fatalf("call failed: %v", err)
			}
			method, path, body := rec.last()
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

func TestStateWriteRetriesRateLimit(t *testing.T) {
	var calls int
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if calls <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"errcode":"M_LIMIT_EXCEEDED","retry_after_ms":1}`))
			return
		}
		_, _ = w.Write([]byte(`{"event_id":"$state"}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Token, c.UserID = "token", "@me:example.org"
	id, err := c.SendState(context.Background(), "!r:example.org", "m.room.join_rules", "",
		map[string]any{"join_rule": "public"})
	if err != nil || id != "$state" || calls != 3 {
		t.Fatalf("state write = %q / %v after %d calls", id, err, calls)
	}
	for _, p := range paths {
		if !strings.HasSuffix(p, "/state/m.room.join_rules") {
			t.Errorf("state key changed across retries: %q", p)
		}
	}
}

func TestCreateRoomExBody(t *testing.T) {
	rec := &apiRecorder{reply: map[string]any{"room_id": "!created:example.org"}}
	c, srv := rec.server(t)
	defer srv.Close()
	pl := DefaultPowerLevels()
	pl.Users["@me:example.org"] = 100
	id, err := c.CreateRoomEx(context.Background(), RoomCreateOptions{
		Name: "公开群", Topic: "讨论", Preset: "public_chat", Visibility: "public",
		Space: true, Encrypted: true, Power: &pl, Invite: []string{"@b:example.org"},
	})
	if err != nil || id != "!created:example.org" {
		t.Fatalf("createRoomEx = %q / %v", id, err)
	}
	_, path, body := rec.last()
	if path != "/_matrix/client/v3/createRoom" {
		t.Errorf("path = %q", path)
	}
	for _, want := range []string{`"preset":"public_chat"`, `"visibility":"public"`,
		`"creation_content":{"type":"m.space"}`, `"m.room.encryption"`,
		`"m.room.power_levels"`, `"topic":"讨论"`} {
		if !strings.Contains(body, want) {
			t.Errorf("body %q missing %q", body, want)
		}
	}
}

func TestParsePowerLevelsDefaults(t *testing.T) {
	pl := parsePowerLevels([]byte(`{"users":{"@a:example.org":100}}`))
	if pl.Ban != 50 || pl.Kick != 50 || pl.Invite != 50 ||
		pl.StateDefault != 50 || pl.EventsDefault != 0 || pl.UsersDefault != 0 {
		t.Fatalf("spec defaults were not applied: %+v", pl)
	}
	if pl.UserLevel("@a:example.org") != 100 || pl.UserLevel("@b:example.org") != 0 {
		t.Error("user level resolution is wrong")
	}
	if pl.Can("@b:example.org", "invite") || !pl.Can("@a:example.org", "invite") {
		t.Error("invite threshold is wrong")
	}
	if pl.CanState("@b:example.org", "m.room.name") {
		t.Error("state_default must gate state writes")
	}
	pl.Events["m.room.message"] = 25
	if pl.Can("@b:example.org", "m.room.message") || !pl.CanState("@a:example.org", "m.room.name") {
		t.Error("per-event thresholds are wrong")
	}
	if pl.Needed("state_default") != 50 || pl.Needed("events_default") != 0 ||
		pl.Needed("users_default") != 0 {
		t.Error("threshold lookup does not expose the scalar fields")
	}
}

func TestRoomHierarchyPaging(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rooms":[{"room_id":"!c1:example.org","name":"child"}],"next_batch":"page-2"}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Token, c.UserID = "token", "@me:example.org"
	rooms, err := c.RoomHierarchy(context.Background(), "!space:example.org", 3)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 3 || len(rooms) != 3 {
		t.Fatalf("paging stopped early: calls=%d rooms=%d", calls, len(rooms))
	}
}

func TestRoomBansAndVersions(t *testing.T) {
	state := []map[string]any{
		{"type": "m.room.member", "state_key": "@a:example.org",
			"content": map[string]any{"membership": "ban", "displayname": "A"}},
		{"type": "m.room.member", "state_key": "@b:example.org",
			"content": map[string]any{"membership": "join"}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/_matrix/client/v3/capabilities" {
			_, _ = w.Write([]byte(`{"capabilities":{"m.room_versions":{"default":"10","available":{"10":"stable","11":"stable"}}}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(state)
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Token, c.UserID = "token", "@me:example.org"
	bans, err := c.RoomBans(context.Background(), "!r:example.org")
	if err != nil || len(bans) != 1 || bans[0].UserID != "@a:example.org" || bans[0].DisplayName != "A" {
		t.Fatalf("bans = %+v / %v", bans, err)
	}
	versions, def, err := c.RoomVersions(context.Background())
	if err != nil || def != "10" || len(versions) != 2 || versions[0] != "10" {
		t.Fatalf("versions = %v / %s / %v", versions, def, err)
	}
}
