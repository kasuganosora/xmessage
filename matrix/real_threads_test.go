package matrix

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestRealThreads verifies the m.thread wire shape against a real
// homeserver. Environment-gated like the other real tests: no address, token
// or account name is stored in the repository.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN=<token> \
//	go test -tags goolm ./matrix -run TestRealThreads -v
func TestRealThreads(t *testing.T) {
	server, token := os.Getenv("MATRIX_TEST_HOMESERVER"), os.Getenv("MATRIX_TEST_TOKEN")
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
		map[string]any{"name": fmt.Sprintf("thread-%d", time.Now().UnixNano()%100000000),
			"preset": "public_chat"}, &created); err != nil || created.RoomID == "" {
		t.Fatalf("create room: %v / %+v", err, created)
	}
	room := created.RoomID

	st := NewStore()
	st.SetIdentity(c.UserID, c.Server)
	s := NewSession(c, st)
	root, err := c.SendEvent(ctx, room, "m.room.message",
		map[string]any{"msgtype": "m.text", "body": "thread root"}, "root-"+fmt.Sprint(time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("send root: %v", err)
	}

	first, err := s.SendThreadReply(ctx, room, root, "first reply")
	if err != nil {
		t.Fatalf("first thread reply: %v", err)
	}
	t.Logf("root=%s first=%s", root, first)

	// Synapse 1.167 serves /relations only on the stable v1 prefix.
	page, err := c.Relations(ctx, room, root, ThreadRelationType, "", "", "f", 20)
	if err != nil {
		t.Fatalf("read thread relations: %v", err)
	}
	if len(page.Chunk) != 1 || page.Chunk[0].EventID != first {
		t.Fatalf("thread relations = %d events / %+v", len(page.Chunk), page.Chunk)
	}
	m, ok := st.MessageFromEvent(room, page.Chunk[0])
	if !ok || m.ThreadRoot != root || m.Body != "first reply" {
		t.Fatalf("converted reply = %+v / %v", m, ok)
	}

	// Folding the reply into the store makes the next reply point at it via
	// the inner m.in_reply_to, rather than at the root again.
	st.PrependHistory(room, page.Chunk, "")
	second, err := s.SendThreadReply(ctx, room, root, "second reply")
	if err != nil {
		t.Fatalf("second thread reply: %v", err)
	}
	ev, err := c.GetEvent(ctx, room, second)
	if err != nil {
		t.Fatalf("read second event: %v", err)
	}
	rel, _ := ev.Content["m.relates_to"].(map[string]any)
	in, _ := rel["m.in_reply_to"].(map[string]any)
	if rel["rel_type"] != "m.thread" || rel["event_id"] != root || in["event_id"] != first {
		t.Fatalf("second relation = %+v", rel)
	}
	if rel["is_falling_back"] != true {
		t.Fatalf("fallback marker missing: %+v", rel)
	}

	replies, err := s.ThreadReplies(ctx, room, root, 20)
	if err != nil {
		t.Fatalf("ThreadReplies: %v", err)
	}
	if len(replies) != 2 {
		t.Fatalf("replies = %d: %+v", len(replies), replies)
	}
	for _, r := range replies {
		if r.ThreadRoot != root || (r.Body != "first reply" && r.Body != "second reply") {
			t.Fatalf("reply fallback not stripped: %+v", r)
		}
	}
	t.Logf("thread verified: %d replies", len(replies))
}
