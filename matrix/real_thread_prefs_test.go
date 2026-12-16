package matrix

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestRealThreadNotifications checks MSC3773 thread unread counts, the
// thread-scoped read receipt and MSC4306 subscription preferences against a
// real homeserver. Environment-gated like the other real tests.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN_A=<token-a> MATRIX_TEST_TOKEN_B=<token-b> \
//	go test -tags goolm ./matrix -run TestRealThreadNotifications -v
func TestRealThreadNotifications(t *testing.T) {
	server := os.Getenv("MATRIX_TEST_HOMESERVER")
	tokenA := os.Getenv("MATRIX_TEST_TOKEN_A")
	if tokenA == "" {
		tokenA = os.Getenv("MATRIX_TEST_TOKEN")
	}
	tokenB := os.Getenv("MATRIX_TEST_TOKEN_B")
	if server == "" || tokenA == "" || tokenB == "" {
		t.Skip("set MATRIX_TEST_HOMESERVER, MATRIX_TEST_TOKEN_A and MATRIX_TEST_TOKEN_B to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	a := loginReal(t, ctx, server, tokenA, "", "")
	b := loginReal(t, ctx, server, tokenB, "", "")

	var created struct {
		RoomID string `json:"room_id"`
	}
	if err := doRateLimited(t, ctx, a, http.MethodPost, apiPrefix+"/createRoom",
		map[string]any{"name": fmt.Sprintf("thread-unread-%d", time.Now().UnixNano()%100000000),
			"preset": "public_chat"}, &created); err != nil || created.RoomID == "" {
		t.Fatalf("create room: %v / %+v", err, created)
	}
	room := created.RoomID
	if _, err := b.JoinRoom(ctx, room); err != nil {
		t.Fatalf("second user join: %v", err)
	}
	root, err := a.SendEvent(ctx, room, "m.room.message",
		map[string]any{"msgtype": "m.text", "body": "thread root"}, "root-"+fmt.Sprint(time.Now().UnixNano()))
	if err != nil || root == "" {
		t.Fatalf("send root: %v / %q", err, root)
	}

	stA := NewStore()
	stA.SetIdentity(a.UserID, a.Server)
	sA := NewSession(a, stA)
	initial, err := a.Sync(ctx, "")
	if err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	stA.ApplySync(initial)

	// MSC4306 changes push evaluation: when enabled, a thread only produces
	// notification counts for subscribers. Detect the capability up front so
	// the unread-count assertions work on both server configurations.
	subSupported := true
	if _, _, err := sA.ThreadSubscription(ctx, room, root); err != nil {
		t.Logf("thread subscriptions unsupported on this server: %v", err)
		subSupported = false
	} else if err := sA.SubscribeThread(ctx, room, root); err != nil {
		t.Fatalf("subscribe before reply: %v", err)
	}

	stB := NewStore()
	stB.SetIdentity(b.UserID, b.Server)
	sB := NewSession(b, stB)
	reply, err := sB.SendThreadReply(ctx, room, root, "unread thread reply")
	if err != nil || reply == "" {
		t.Fatalf("thread reply: %v / %q", err, reply)
	}

	// The /sync filter asks for unread_thread_notifications; Synapse only
	// emits a thread entry when that flag is present.
	var count int
	for attempt := 0; attempt < 5; attempt++ {
		resp, err := a.Sync(ctx, stA.Since())
		if err != nil {
			t.Fatalf("sync: %v", err)
		}
		joined := resp.Rooms.Join[room]
		count = joined.UnreadThread[root].NotificationCount + joined.UnreadThread[root].HighlightCount
		stA.ApplySync(resp)
		if count > 0 {
			break
		}
	}
	if count == 0 {
		t.Fatalf("server returned no unread_thread_notifications for %s", root)
	}
	if got := stA.ThreadUnreadCount(room, root); got <= 0 {
		t.Fatalf("store badge = %d", got)
	}
	derived := false
	for _, m := range stA.Snapshot().Messages[room] {
		if m.ID == root && m.ThreadUnread > 0 {
			derived = true
		}
	}
	if !derived {
		t.Fatal("snapshot root message has no ThreadUnread")
	}

	if err := sA.MarkThreadRead(ctx, room, root, reply); err != nil {
		t.Fatalf("thread read receipt: %v", err)
	}
	if got := stA.ThreadUnreadCount(room, root); got != 0 {
		t.Fatalf("badge not cleared after read receipt: %d", got)
	}

	if subSupported {
		subscribed, _, err := sA.ThreadSubscription(ctx, room, root)
		if err != nil || !subscribed {
			t.Fatalf("subscription not visible: %v / %v", subscribed, err)
		}
		if err := sA.UnsubscribeThread(ctx, room, root); err != nil {
			t.Fatalf("unsubscribe: %v", err)
		}
		subscribed, _, err = sA.ThreadSubscription(ctx, room, root)
		if err != nil {
			// Synapse answers 404 "Not subscribed"; either shape is fine.
			if subscribed {
				t.Fatal("still subscribed after DELETE")
			}
		} else if subscribed {
			t.Fatal("still subscribed after DELETE")
		}
		if err := sA.SubscribeThread(ctx, room, root); err != nil {
			t.Fatalf("resubscribe: %v", err)
		}
		subscribed, _, err = sA.ThreadSubscription(ctx, room, root)
		if err != nil || !subscribed {
			t.Fatalf("resubscription not visible: %v / %v", subscribed, err)
		}
	}
	t.Logf("thread unread=%d, read receipt verified, subscriptions supported=%v", count, subSupported)
}
