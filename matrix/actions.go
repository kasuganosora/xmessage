package matrix

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// Session actions are the only place where the UI can change server state.
// All of them keep the local store in sync optimistically and persist the
// transcript when the change is visible in it.

// decryptEvents runs the E2EE hook outside the store lock. /messages pages
// can contain encrypted events just like /sync timelines.
func (s *Session) decryptEvents(roomID string, evs []Event) []Event {
	if s.crypto == nil {
		return evs
	}
	out := make([]Event, 0, len(evs))
	for _, ev := range evs {
		if ev.Type == "m.room.encrypted" {
			if plain, ok := s.crypto.Decrypt(roomID, ev); ok {
				ev = plain
			} else {
				ev = Event{
					Type: "m.room.message", EventID: ev.EventID, Sender: ev.Sender,
					OriginServerTS: ev.OriginServerTS,
					Content:        map[string]any{"msgtype": "m.notice", "body": "[加密消息无法解密]"},
				}
			}
		}
		out = append(out, ev)
	}
	return out
}

// LoadHistory fetches one older page and merges it. Returns the number of
// newly added rows; zero means the beginning of available history.
func (s *Session) LoadHistory(ctx context.Context, roomID string) (int, error) {
	if s.Client == nil {
		return 0, fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	from := s.Store.HistoryToken(roomID)
	if from == "" {
		return 0, nil
	}
	page, err := s.Client.Messages(ctx, roomID, from, "", "b", 40)
	if err != nil {
		return 0, err
	}
	// /messages returns newest-first; PrependHistory sorts by timestamp.
	return s.Store.PrependHistory(roomID, s.decryptEvents(roomID, page.Events), page.End), nil
}

// Logout invalidates the server-side token and drops the local transcript.
func (s *Session) Logout(ctx context.Context) error {
	if s.Client == nil {
		return fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	err := s.Client.Logout(ctx)
	s.Store.ClearPersisted()
	return err
}

// CreateRoom makes a room, then persists the DM marker. is_direct on
// /createRoom is not saved by homeservers: only account_data m.direct is.
func (s *Session) CreateRoom(ctx context.Context, name, topic string, direct bool, invite []string, encrypted bool) (string, error) {
	if s.Client == nil {
		return "", fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	roomID, err := s.Client.CreateRoom(ctx, name, topic, direct, invite, encrypted)
	if err != nil {
		return "", err
	}
	s.Store.EnsureRooms([]string{roomID})
	if direct && len(invite) > 0 {
		_ = s.addDirect(ctx, invite[0], roomID)
	}
	return roomID, nil
}

func (s *Session) addDirect(ctx context.Context, userID, roomID string) error {
	current := map[string][]string{}
	if raw, err := s.Client.GetAccountData(ctx, "m.direct"); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &current)
	}
	found := false
	for _, id := range current[userID] {
		if id == roomID {
			found = true
		}
	}
	if !found {
		current[userID] = append(current[userID], roomID)
	}
	return s.Client.PutAccountData(ctx, "m.direct", current)
}

func (s *Session) JoinRoom(ctx context.Context, roomIDOrAlias string) (string, error) {
	if s.Client == nil {
		return "", fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	id, err := s.Client.JoinRoom(ctx, roomIDOrAlias)
	if err == nil {
		s.Store.EnsureRooms([]string{id})
	}
	return id, err
}

func (s *Session) LeaveRoom(ctx context.Context, roomID string) error {
	if s.Client == nil {
		return fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	return s.Client.LeaveRoom(ctx, roomID)
}

func (s *Session) InviteUser(ctx context.Context, roomID, userID string) error {
	if s.Client == nil {
		return fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	return s.Client.InviteUser(ctx, roomID, userID)
}

func (s *Session) KickUser(ctx context.Context, roomID, userID, reason string) error {
	if s.Client == nil {
		return fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	return s.Client.KickUser(ctx, roomID, userID, reason)
}

// RedactEvent removes an event on the server and locally. The /sync echo of
// the redaction will be deduped by its event ID.
func (s *Session) RedactEvent(ctx context.Context, roomID, eventID string) error {
	if s.Client == nil {
		return fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	if _, err := s.Client.Redact(ctx, roomID, eventID, ""); err != nil {
		return err
	}
	s.Store.ApplyLocalRedaction(roomID, eventID)
	return nil
}

// EditEvent sends an edit and updates the local row immediately.
func (s *Session) EditEvent(ctx context.Context, roomID, eventID, body string) error {
	if _, err := s.EditMessage(ctx, roomID, eventID, body); err != nil {
		return err
	}
	s.Store.ApplyLocalEdit(roomID, eventID, body)
	return nil
}

// ReactEvent sends a reaction and updates the local row immediately.
func (s *Session) ReactEvent(ctx context.Context, roomID, eventID, key string) error {
	if _, err := s.SendReaction(ctx, roomID, eventID, key); err != nil {
		return err
	}
	s.Store.ApplyLocalReaction(roomID, eventID, key)
	return nil
}

// SetPinned persists the favourite tag and keeps the local flag optimistic.
func (s *Session) SetPinned(ctx context.Context, roomID string, pinned bool) error {
	prev := s.Store.RoomFlag(roomID, true)
	s.Store.SetRoomFlag(roomID, &pinned, nil)
	if s.Client == nil {
		return nil
	}
	var err error
	if pinned {
		err = s.Client.SetRoomTag(ctx, roomID, "m.favourite", map[string]any{})
	} else {
		err = s.Client.DeleteRoomTag(ctx, roomID, "m.favourite")
	}
	if err != nil {
		s.Store.SetRoomFlag(roomID, &prev, nil)
	}
	return err
}

// SetMuted persists a push rule override and keeps the local flag optimistic.
func (s *Session) SetMuted(ctx context.Context, roomID string, muted bool) error {
	prev := s.Store.RoomFlag(roomID, false)
	s.Store.SetRoomFlag(roomID, nil, &muted)
	if s.Client == nil {
		return nil
	}
	if err := s.Client.SetPushRuleMute(ctx, roomID, muted); err != nil {
		s.Store.SetRoomFlag(roomID, nil, &prev)
		return err
	}
	return nil
}

func (s *Session) SearchMessages(query string) []Message {
	return s.Store.SearchMessages(query, 50)
}

func (s *Session) PublicRooms(ctx context.Context, server, search string, limit int) ([]PublicRoom, error) {
	if s.Client == nil {
		return nil, fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	return s.Client.PublicRooms(ctx, server, search, limit)
}

func (s *Session) Members(ctx context.Context, roomID string) ([]Member, error) {
	if s.Client == nil {
		return nil, fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	members, err := s.Client.JoinedMembers(ctx, roomID)
	if err == nil {
		s.Store.SetMemberCount(roomID, len(members))
	}
	return members, err
}

// Presence is fetched lazily because the /sync filter excludes presence.
func (s *Session) Presence(ctx context.Context, userID string) (string, error) {
	if s.Client == nil {
		return "", fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	return s.Client.GetPresence(ctx, userID)
}

func (s *Session) RenameRoom(ctx context.Context, roomID, name string) error {
	if s.Client == nil {
		return fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	_, err := s.Client.SendState(ctx, roomID, "m.room.name", "", map[string]any{"name": name})
	return err
}

// typing state is throttled: the UI calls SetTyping on every keystroke,
// but the homeserver only needs one refresh every few seconds.
var typingThrottle = struct {
	sync.Mutex
	last map[string]time.Time
}{last: map[string]time.Time{}}

func (s *Session) NotifyTyping(ctx context.Context, roomID string) {
	if s.Client == nil {
		return
	}
	typingThrottle.Lock()
	if time.Since(typingThrottle.last[roomID]) < 4*time.Second {
		typingThrottle.Unlock()
		return
	}
	typingThrottle.last[roomID] = time.Now()
	typingThrottle.Unlock()
	_ = s.Client.SetTyping(ctx, roomID, true, 10000)
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
			_ = s.Client.SetTyping(context.Background(), roomID, false, 0)
		}
	}()
}
