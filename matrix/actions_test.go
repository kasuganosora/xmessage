package matrix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSessionLoadHistory(t *testing.T) {
	rec := &apiRecorder{reply: map[string]any{
		"chunk": []any{
			map[string]any{"type": "m.room.message", "event_id": "$old", "sender": "@b:example.org",
				"origin_server_ts": 1000, "content": map[string]any{"msgtype": "m.text", "body": "older"}},
		},
		"start": "t0", "end": "t1",
	}}
	c, srv := rec.server(t)
	defer srv.Close()
	st := NewStore()
	s := NewSession(c, st)
	st.SetHistoryToken("!r:example.org", "prev-batch")
	n, err := s.LoadHistory(context.Background(), "!r:example.org")
	if err != nil || n != 1 {
		t.Fatalf("load history: %v added=%d", err, n)
	}
	if m, p, _ := rec.last(); m != http.MethodGet || !strings.Contains(p, "from=prev-batch") || !strings.Contains(p, "dir=b") {
		t.Fatalf("messages request: %s %s", m, p)
	}
	rows := st.Snapshot().Messages["!r:example.org"]
	if len(rows) != 1 || rows[0].Body != "older" {
		t.Fatalf("history rows: %+v", rows)
	}
	if st.HistoryToken("!r:example.org") != "t1" {
		t.Fatal("pagination token not advanced")
	}
	st.SetHistoryToken("!r:example.org", "")
	if n, err := s.LoadHistory(context.Background(), "!r:example.org"); err != nil || n != 0 {
		t.Fatalf("exhausted history: %v %d", err, n)
	}
}

func TestSessionActionsPersistFlagsAndRollback(t *testing.T) {
	var failMute bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if failMute && req.Method == http.MethodPut && req.URL.Path == apiPrefix+"/pushrules/" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"errcode":"M_UNKNOWN","error":"boom"}`))
			return
		}
		_, _ = w.Write([]byte(`{"global":{"override":[]}}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.UserID, c.Token = "@me:example.org", "token"
	st := NewStore()
	st.EnsureRooms([]string{"!r:example.org"})
	s := NewSession(c, st)
	ctx := context.Background()
	if err := s.SetPinned(ctx, "!r:example.org", true); err != nil {
		t.Fatal(err)
	}
	if !st.RoomFlag("!r:example.org", true) {
		t.Fatal("pin not applied locally")
	}
	if err := s.SetMuted(ctx, "!r:example.org", true); err != nil {
		t.Fatal(err)
	}
	failMute = true
	if err := s.SetMuted(ctx, "!r:example.org", false); err == nil {
		t.Fatal("server failure must surface")
	}
	if !st.RoomFlag("!r:example.org", false) {
		t.Fatal("optimistic mute must roll back to its previous value")
	}
}

func TestSessionLogoutDropsTranscript(t *testing.T) {
	rec := &apiRecorder{}
	c, srv := rec.server(t)
	defer srv.Close()
	st := NewStore()
	p := &Persister{path: t.TempDir() + "/history.json"}
	st.SetPersister(p)
	st.MaybePersist(true)
	s := NewSession(c, st)
	if err := s.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m, path, _ := rec.last(); m != http.MethodPost || path != apiPrefix+"/logout" {
		t.Fatalf("logout request: %s %s", m, path)
	}
	if _, err := p.Load(); err == nil {
		t.Fatal("logout must remove the local transcript")
	}
}

func TestCreateRoomWritesDirectAccountData(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		b, _ := json.Marshal(body)
		bodies = append(bodies, req.URL.Path+" "+string(b))
		switch {
		case req.URL.Path == apiPrefix+"/createRoom":
			_, _ = w.Write([]byte(`{"room_id":"!new:example.org"}`))
		case req.Method == "GET" && strings.HasSuffix(req.URL.Path, "/account_data/m.direct"):
			_, _ = w.Write([]byte(`{"@b:example.org":["!old:example.org"]}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.UserID, c.Token = "@me:example.org", "token"
	s := NewSession(c, NewStore())
	id, err := s.CreateRoom(context.Background(), "dm", "", true, []string{"@b:example.org"}, true)
	if err != nil || id != "!new:example.org" {
		t.Fatalf("create room: %v %q", err, id)
	}
	joined := false
	for _, b := range bodies {
		if strings.Contains(b, "/account_data/m.direct") && strings.Contains(b, "!old:example.org") &&
			strings.Contains(b, "!new:example.org") {
			joined = true
		}
	}
	if !joined {
		t.Fatalf("m.direct was not merged: %v", bodies)
	}
}
