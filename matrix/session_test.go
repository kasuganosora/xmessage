package matrix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestSnapshotRoomsAreDetached(t *testing.T) {
	s := NewStore()
	var resp SyncResponse
	if err := json.Unmarshal([]byte(`{
		"next_batch":"s1",
		"rooms":{"join":{"!r:example.org":{
			"state":{"events":[
				{"type":"m.room.member","state_key":"@a:example.org","content":{"membership":"join","displayname":"阿林"}}
			]},
			"ephemeral":{"events":[{"type":"m.typing","content":{"user_ids":["@a:example.org"]}}]}
		}}}
	}`), &resp); err != nil {
		t.Fatal(err)
	}
	s.SetIdentity("@me:example.org", "https://example.org")
	s.ApplySync(&resp)

	st := s.Snapshot()
	if len(st.Rooms) != 1 {
		t.Fatalf("rooms = %+v", st.Rooms)
	}
	if st.Rooms[0].DisplayName["@a:example.org"] != "阿林" || len(st.Rooms[0].Typing) != 1 {
		t.Fatalf("fixture not applied: %+v", st.Rooms[0])
	}
	// Mutating the snapshot must not leak into the store's live state.
	st.Rooms[0].DisplayName["@a:example.org"] = "篡改"
	st.Rooms[0].Typing[0] = "篡改"
	after := s.Snapshot()
	if after.Rooms[0].DisplayName["@a:example.org"] != "阿林" {
		t.Error("DisplayName is shared with the live store")
	}
	if after.Rooms[0].Typing[0] != "阿林" {
		t.Error("Typing is shared with the live store")
	}
}

func TestEnsureRoomsKeepsExistingMetadata(t *testing.T) {
	s := NewStore()
	s.EnsureRooms([]string{"!a:example.org"})
	s.SetRoomMeta("!a:example.org", true, 2)
	s.EnsureRooms([]string{"!a:example.org", "", "!b:example.org"})
	st := s.Snapshot()
	if len(st.Rooms) != 2 {
		t.Fatalf("rooms = %+v", st.Rooms)
	}
	for _, r := range st.Rooms {
		if r.ID == "!a:example.org" && (!r.Direct || r.Members != 2) {
			t.Errorf("existing room metadata was overwritten: %+v", r)
		}
	}
	s.EnsureRooms([]string{"!a:example.org", "!b:example.org"})
	if len(s.Snapshot().Rooms) != 2 {
		t.Error("EnsureRooms is not idempotent")
	}
}

func TestSessionFallsBackToJoinedRooms(t *testing.T) {
	var mu sync.Mutex
	syncCalls := 0
	joinedCalled := make(chan struct{}, 1)
	secondSync := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case apiPrefix + "/sync":
			mu.Lock()
			syncCalls++
			n := syncCalls
			mu.Unlock()
			if n > 1 {
				// The loop only gets here after EnsureRooms has completed.
				select {
				case secondSync <- struct{}{}:
				default:
				}
				<-r.Context().Done()
				return
			}
			_, _ = w.Write([]byte(`{"next_batch":"s1","rooms":{}}`))
		case apiPrefix + "/joined_rooms":
			select {
			case joinedCalled <- struct{}{}:
			default:
			}
			_, _ = w.Write([]byte(`{"joined_rooms":["!a:example.org","!b:example.org"]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		NewSession(c, store).Run(ctx)
		close(done)
	}()
	select {
	case <-joinedCalled:
	case <-time.After(3 * time.Second):
		cancel()
		<-done
		t.Fatal("joined_rooms was never requested for an empty initial sync")
	}
	select {
	case <-secondSync:
	case <-time.After(3 * time.Second):
		t.Error("sync loop did not resume after joined_rooms")
	}
	cancel()
	<-done

	st := store.Snapshot()
	if len(st.Rooms) != 2 {
		t.Fatalf("room list should be populated by joined_rooms: %+v", st.Rooms)
	}
	if st.Connected != true || st.Since != "s1" {
		t.Errorf("session state = %+v", st)
	}
	mu.Lock()
	n := syncCalls
	mu.Unlock()
	if n > 3 {
		t.Errorf("sync loop spun %d times", n)
	}
}

func TestSessionSkipsJoinedRoomsWhenSyncHasRooms(t *testing.T) {
	var mu sync.Mutex
	joinedCalls, syncCalls := 0, 0
	secondSync := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case apiPrefix + "/sync":
			mu.Lock()
			syncCalls++
			n := syncCalls
			mu.Unlock()
			if n > 1 {
				select {
				case secondSync <- struct{}{}:
				default:
				}
				<-r.Context().Done()
				return
			}
			_, _ = w.Write([]byte(`{"next_batch":"s1","rooms":{"join":{"!r:example.org":{}}}}`))
		case apiPrefix + "/joined_rooms":
			mu.Lock()
			joinedCalls++
			mu.Unlock()
			_, _ = w.Write([]byte(`{"joined_rooms":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		NewSession(c, NewStore()).Run(ctx)
		close(done)
	}()
	select {
	case <-secondSync:
	case <-time.After(3 * time.Second):
		t.Error("sync loop did not run a second poll")
	}
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if joinedCalls != 0 {
		t.Errorf("joined_rooms should not be called when /sync returns rooms: %d", joinedCalls)
	}
}
