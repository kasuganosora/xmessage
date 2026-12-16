package matrix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type sendCapture struct {
	mu   sync.Mutex
	body []map[string]any
}

func (sc *sendCapture) last() map[string]any {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if len(sc.body) == 0 {
		return nil
	}
	return sc.body[len(sc.body)-1]
}

func formattedSession(t *testing.T) (*Session, *sendCapture) {
	t.Helper()
	sc := &sendCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.Method == http.MethodPut && strings.Contains(req.URL.Path, "/send/") {
			var content map[string]any
			_ = json.NewDecoder(req.Body).Decode(&content)
			sc.mu.Lock()
			sc.body = append(sc.body, content)
			sc.mu.Unlock()
			_, _ = w.Write([]byte(`{"event_id":"$sent"}`))
			return
		}
		if strings.Contains(req.URL.Path, "/relations/") {
			_, _ = w.Write([]byte(`{"chunk":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := NewStore()
	return NewSession(c, st), sc
}

func TestSessionSendWritesFormattedBody(t *testing.T) {
	s, sc := formattedSession(t)
	if err := s.Send(context.Background(), "!r:example.org", "**粗** 和 `代码`"); err != nil {
		t.Fatal(err)
	}
	got := sc.last()
	if got["body"] != "粗 和 代码" || got["format"] != FormatHTML {
		t.Fatalf("body/format = %v / %v", got["body"], got["format"])
	}
	html, _ := got["formatted_body"].(string)
	if !strings.Contains(html, "<strong>粗</strong>") || !strings.Contains(html, "<code>代码</code>") {
		t.Fatalf("formatted_body = %q", html)
	}
}

func TestSessionPlainTextAndDisabledFormatting(t *testing.T) {
	s, sc := formattedSession(t)
	if err := s.Send(context.Background(), "!r:example.org", "纯文本"); err != nil {
		t.Fatal(err)
	}
	if got := sc.last(); got["format"] != nil || got["formatted_body"] != nil {
		t.Fatalf("plain text must not carry format: %+v", got)
	}
	s.SetRichFormatting(false)
	if err := s.Send(context.Background(), "!r:example.org", "**原样**"); err != nil {
		t.Fatal(err)
	}
	if got := sc.last(); got["body"] != "**原样**" || got["format"] != nil {
		t.Fatalf("disabled formatting changed the body: %+v", got)
	}
}

func TestSessionReplyEditThreadCarryFormattedBody(t *testing.T) {
	s, sc := formattedSession(t)
	ctx := context.Background()
	room := "!r:example.org"
	to := Message{ID: "$orig", Sender: "@a:example.org", Body: "原文"}
	if _, err := s.SendReply(ctx, room, "**回复**", to); err != nil {
		t.Fatal(err)
	}
	got := sc.last()
	html, _ := got["formatted_body"].(string)
	if got["format"] != FormatHTML || !strings.Contains(html, "<blockquote>") || !strings.Contains(html, "<strong>回复</strong>") {
		t.Fatalf("reply content = %+v", got)
	}
	if body, _ := got["body"].(string); !strings.Contains(body, "> <@a:example.org>") || !strings.Contains(body, "回复") {
		t.Fatalf("reply fallback = %q", body)
	}

	if _, err := s.EditMessage(ctx, room, "$orig", "*编辑*"); err != nil {
		t.Fatal(err)
	}
	got = sc.last()
	nc, _ := got["m.new_content"].(map[string]any)
	if nc == nil || nc["format"] != FormatHTML || nc["body"] != "编辑" {
		t.Fatalf("edit new_content = %+v", nc)
	}
	if html, _ := got["formatted_body"].(string); !strings.Contains(html, "<em>编辑</em>") {
		t.Fatalf("edit fallback html = %q", html)
	}

	if _, err := s.SendThreadReply(ctx, room, "$root", "**话题**"); err != nil {
		t.Fatal(err)
	}
	got = sc.last()
	html, _ = got["formatted_body"].(string)
	if !strings.Contains(html, "<blockquote>") || !strings.Contains(html, "<strong>话题</strong>") {
		t.Fatalf("thread formatted_body = %q", html)
	}
}
