package matrix

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// Second wave of session actions. UI code never talks to Client directly:
// everything that changes server state goes through here and keeps Store
// optimistic in step.

func (s *Session) requireClient() error {
	if s.Client == nil {
		return fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	return nil
}

// AcceptInvite joins an invited room. /join is the spec's way of accepting;
// processing the invite state otherwise leaves the room in /sync's invite
// section forever.
func (s *Session) AcceptInvite(ctx context.Context, roomID string) (string, error) {
	if err := s.requireClient(); err != nil {
		return "", err
	}
	id, err := s.Client.JoinRoom(ctx, roomID)
	if err != nil {
		return "", err
	}
	s.Store.EnsureRooms([]string{id})
	s.Store.SetInvited(id, false)
	return id, nil
}

// RejectInvite leaves and forgets, so the server stops re-sending the invite.
func (s *Session) RejectInvite(ctx context.Context, roomID string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	if err := s.Client.LeaveRoom(ctx, roomID); err != nil {
		return err
	}
	_ = s.Client.ForgetRoom(ctx, roomID)
	s.Store.DropRoom(roomID)
	return nil
}

func (s *Session) ForgetRoom(ctx context.Context, roomID string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	err := s.Client.ForgetRoom(ctx, roomID)
	s.Store.DropRoom(roomID)
	return err
}

func (s *Session) BanUser(ctx context.Context, roomID, userID, reason string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.BanUser(ctx, roomID, userID, reason)
}

func (s *Session) UnbanUser(ctx context.Context, roomID, userID string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.UnbanUser(ctx, roomID, userID)
}

func (s *Session) ReportEvent(ctx context.Context, roomID, eventID, reason string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.ReportEvent(ctx, roomID, eventID, reason, -100)
}

func (s *Session) SearchUsers(ctx context.Context, term string, limit int) ([]Member, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	return s.Client.SearchUsers(ctx, term, limit)
}

func (s *Session) UserProfile(ctx context.Context, userID string) (string, string, error) {
	if err := s.requireClient(); err != nil {
		return "", "", err
	}
	return s.Client.Profile(ctx, userID)
}

func (s *Session) RoomTags(ctx context.Context, roomID string) (map[string]map[string]any, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	return s.Client.RoomTags(ctx, roomID)
}

func (s *Session) SetDisplayName(ctx context.Context, name string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.SetDisplayName(ctx, s.Client.UserID, name)
}

func (s *Session) SetAvatarURL(ctx context.Context, uri string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.SetAvatarURL(ctx, s.Client.UserID, uri)
}

func (s *Session) SetPresence(ctx context.Context, presence, status string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.SetPresence(ctx, s.Client.UserID, presence, status)
}

func (s *Session) SetRoomTopic(ctx context.Context, roomID, topic string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.SetRoomTopic(ctx, roomID, topic)
}

func (s *Session) SetRoomAvatar(ctx context.Context, roomID, uri string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.SetRoomAvatar(ctx, roomID, uri)
}

func (s *Session) EnableEncryption(ctx context.Context, roomID string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.EnableEncryption(ctx, roomID)
}

func (s *Session) PublicRoomsPaged(ctx context.Context, server, search, since string, limit int) (*PublicRoomsPage, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	return s.Client.PublicRoomsPaged(ctx, server, search, since, limit)
}

// SearchMessagesServer is the server-side full-text search facade. It does
// not merge results into the Store: the UI jumps to a hit through /context.
func (s *Session) SearchMessagesServer(ctx context.Context, q SearchQuery) (*SearchResult, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	return s.Client.SearchMessagesServer(ctx, q)
}

// PublicRoomsFiltered is the directory filter panel's Session facade.
func (s *Session) PublicRoomsFiltered(ctx context.Context, q DirectoryQuery) (*PublicRoomsPage, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	return s.Client.PublicRoomsFiltered(ctx, q)
}

// JumpToEvent loads the timeline around a search hit and merges it into the
// local transcript. Returns the anchor event ID so the UI can scroll to it.
func (s *Session) JumpToEvent(ctx context.Context, roomID, eventID string) (string, error) {
	if err := s.requireClient(); err != nil {
		return "", err
	}
	page, err := s.Client.Context(ctx, roomID, eventID, 30)
	if err != nil {
		return "", err
	}
	evs := make([]Event, 0, len(page.EventsBefore)+1+len(page.EventsAfter))
	evs = append(evs, page.EventsBefore...)
	evs = append(evs, page.Event)
	evs = append(evs, page.EventsAfter...)
	// Keep the existing pagination cursor: /context is a jump, not a page
	// of older history.
	s.Store.PrependHistory(roomID, s.decryptEvents(roomID, evs), s.Store.HistoryToken(roomID))
	anchor := page.Event.EventID
	if anchor == "" {
		anchor = eventID
	}
	return anchor, nil
}

// EditHistory returns the message bodies from the original version to the
// newest edit. /relations is an unstable endpoint on some servers, so an
// unsupported response degrades to the locally known versions.
func (s *Session) EditHistory(ctx context.Context, roomID, eventID string) ([]string, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	out := []string{}
	if m, ok := s.Store.FindMessage(roomID, eventID); ok {
		for _, body := range m.Edits {
			if body != "" {
				out = append(out, body)
			}
		}
		if m.Body != "" && !m.Redacted {
			out = append(out, m.Body)
		}
	}
	if len(out) == 0 {
		orig, err := s.Client.GetEvent(ctx, roomID, eventID)
		if err != nil {
			return nil, err
		}
		if body := orig.stringField("body"); body != "" {
			out = append(out, body)
		}
	}
	page, err := s.Client.Relations(ctx, roomID, eventID, "m.replace", "", "", "f", 50)
	if err != nil {
		return out, nil
	}
	edits := append([]Event(nil), page.Chunk...)
	sort.SliceStable(edits, func(i, j int) bool {
		return edits[i].OriginServerTS < edits[j].OriginServerTS
	})
	for _, ev := range edits {
		nc, _ := ev.Content["m.new_content"].(map[string]any)
		body, _ := nc["body"].(string)
		if body != "" && (len(out) == 0 || body != out[len(out)-1]) {
			out = append(out, body)
		}
	}
	return out, nil
}

// TogglePin adds or removes an event from m.room.pinned_events. The API is
// read-modify-write, so the room state is always fetched first.
func (s *Session) TogglePin(ctx context.Context, roomID, eventID string) (bool, error) {
	if err := s.requireClient(); err != nil {
		return false, err
	}
	if eventID == "" || strings.HasPrefix(eventID, "local:") {
		return false, fmt.Errorf("该消息尚未同步到服务器，无法置顶")
	}
	ids, err := s.Client.RoomPinnedEvents(ctx, roomID)
	if err != nil {
		return false, err
	}
	pinned := false
	out := make([]string, 0, len(ids)+1)
	for _, id := range ids {
		if id == eventID {
			pinned = true
			continue
		}
		out = append(out, id)
	}
	if !pinned {
		out = append(out, eventID)
	}
	if err := s.Client.SetPinnedEvents(ctx, roomID, out); err != nil {
		return pinned, err
	}
	s.Store.SetRoomPinnedEvents(roomID, out)
	return !pinned, nil
}

// PinnedMessages resolves the room's pinned list to renderable rows, using
// /event for pins that are outside the retained transcript.
func (s *Session) PinnedMessages(ctx context.Context, roomID string) ([]Message, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	ids, err := s.Client.RoomPinnedEvents(ctx, roomID)
	if err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(ids))
	for _, id := range ids {
		if m, ok := s.Store.FindMessage(roomID, id); ok {
			out = append(out, m)
			continue
		}
		ev, err := s.Client.GetEvent(ctx, roomID, id)
		if err != nil {
			out = append(out, Message{ID: id, RoomID: roomID, Body: "[消息不可见]", Pinned: true})
			continue
		}
		m := Message{ID: id, RoomID: roomID, TS: ev.OriginServerTS,
			Sender: ev.Sender, SenderName: SenderLabel(ev.Sender, nil), Pinned: true}
		m.Body = ev.stringField("body")
		if m.Body == "" {
			m.Body = "[消息不可见]"
		}
		out = append(out, m)
	}
	return out, nil
}
