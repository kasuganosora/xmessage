package matrix

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var timeNowMS = func() int64 { return time.Now().UnixMilli() }

const maxMessagesPerRoom = 300

// Store owns the client's observable state. Sync goroutines write and the UI
// reads once per frame; every accessor takes the lock and returns copies.
// Changed is a level-triggered, non-blocking notification so a burst of sync
// events cannot fill a channel or block the network loop.
type Store struct {
	mu        sync.RWMutex
	userID    string
	server    string
	since     string
	rooms     []Room // display order: pinned first, then most recent activity
	messages  map[string][]Message
	names     map[string]map[string]string
	seen      map[string]bool // event IDs already appended
	connected bool
	lastErr   string
	changed   chan struct{}
}

func NewStore() *Store {
	return &Store{
		messages: make(map[string][]Message),
		names:    make(map[string]map[string]string),
		seen:     make(map[string]bool),
		changed:  make(chan struct{}, 1),
	}
}

func (s *Store) Changed() <-chan struct{} { return s.changed }

func (s *Store) notify() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

func (s *Store) SetIdentity(userID, server string) {
	s.mu.Lock()
	s.userID, s.server = userID, server
	s.mu.Unlock()
	s.notify()
}

func (s *Store) SetConnected(on bool, errText string) {
	s.mu.Lock()
	s.connected, s.lastErr = on, errText
	s.mu.Unlock()
	s.notify()
}

func (s *Store) Since() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.since
}

// Snapshot returns a fully detached view for one frame of rendering.
func (s *Store) Snapshot() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := State{
		UserID: s.userID, Server: s.server, Connected: s.connected,
		LastError: s.lastErr, Since: s.since,
		Rooms:    make([]Room, len(s.rooms)),
		Messages: make(map[string][]Message, len(s.messages)),
	}
	for i, r := range s.rooms {
		// Clone before assigning: Room carries a slice and a map, so a plain
		// copy would still alias the live store behind the snapshot.
		r.Typing = append([]string(nil), r.Typing...)
		r.DisplayName = cloneNames(r.DisplayName)
		out.Rooms[i] = r
	}
	for id, ms := range s.messages {
		out.Messages[id] = append([]Message(nil), ms...)
	}
	return out
}

func cloneNames(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (s *Store) roomIndex(id string) int {
	for i := range s.rooms {
		if s.rooms[i].ID == id {
			return i
		}
	}
	return -1
}

func (s *Store) room(id string) *Room {
	if i := s.roomIndex(id); i >= 0 {
		return &s.rooms[i]
	}
	s.rooms = append(s.rooms, Room{ID: id, Name: fallbackRoomName(id), DisplayName: map[string]string{}})
	return &s.rooms[len(s.rooms)-1]
}

func fallbackRoomName(id string) string {
	if i := strings.IndexByte(id, ':'); i > 0 {
		return id[:i]
	}
	return id
}

// EnsureRooms creates placeholder rows for rooms reported by /joined_rooms
// that have not appeared in /sync yet. It never overwrites existing metadata.
func (s *Store) EnsureRooms(ids []string) {
	if len(ids) == 0 {
		return
	}
	s.mu.Lock()
	added := false
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || s.roomIndex(id) >= 0 {
			continue
		}
		s.room(id)
		added = true
	}
	if added {
		s.sortRooms()
	}
	s.mu.Unlock()
	if added {
		s.notify()
	}
}

func (s *Store) namesFor(id string) map[string]string {
	if s.names[id] == nil {
		s.names[id] = make(map[string]string)
	}
	return s.names[id]
}

// sortRooms pins favourites to the top and orders the rest by last activity.
func (s *Store) sortRooms() {
	sort.SliceStable(s.rooms, func(i, j int) bool {
		if s.rooms[i].Pinned != s.rooms[j].Pinned {
			return s.rooms[i].Pinned
		}
		return s.rooms[i].LastTS > s.rooms[j].LastTS
	})
}

// ApplySync folds one /sync response into the store. It is deliberately a
// pure state transition (no HTTP, no UI), which makes room naming, message
// ordering and unread accounting testable with httptest-free fixtures.
func (s *Store) ApplySync(resp *SyncResponse) {
	if resp == nil {
		return
	}
	s.mu.Lock()
	if resp.NextBatch != "" {
		s.since = resp.NextBatch
	}
	for id, joined := range resp.Rooms.Join {
		r := s.room(id)
		names := s.namesFor(id)
		for _, ev := range joined.State.Events {
			s.applyStateEvent(r, names, ev)
		}
		for _, ev := range joined.Timeline.Events {
			// A homeserver echoes our own send with unsigned.transaction_id.
			// Drop the optimistic row instead of showing the message twice.
			if txn := ev.Unsigned.TransactionID; txn != "" {
				s.ackSyncLocked(id, txn)
				if ev.EventID != "" {
					s.seen[ev.EventID] = true
				}
				continue
			}
			// State events can also arrive on the timeline; they still update
			// the room metadata and may produce a system message.
			if ev.StateKey != nil {
				s.applyStateEvent(r, names, ev)
			}
			s.appendEvent(id, r, names, ev)
		}
		r.Unread = joined.Unread.NotificationCount
		r.Highlight = joined.Unread.HighlightCount
		r.Typing = typingUsers(joined.Ephemeral.Events, names)
		if r.Name == "" || r.Name == fallbackRoomName(id) {
			if n := derivedRoomName(id, names, s.userID); n != "" {
				r.Name = n
			}
		}
		r.DisplayName = cloneNames(names)
	}
	for id, invite := range resp.Rooms.Invite {
		r := s.room(id)
		r.Name = fallbackRoomName(id)
		for _, ev := range invite.State.Events {
			if ev.Type == "m.room.name" {
				if n := ev.stringField("name"); n != "" {
					r.Name = n
				}
			}
		}
		if r.LastBody == "" {
			r.LastBody = "邀请你加入该房间"
		}
	}
	for id := range resp.Rooms.Leave {
		if i := s.roomIndex(id); i >= 0 {
			s.rooms = append(s.rooms[:i], s.rooms[i+1:]...)
			delete(s.messages, id)
			delete(s.names, id)
		}
	}
	s.sortRooms()
	s.mu.Unlock()
	s.notify()
}

func (s *Store) applyStateEvent(r *Room, names map[string]string, ev Event) {
	switch ev.Type {
	case "m.room.name":
		if v := ev.stringField("name"); v != "" {
			r.Name = v
		}
	case "m.room.topic":
		r.Topic = ev.stringField("topic")
	case "m.room.avatar":
		r.Avatar = ev.stringField("url")
	case "m.room.encryption":
		r.Encrypted = true
	case "m.room.member":
		user := ""
		if ev.StateKey != nil {
			user = *ev.StateKey
		}
		if user == "" {
			return
		}
		switch ev.stringField("membership") {
		case "join", "invite":
			if v := ev.stringField("displayname"); v != "" {
				names[user] = v
			}
			if r.Members == 0 {
				r.Members = 1
			}
			if r.Direct && r.Avatar == "" {
				r.Avatar = ev.stringField("avatar_url")
			}
		}
	}
}

// appendEvent converts one timeline event into a Message and updates the
// room's preview fields. Unknown event types are skipped, not rendered as
// blank bubbles.
func (s *Store) appendEvent(id string, r *Room, names map[string]string, ev Event) {
	msg, ok := eventMessage(ev, names, s.userID)
	if !ok {
		return
	}
	msg.RoomID = id
	key := msg.ID
	if key == "" {
		key = id + "\x00" + msg.TxnID
	}
	if key != "" && s.seen[key] {
		return
	}
	if key != "" {
		s.seen[key] = true
	}
	s.messages[id] = append(s.messages[id], msg)
	if len(s.messages[id]) > maxMessagesPerRoom {
		s.messages[id] = append([]Message(nil), s.messages[id][len(s.messages[id])-maxMessagesPerRoom:]...)
	}
	if msg.TS >= r.LastTS {
		r.LastTS = msg.TS
		r.LastBody = msg.Body
		r.LastSender = msg.SenderName
	}
}

func eventMessage(ev Event, names map[string]string, self string) (Message, bool) {
	m := Message{
		ID: ev.EventID, Sender: ev.Sender, TS: ev.OriginServerTS,
		Kind: ev.Type, Mine: self != "" && ev.Sender == self,
		SenderName: SenderLabel(ev.Sender, names),
	}
	switch ev.Type {
	case "m.room.message", "m.sticker":
		m.Body = ev.stringField("body")
		if m.Body == "" && ev.Type == "m.sticker" {
			m.Body = "[贴纸]"
		}
		if msgtype := ev.stringField("msgtype"); msgtype != "" {
			m.Kind = msgtype
			switch msgtype {
			case "m.image":
				m.Body = "[图片] " + m.Body
			case "m.file":
				m.Body = "[文件] " + m.Body
			case "m.audio", "m.video":
				m.Body = "[媒体] " + m.Body
			}
		}
	case "m.room.encrypted":
		m.Body = "[端到端加密消息，当前客户端不解密]"
	case "m.room.member":
		who := SenderLabel(ev.Sender, names)
		switch ev.stringField("membership") {
		case "join":
			m.Body = who + " 加入了房间"
		case "leave":
			m.Body = who + " 离开了房间"
		case "invite":
			m.Body = who + " 发出了邀请"
		default:
			return m, false
		}
	case "m.room.name":
		m.Body = SenderLabel(ev.Sender, names) + " 将房间名改为 " + ev.stringField("name")
	case "m.room.topic":
		m.Body = SenderLabel(ev.Sender, names) + " 更新了房间主题"
	default:
		return m, false
	}
	if strings.TrimSpace(m.Body) == "" {
		return m, false
	}
	return m, true
}

func typingUsers(events []json.RawMessage, names map[string]string) []string {
	for _, raw := range events {
		var ev struct {
			Type    string `json:"type"`
			Content struct {
				UserIDs []string `json:"user_ids"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &ev) != nil || ev.Type != "m.typing" {
			continue
		}
		out := make([]string, 0, len(ev.Content.UserIDs))
		for _, id := range ev.Content.UserIDs {
			out = append(out, SenderLabel(id, names))
		}
		return out
	}
	return nil
}

func derivedRoomName(id string, names map[string]string, self string) string {
	var out []string
	for user, name := range names {
		if user == self {
			continue
		}
		out = append(out, name)
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, ", ")
}

// AddLocal inserts an optimistic message before the network round trip.
func (s *Store) AddLocal(roomID, body, txnID string) Message {
	s.mu.Lock()
	msg := Message{
		ID: "local:" + txnID, TxnID: txnID, RoomID: roomID, Body: body,
		TS: timeNowMS(), Kind: "m.text", Mine: true, Pending: true,
		Sender: s.userID, SenderName: SenderLabel(s.userID, nil),
	}
	s.messages[roomID] = append(s.messages[roomID], msg)
	r := s.room(roomID)
	if msg.TS >= r.LastTS {
		r.LastTS, r.LastBody, r.LastSender = msg.TS, body, "我"
	}
	s.sortRooms()
	s.mu.Unlock()
	s.notify()
	return msg
}

// AddDemoMessage inserts an incoming message from the offline demo partner.
// It goes through appendEvent so ordering, previews and de-duplication match
// a real /sync timeline event.
func (s *Store) AddDemoMessage(roomID, sender, body string) {
	s.mu.Lock()
	r := s.room(roomID)
	names := s.namesFor(roomID)
	ts := timeNowMS()
	s.appendEvent(roomID, r, names, Event{
		Type: "m.room.message", EventID: fmt.Sprintf("$demo-reply-%d", ts),
		Sender: sender, OriginServerTS: ts,
		Content: map[string]any{"msgtype": "m.text", "body": body},
	})
	s.sortRooms()
	s.mu.Unlock()
	s.notify()
}

// ResolveLocal turns the optimistic row into the server's event. The echo
// arriving later via /sync is ignored by matching the transaction ID.
func (s *Store) ResolveLocal(roomID, txnID, eventID string) {
	s.mu.Lock()
	ms := s.messages[roomID]
	for i := range ms {
		if ms[i].TxnID == txnID {
			ms[i].Pending, ms[i].Failed = false, false
			if eventID != "" {
				ms[i].ID = eventID
				s.seen[eventID] = true
			}
		}
	}
	s.mu.Unlock()
	s.notify()
}

func (s *Store) FailLocal(roomID, txnID string) {
	s.mu.Lock()
	ms := s.messages[roomID]
	for i := range ms {
		if ms[i].TxnID == txnID {
			ms[i].Pending, ms[i].Failed = false, true
		}
	}
	s.mu.Unlock()
	s.notify()
}

// AckSync removes a pending echo whose server event arrived on /sync.
func (s *Store) AckSync(roomID, txnID string) {
	s.mu.Lock()
	s.ackSyncLocked(roomID, txnID)
	s.mu.Unlock()
	s.notify()
}

// ackSyncLocked must be called with s.mu held.
func (s *Store) ackSyncLocked(roomID, txnID string) {
	ms := s.messages[roomID]
	out := ms[:0]
	for _, m := range ms {
		if m.Pending && m.TxnID == txnID {
			continue
		}
		out = append(out, m)
	}
	s.messages[roomID] = out
}

func (s *Store) MarkRead(roomID string) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		s.rooms[i].Unread, s.rooms[i].Highlight = 0, 0
	}
	s.mu.Unlock()
	s.notify()
}

// SetRoomMeta fills in facts that /sync does not repeat on every response
// (direct-chat flag from account_data, cached member count, demo fixtures).
func (s *Store) SetRoomMeta(roomID string, direct bool, members int) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		s.rooms[i].Direct = direct
		s.rooms[i].Members = members
	}
	s.mu.Unlock()
	s.notify()
}

func (s *Store) SetRoomFlag(roomID string, pinned, muted *bool) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		if pinned != nil {
			s.rooms[i].Pinned = *pinned
		}
		if muted != nil {
			s.rooms[i].Muted = *muted
		}
	}
	s.sortRooms()
	s.mu.Unlock()
	s.notify()
}

// FilterRooms is the search result for the left-pane input: case-insensitive
// match on name, topic or last message, pinned rooms keep their priority.
func (s *Store) FilterRooms(query string) []Room {
	st := s.Snapshot()
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return st.Rooms
	}
	out := make([]Room, 0, len(st.Rooms))
	for _, r := range st.Rooms {
		if strings.Contains(strings.ToLower(r.Name), q) ||
			strings.Contains(strings.ToLower(r.Topic), q) ||
			strings.Contains(strings.ToLower(r.LastBody), q) ||
			strings.Contains(strings.ToLower(r.ID), q) {
			out = append(out, r)
		}
	}
	return out
}
