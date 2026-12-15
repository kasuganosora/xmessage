package matrix

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestRealHomeserverEndToEnd runs the protocol layer against an actual
// homeserver (e.g. a local Synapse). It is skipped unless the environment
// explicitly points at one, so the normal test suite stays hermetic:
//
//	MATRIX_TEST_HOMESERVER=http://127.0.0.1:8008 \
//	MATRIX_TEST_USER=some-user MATRIX_TEST_PASSWORD=some-password \
//	go test ./matrix -run TestRealHomeserver -v
//
// Use a throwaway server/account: the test sends one real message into the
// first joined room.
func TestRealHomeserverEndToEnd(t *testing.T) {
	server := os.Getenv("MATRIX_TEST_HOMESERVER")
	user := os.Getenv("MATRIX_TEST_USER")
	password := os.Getenv("MATRIX_TEST_PASSWORD")
	if server == "" || user == "" || password == "" {
		t.Skip("set MATRIX_TEST_HOMESERVER / MATRIX_TEST_USER / MATRIX_TEST_PASSWORD to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	c, err := NewClient(server, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Login(ctx, user, password); err != nil {
		t.Fatalf("login: %v", err)
	}
	who, err := c.Whoami(ctx)
	if err != nil || who != c.UserID {
		t.Fatalf("whoami = %q / %v", who, err)
	}

	st := NewStore()
	st.SetIdentity(c.UserID, c.Server)
	initial, err := c.Sync(ctx, "")
	if err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	st.ApplySync(initial)
	snap := st.Snapshot()
	if snap.Since == "" || len(snap.Rooms) == 0 {
		t.Fatalf("initial sync produced no usable state: %d rooms, since=%q", len(snap.Rooms), snap.Since)
	}
	t.Logf("rooms=%d account_data=%d", len(snap.Rooms), len(initial.AccountData.Events))
	for _, r := range snap.Rooms {
		t.Logf("  room %s name=%q direct=%v members=%d messages=%d",
			r.ID, r.Name, r.Direct, r.Members, len(snap.Messages[r.ID]))
	}

	// A second poll must be accepted with the same filter and since value.
	next, err := c.Sync(ctx, st.Since())
	if err != nil {
		t.Fatalf("incremental sync: %v", err)
	}
	st.ApplySync(next)

	roomID := snap.Rooms[0].ID
	body := "protocol integration check"
	sess := NewSession(c, st)
	if err := sess.Send(ctx, roomID, body); err != nil {
		t.Fatalf("send: %v", err)
	}
	msgs := st.Snapshot().Messages[roomID]
	last := msgs[len(msgs)-1]
	if last.Body != body || last.Failed || last.Pending {
		t.Fatalf("optimistic row = %+v", last)
	}
	if !strings.HasPrefix(last.ID, "$") {
		t.Errorf("send did not resolve to a server event ID: %q", last.ID)
	}

	// The echo arrives via /sync with unsigned.transaction_id; the client
	// must not duplicate the message.
	echo, err := c.Sync(ctx, st.Since())
	if err != nil {
		t.Fatalf("echo sync: %v", err)
	}
	st.ApplySync(echo)
	count := 0
	for _, m := range st.Snapshot().Messages[roomID] {
		if m.Body == body {
			count++
		}
	}
	if count != 1 {
		t.Errorf("message appears %d times after echo, want 1", count)
	}

	ids, err := c.JoinedRooms(ctx)
	if err != nil || len(ids) == 0 {
		t.Fatalf("joined_rooms = %v / %v", ids, err)
	}
	if err := c.MarkRead(ctx, roomID, last.ID); err != nil {
		t.Errorf("read_markers: %v", err)
	}
	// Synthetic IDs never reach the server (M_UNKNOWN on a real homeserver).
	if err := c.MarkRead(ctx, roomID, "local:txn-fake"); err != nil {
		t.Errorf("read_markers with local echo: %v", err)
	}
}
