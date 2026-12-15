package matrix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"maunium.net/go/mautrix/event"
)

type apiRecorder struct {
	mu   sync.Mutex
	reqs []struct {
		Method, Path, Body string
	}
	reply map[string]any
}

func (r *apiRecorder) server(t *testing.T) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		buf := make([]byte, 4096)
		n, _ := req.Body.Read(buf)
		r.mu.Lock()
		r.reqs = append(r.reqs, struct{ Method, Path, Body string }{
			req.Method, req.URL.RequestURI(), string(buf[:n]),
		})
		r.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		var out any = map[string]any{}
		if r.reply != nil {
			out = r.reply
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.UserID = "@me:example.org"
	c.Token = "token"
	return c, srv
}

func (r *apiRecorder) last() (string, string, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.reqs) == 0 {
		return "", "", ""
	}
	x := r.reqs[len(r.reqs)-1]
	return x.Method, x.Path, x.Body
}

func TestAPIPaginationAndRoomActions(t *testing.T) {
	rec := &apiRecorder{reply: map[string]any{
		"room_id": "!room:example.org", "event_id": "$ev",
		"chunk": []any{}, "start": "t0", "end": "t1",
	}}
	c, srv := rec.server(t)
	defer srv.Close()
	ctx := context.Background()

	page, err := c.Messages(ctx, "!room:example.org", "prev-token", "", "b", 40)
	if err != nil || page.End != "t1" {
		t.Fatalf("messages: %v %+v", err, page)
	}
	if m, p, _ := rec.last(); m != http.MethodGet ||
		!strings.Contains(p, "/rooms/%21room:example.org/messages?") ||
		!strings.Contains(p, "from=prev-token") || !strings.Contains(p, "dir=b") || !strings.Contains(p, "limit=40") {
		t.Fatalf("messages request: %s %s", m, p)
	}

	if _, err := c.CreateRoom(ctx, "name", "topic", true, []string{"@b:example.org"}, true); err != nil {
		t.Fatal(err)
	}
	if m, p, body := rec.last(); m != http.MethodPost || p != apiPrefix+"/createRoom" ||
		!strings.Contains(body, `"is_direct":true`) || !strings.Contains(body, `"algorithm":"m.megolm.v1.aes-sha2"`) {
		t.Fatalf("createRoom: %s %s %s", m, p, body)
	}
	if _, err := c.JoinRoom(ctx, "#alias:example.org"); err != nil {
		t.Fatal(err)
	}
	if m, p, _ := rec.last(); m != http.MethodPost || !strings.Contains(p, "/join/") {
		t.Fatalf("join: %s %s", m, p)
	}
	for name, fn := range map[string]func() error{
		"leave":  func() error { return c.LeaveRoom(ctx, "!r:example.org") },
		"invite": func() error { return c.InviteUser(ctx, "!r:example.org", "@b:example.org") },
		"kick":   func() error { return c.KickUser(ctx, "!r:example.org", "@b:example.org", "bye") },
		"typing": func() error { return c.SetTyping(ctx, "!r:example.org", true, 5000) },
	} {
		if err := fn(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := c.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if m, p, body := rec.last(); m != http.MethodPost || p != apiPrefix+"/logout" || body != "{}" {
		t.Fatalf("logout: %s %s %s", m, p, body)
	}
	if _, err := c.Redact(ctx, "!r:example.org", "$ev", "spam"); err != nil {
		t.Fatal(err)
	}
	if m, p, _ := rec.last(); m != http.MethodPut || !strings.Contains(p, "/redact/") {
		t.Fatalf("redact: %s %s", m, p)
	}
}

func TestAPIAccountDataAndDirectory(t *testing.T) {
	rec := &apiRecorder{reply: map[string]any{
		"global":   map[string]any{"override": []any{}},
		"chunk":    []any{map[string]any{"room_id": "!pub:example.org"}},
		"joined":   map[string]any{"@b:example.org": map[string]any{"display_name": "B"}},
		"presence": "online",
		"flows":    []any{map[string]any{"type": "m.login.password"}, map[string]any{"type": "m.login.sso"}},
	}}
	c, srv := rec.server(t)
	defer srv.Close()
	ctx := context.Background()

	if err := c.PutAccountData(ctx, "m.direct", map[string]any{"@b:example.org": []string{"!r:example.org"}}); err != nil {
		t.Fatal(err)
	}
	if m, p, _ := rec.last(); m != http.MethodPut || !strings.Contains(p, "/account_data/m.direct") {
		t.Fatalf("put account data: %s %s", m, p)
	}
	if err := c.SetRoomTag(ctx, "!r:example.org", "m.favourite", nil); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteRoomTag(ctx, "!r:example.org", "m.favourite"); err != nil {
		t.Fatal(err)
	}
	if m, p, _ := rec.last(); m != http.MethodDelete || !strings.Contains(p, "/tags/m.favourite") {
		t.Fatalf("delete tag: %s %s", m, p)
	}
	if err := c.SetPushRuleMute(ctx, "!r:example.org", true); err != nil {
		t.Fatal(err)
	}
	if m, p, body := rec.last(); m != http.MethodPut || p != apiPrefix+"/pushrules/" ||
		!strings.Contains(body, "dont_notify") || !strings.Contains(body, "mute.!r:example.org") {
		t.Fatalf("mute rule: %s %s %s", m, p, body)
	}
	if rooms, err := c.PublicRooms(ctx, "example.org", "chat", 10); err != nil || len(rooms) != 1 || rooms[0].ID != "!pub:example.org" {
		t.Fatalf("publicRooms: %v %+v", err, rooms)
	}
	if _, p, body := rec.last(); !strings.Contains(p, "server=example.org") || !strings.Contains(body, "generic_search_term") {
		t.Fatalf("publicRooms request: %s %s", p, body)
	}
	if members, err := c.JoinedMembers(ctx, "!r:example.org"); err != nil || len(members) != 1 || members[0].DisplayName != "B" {
		t.Fatalf("joined_members: %v %+v", err, members)
	}
	if state, err := c.GetPresence(ctx, "@b:example.org"); err != nil || state != "online" {
		t.Fatalf("presence: %v %q", err, state)
	}
	if flows, err := c.LoginFlows(ctx); err != nil || len(flows) != 2 {
		t.Fatalf("login flows: %v %+v", err, flows)
	}
	if users, err := c.SearchUsers(ctx, "bob", 5); err != nil {
		t.Fatal(err)
	} else if len(users) != 0 {
		t.Fatalf("unexpected users: %+v", users)
	}
	if _, err := c.SendState(ctx, "!r:example.org", "m.room.name", "", map[string]any{"name": "n"}); err != nil {
		t.Fatal(err)
	}
	if m, p, _ := rec.last(); m != http.MethodPut || !strings.Contains(p, "/state/m.room.name") {
		t.Fatalf("state: %s %s", m, p)
	}
	if _, err := c.Messages(ctx, "!r:example.org", "", "", "x", 10); err == nil {
		t.Fatal("invalid direction must be rejected")
	}
}

func TestRelationContents(t *testing.T) {
	to := Message{ID: "$orig", Sender: "@b:example.org", Body: "first\nsecond"}
	reply := ReplyContent("ok", to)
	rel := ParseRelation(reply)
	if rel.Type != relInReplyTo || rel.EventID != "$orig" {
		t.Fatalf("reply relation: %+v", rel)
	}
	if body, _ := reply["body"].(string); !strings.Contains(body, "> ") || !strings.Contains(body, "ok") {
		t.Fatalf("reply fallback: %q", body)
	}
	edit := EditContent("new", "$orig")
	if rel := ParseRelation(edit); rel.Type != relReplace || rel.EventID != "$orig" {
		t.Fatalf("edit relation: %+v", rel)
	}
	if nc, _ := edit["m.new_content"].(map[string]any); nc["body"] != "new" {
		t.Fatalf("new_content: %+v", nc)
	}
	reaction := ReactionContent("👍", "$orig")
	if rel := ParseRelation(reaction); rel.Type != relAnnotation || rel.Key != "👍" {
		t.Fatalf("reaction relation: %+v", rel)
	}
	if ParseRelation(map[string]any{}) != (Relation{}) {
		t.Fatal("empty content must not produce a relation")
	}
	if _, err := (&Session{}).SendReaction(context.Background(), "!r:example.org", "local:1", "👍"); err == nil {
		t.Fatal("local echo must not be reacted to")
	}
	_ = event.EventReaction
}
