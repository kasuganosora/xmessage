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

// TestRealFormattedBody checks the composer Markdown wire shape against a real
// homeserver: format / formatted_body ride on the sent event, survive /sync
// folding, and are also attached to replies, edits and thread replies.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN=<token> \
//	go test -tags goolm ./matrix -run TestRealFormattedBody -v
func TestRealFormattedBody(t *testing.T) {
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
		map[string]any{"name": fmt.Sprintf("formatted-%d", time.Now().UnixNano()%100000000),
			"preset": "public_chat"}, &created); err != nil || created.RoomID == "" {
		t.Fatalf("create room: %v / %+v", err, created)
	}
	room := created.RoomID

	st := NewStore()
	st.SetIdentity(c.UserID, c.Server)
	s := NewSession(c, st)

	src := "**粗** 和 *斜* 和 `代码`\n- 一\n- 二"
	wantBody, wantHTML := MarkdownToMatrix(src)
	if wantHTML == "" {
		t.Fatal("test fixture produced no formatting")
	}
	if err := s.Send(ctx, room, src); err != nil {
		t.Fatalf("send formatted text: %v", err)
	}
	msgs := st.Snapshot().Messages[room]
	if len(msgs) == 0 || !strings.HasPrefix(msgs[len(msgs)-1].ID, "$") {
		t.Fatalf("optimistic row did not resolve: %+v", msgs)
	}
	id := msgs[len(msgs)-1].ID
	ev, err := c.GetEvent(ctx, room, id)
	if err != nil {
		t.Fatalf("read sent event: %v", err)
	}
	if ev.Content["format"] != FormatHTML || ev.Content["body"] != wantBody ||
		ev.Content["formatted_body"] != wantHTML {
		t.Fatalf("sent content = %+v, want body=%q html=%q", ev.Content, wantBody, wantHTML)
	}

	// The /sync echo must carry the same fields into the store (and not
	// duplicate the optimistic row).
	echo, err := c.Sync(ctx, st.Since())
	if err != nil {
		t.Fatalf("echo sync: %v", err)
	}
	st.ApplySync(echo)
	rows := st.Snapshot().Messages[room]
	found := 0
	for _, m := range rows {
		if m.ID == id {
			found++
			if m.Format != FormatHTML || m.Formatted != wantHTML || m.Body != wantBody {
				t.Fatalf("echo row = %+v", m)
			}
		}
	}
	if found != 1 {
		t.Fatalf("echo row count = %d, want 1", found)
	}

	// Reply: formatted_body starts with the Matrix fallback quote, then the
	// composer's own HTML.
	replyID, err := s.SendReply(ctx, room, "**回复**", Message{ID: id, Body: wantBody})
	if err != nil || replyID == "" {
		t.Fatalf("send reply: %v / %q", err, replyID)
	}
	replyEv, err := c.GetEvent(ctx, room, replyID)
	if err != nil {
		t.Fatalf("read reply: %v", err)
	}
	replyHTML, _ := replyEv.Content["formatted_body"].(string)
	if replyEv.Content["format"] != FormatHTML ||
		!strings.HasPrefix(replyHTML, "<blockquote>") ||
		!strings.Contains(replyHTML, "<strong>回复</strong>") {
		t.Fatalf("reply content = %+v", replyEv.Content)
	}

	// Edit: top-level "* " prefix plus m.new_content.formatted_body.
	editID, err := s.EditMessage(ctx, room, id, "*新内容*")
	if err != nil || editID == "" {
		t.Fatalf("send edit: %v / %q", err, editID)
	}
	editEv, err := c.GetEvent(ctx, room, editID)
	if err != nil {
		t.Fatalf("read edit: %v", err)
	}
	nc, _ := editEv.Content["m.new_content"].(map[string]any)
	editHTML, _ := editEv.Content["formatted_body"].(string)
	if editEv.Content["format"] != FormatHTML ||
		!strings.HasPrefix(editHTML, "* ") ||
		nc["format"] != FormatHTML || !strings.Contains(nc["formatted_body"].(string), "<em>新内容</em>") {
		t.Fatalf("edit content = %+v", editEv.Content)
	}

	// Thread reply follows the same pattern as a normal reply.
	threadID, err := s.SendThreadReply(ctx, room, id, "- 话题项")
	if err != nil || threadID == "" {
		t.Fatalf("send thread reply: %v / %q", err, threadID)
	}
	threadEv, err := c.GetEvent(ctx, room, threadID)
	if err != nil {
		t.Fatalf("read thread reply: %v", err)
	}
	threadHTML, _ := threadEv.Content["formatted_body"].(string)
	if threadEv.Content["format"] != FormatHTML || !strings.Contains(threadHTML, "- 话题项") {
		t.Fatalf("thread content = %+v", threadEv.Content)
	}

	// Disabling rich formatting restores the legacy plain-text wire shape.
	s.SetRichFormatting(false)
	if err := s.Send(ctx, room, "**不是粗体**"); err != nil {
		t.Fatalf("send plain text: %v", err)
	}
	plainID := st.Snapshot().Messages[room][len(st.Snapshot().Messages[room])-1].ID
	plainEv, err := c.GetEvent(ctx, room, plainID)
	if err != nil {
		t.Fatalf("read plain event: %v", err)
	}
	if _, ok := plainEv.Content["format"]; ok {
		t.Fatalf("plain event unexpectedly formatted: %+v", plainEv.Content)
	}
	if plainEv.Content["body"] != "**不是粗体**" {
		t.Fatalf("plain body = %+v", plainEv.Content)
	}
	t.Logf("formatted body verified: send, sync echo, reply, edit, thread, disabled")
}
