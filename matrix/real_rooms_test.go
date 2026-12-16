package matrix

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestRealRoomGovernance exercises the group-admin endpoints against a real
// homeserver. Environment-gated, like the other real tests; no address,
// token or account name lives in the repository.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN=<token> \
//	go test -tags goolm ./matrix -run TestRealRoomGovernance -v
func TestRealRoomGovernance(t *testing.T) {
	server := os.Getenv("MATRIX_TEST_HOMESERVER")
	token := os.Getenv("MATRIX_TEST_TOKEN")
	if server == "" || token == "" {
		t.Skip("set MATRIX_TEST_HOMESERVER and MATRIX_TEST_TOKEN to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := loginReal(t, ctx, server, token, "", "")
	suffix := fmt.Sprint(time.Now().UnixNano() % 100000000)

	var created struct {
		RoomID string `json:"room_id"`
	}
	if err := doRateLimited(t, ctx, c, http.MethodPost, apiPrefix+"/createRoom",
		map[string]any{"name": "governance-" + suffix, "preset": "public_chat", "visibility": "public"},
		&created); err != nil || created.RoomID == "" {
		t.Fatalf("create public room: %v / %+v", err, created)
	}
	room := created.RoomID
	t.Logf("public room %s", room)

	// Directory reads must work even on servers that do not allow
	// publishing (Synapse requires room_list_publication_rules for that).
	vis, err := c.DirectoryVisibility(ctx, room)
	if err != nil {
		t.Fatalf("directory visibility read: %v", err)
	}
	t.Logf("initial directory visibility: %s", vis)
	if vis != "public" {
		if err := c.SetDirectoryVisibility(ctx, room, "public"); err != nil {
			t.Logf("publishing not allowed by this server: %v", err)
		} else if got, _ := c.DirectoryVisibility(ctx, room); got != "public" {
			t.Fatalf("directory still %q after publishing", got)
		}
	}
	if err := c.SetDirectoryVisibility(ctx, room, "private"); err != nil {
		t.Fatalf("unpublish room: %v", err)
	}
	if vis, _ = c.DirectoryVisibility(ctx, room); vis != "private" {
		t.Fatalf("directory still %q after unpublishing", vis)
	}

	state, err := c.RoomState(ctx, room)
	if err != nil || len(state) == 0 {
		t.Fatalf("full state = %d events / %v", len(state), err)
	}
	hasPower, hasCreate := false, false
	for _, ev := range state {
		switch ev.Type {
		case "m.room.power_levels":
			hasPower = true
		case "m.room.create":
			hasCreate = true
		}
	}
	if !hasPower || !hasCreate {
		t.Fatalf("full state missing power/create: power=%v create=%v", hasPower, hasCreate)
	}

	pl, err := c.RoomPowerLevels(ctx, room)
	if err != nil {
		t.Fatalf("power levels: %v", err)
	}
	st := NewStore()
	st.SetIdentity(c.UserID, c.Server)
	sess := NewSession(c, st)
	st.ApplyRoomState(room, state)
	local, ok := st.RoomByID(room)
	if !ok {
		t.Fatal("room not folded into the store")
	}
	// Newer room versions omit the creator from power_levels.users but still
	// authorize them at 100; the client must not treat them as users_default.
	if got := local.EffectivePower(c.UserID); got < pl.StateDefault {
		t.Fatalf("creator effective power = %d (explicit %d, state_default %d)",
			got, pl.UserLevel(c.UserID), pl.StateDefault)
	}
	if !sess.CanManage(room, "m.room.join_rules") {
		t.Fatal("creator should be allowed to change room settings")
	}
	t.Logf("creator=%s explicit_power=%d effective_power=%d", local.Creator,
		pl.UserLevel(c.UserID), local.EffectivePower(c.UserID))

	// Writes that need state_default power; read the state back from the
	// server rather than trusting the local echo.
	checks := []struct {
		name string
		call func() error
	}{
		{"join_rules", func() error { return c.SetJoinRules(ctx, room, "invite") }},
		{"history_visibility", func() error { return c.SetHistoryVisibility(ctx, room, "shared") }},
		{"guest_access", func() error { return c.SetGuestAccess(ctx, room, "forbidden") }},
		{"room_topic", func() error { return c.SetRoomTopic(ctx, room, "governance probe") }},
	}
	for _, tc := range checks {
		if err := tc.call(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
	joinRaw, err := c.GetRoomState(ctx, room, "m.room.join_rules", "")
	if err != nil || !strings.Contains(string(joinRaw), `"join_rule":"invite"`) {
		t.Fatalf("join rules did not persist: %s / %v", joinRaw, err)
	}
	histRaw, _ := c.GetRoomState(ctx, room, "m.room.history_visibility", "")
	if !strings.Contains(string(histRaw), "shared") {
		t.Fatalf("history visibility did not persist: %s", histRaw)
	}

	// Alias lifecycle: publish -> canonical alias -> resolve -> delete.
	alias := "#gov" + suffix + ":" + strings.SplitN(c.UserID, ":", 2)[1]
	if err := c.SetAlias(ctx, alias, room); err != nil {
		t.Logf("alias publish unavailable: %v", err)
	} else {
		resolved, err := c.ResolveAlias(ctx, alias)
		if err != nil || resolved != room {
			t.Fatalf("resolve alias = %q / %v, want %q", resolved, err, room)
		}
		if err := c.SetCanonicalAlias(ctx, room, alias, nil); err != nil {
			t.Fatalf("canonical alias: %v", err)
		}
		canonical, err := c.GetRoomState(ctx, room, "m.room.canonical_alias", "")
		if err != nil || !strings.Contains(string(canonical), alias) {
			t.Fatalf("canonical alias did not persist: %s / %v", canonical, err)
		}
		if err := c.DeleteAlias(ctx, alias); err != nil {
			t.Fatalf("delete alias: %v", err)
		}
	}

	// Power-level read-modify-write through Session, with its local checks.
	target := "@gov-probe" + suffix + ":" + strings.SplitN(c.UserID, ":", 2)[1]
	if err := sess.SetUserPower(ctx, room, target, 50); err != nil {
		t.Fatalf("set user power: %v", err)
	}
	pl2, err := c.RoomPowerLevels(ctx, room)
	if err != nil || pl2.Users[target] != 50 {
		t.Fatalf("user power did not persist: %+v / %v", pl2.Users, err)
	}
	if err := sess.UpdatePowerThreshold(ctx, room, "invite", 25); err != nil {
		t.Fatalf("set threshold: %v", err)
	}
	pl3, _ := c.RoomPowerLevels(ctx, room)
	if pl3.Invite != 25 {
		t.Fatalf("invite threshold = %d, want 25", pl3.Invite)
	}

	// Ban list is derived from the full state, not from /sync.
	if err := c.BanUser(ctx, room, target, "probe"); err != nil {
		t.Logf("ban unavailable: %v", err)
	} else {
		bans, err := c.RoomBans(ctx, room)
		if err != nil {
			t.Fatalf("room bans: %v", err)
		}
		found := false
		for _, m := range bans {
			if m.UserID == target {
				found = true
			}
		}
		if !found {
			t.Fatalf("banned member missing from state: %+v", bans)
		}
		if err := c.UnbanUser(ctx, room, target); err != nil {
			t.Fatalf("unban: %v", err)
		}
	}

	// LoadRoomSettings folds the authoritative state into the Store.
	r, err := sess.LoadRoomSettings(ctx, room)
	if err != nil {
		t.Fatalf("load room settings: %v", err)
	}
	if r.JoinRule != "invite" || r.HistoryVisibility != "shared" ||
		r.GuestAccess != "forbidden" || r.Power.Invite != 25 {
		t.Fatalf("settings snapshot is stale: %+v", r)
	}

	versions, def, err := c.RoomVersions(ctx)
	if err != nil || len(versions) == 0 || def == "" {
		t.Fatalf("room versions = %v / %q / %v", versions, def, err)
	}
	hierarchy, err := c.RoomHierarchy(ctx, room, 2)
	if err != nil {
		t.Logf("hierarchy unavailable: %v", err)
	} else {
		t.Logf("versions=%d default=%s hierarchy=%d", len(versions), def, len(hierarchy))
	}
}
