package matrix

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestRealRestrictedJoinRule checks the allowed-space list and the space
// hierarchy write path against a real homeserver. Environment-gated.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN=<token> \
//	go test -tags goolm ./matrix -run TestRealRestrictedJoinRule -v
func TestRealRestrictedJoinRule(t *testing.T) {
	server, token := os.Getenv("MATRIX_TEST_HOMESERVER"), os.Getenv("MATRIX_TEST_TOKEN")
	if server == "" || token == "" {
		t.Skip("set MATRIX_TEST_HOMESERVER and MATRIX_TEST_TOKEN to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := loginReal(t, ctx, server, token, "", "")
	st := NewStore()
	st.SetIdentity(c.UserID, c.Server)
	s := NewSession(c, st)
	suffix := fmt.Sprint(time.Now().UnixNano() % 100000000)

	var space, room string
	for _, spec := range []struct {
		name  string
		body  map[string]any
		outID *string
	}{
		{"space-" + suffix, map[string]any{
			"name": "space-" + suffix, "preset": "public_chat",
			"room_version": "10", "creation_content": map[string]any{"type": "m.space"},
		}, &space},
		{"room-" + suffix, map[string]any{
			"name": "room-" + suffix, "preset": "public_chat", "room_version": "10",
		}, &room},
	} {
		var created struct {
			RoomID string `json:"room_id"`
		}
		if err := doRateLimited(t, ctx, c, http.MethodPost, apiPrefix+"/createRoom", spec.body, &created); err != nil {
			t.Fatalf("create %s: %v", spec.name, err)
		}
		*spec.outID = created.RoomID
	}
	t.Logf("space=%s room=%s", space, room)
	// WriteRoomState checks local power levels, so fold the authoritative
	// state into the store before issuing state writes.
	for _, id := range []string{space, room} {
		evs, err := c.RoomState(ctx, id)
		if err != nil {
			t.Fatalf("read state of %s: %v", id, err)
		}
		st.ApplyRoomState(id, evs)
	}

	// A restricted join rule needs at least one allowed space.
	if err := s.SetJoinRuleAllowed(ctx, room, "restricted", []string{space}); err != nil {
		t.Fatalf("restricted join rule: %v", err)
	}
	rule, ids, err := s.JoinRules(ctx, room)
	if err != nil || rule != "restricted" || len(ids) != 1 || ids[0] != space {
		t.Fatalf("join rules = %q %v / %v", rule, ids, err)
	}

	// The space hierarchy write path also uses state events with a via list.
	if err := s.SetSpaceChild(ctx, space, room, viaServersForTest(room)); err != nil {
		t.Fatalf("set space child: %v", err)
	}
	if err := s.SetSpaceParent(ctx, room, space, viaServersForTest(space)); err != nil {
		t.Fatalf("set space parent: %v", err)
	}
	children, err := c.RoomHierarchy(ctx, space, 3)
	if err != nil {
		t.Fatalf("hierarchy: %v", err)
	}
	found := false
	for _, r := range children {
		if r.RoomID == room {
			found = true
		}
	}
	if !found {
		t.Fatalf("child room missing from hierarchy: %+v", children)
	}

	// Removing the last allowed space must fall back to a valid rule.
	if err := s.SetJoinRuleAllowed(ctx, room, "invite", nil); err != nil {
		t.Fatalf("reset join rule: %v", err)
	}
	rule, ids, err = s.JoinRules(ctx, room)
	if err != nil || rule != "invite" || len(ids) != 0 {
		t.Fatalf("join rules after reset = %q %v / %v", rule, ids, err)
	}
	t.Log("restricted allowlist and hierarchy writes verified")
}

func viaServersForTest(roomID string) []string {
	i := len(roomID) - 1
	for i >= 0 && roomID[i] != ':' {
		i--
	}
	if i < 0 || i == len(roomID)-1 {
		return nil
	}
	return []string{roomID[i+1:]}
}
