package matrix

import (
	"sort"
	"strings"
	"time"
)

// richEventAction recognises events that modify an existing row. Returning
// nil means the event is a normal timeline row. Both /sync folding and
// /messages pagination use this so history and live traffic agree.
func richEventAction(ev Event) func([]Message) bool {
	if ev.Type == "m.room.redaction" {
		target := ev.Redacts
		if target == "" {
			target = ev.Unsigned.Redacts
		}
		if target == "" {
			target, _ = ev.Content["redacts"].(string)
		}
		if target != "" {
			reason, _ := ev.Content["reason"].(string)
			if reason == "" && ev.Unsigned.RedactedBecause != nil {
				reason, _ = ev.Unsigned.RedactedBecause.Content["reason"].(string)
			}
			return func(ms []Message) bool { return redactMessages(ms, target, reason) }
		}
		return nil
	}
	rel := ParseRelation(ev.Content)
	if rel.EventID == "" {
		return nil
	}
	switch {
	case ev.Type == "m.reaction" && rel.Type == relAnnotation && rel.Key != "":
		return func(ms []Message) bool { return addReaction(ms, rel.EventID, rel.Key) }
	case ev.Type == "m.room.message" && rel.Type == relReplace:
		nc, ok := ev.Content["m.new_content"].(map[string]any)
		if !ok {
			return nil
		}
		body, _ := nc["body"].(string)
		if body == "" {
			return nil
		}
		format, _ := nc["format"].(string)
		formatted, _ := nc["formatted_body"].(string)
		return func(ms []Message) bool {
			return editMessage(ms, rel.EventID, body, format, formatted)
		}
	}
	return nil
}

func redactMessages(ms []Message, target, reason string) bool {
	for i := range ms {
		if ms[i].ID != target {
			continue
		}
		ms[i].Redacted = true
		ms[i].Body = "[消息已撤回]"
		if reason != "" {
			ms[i].RedactReason = reason
			ms[i].Body += " · " + reason
		}
		ms[i].Attachment = nil
		ms[i].Reactions = nil
		ms[i].Formatted = ""
		return true
	}
	return false
}

func addReaction(ms []Message, target, key string) bool {
	for i := range ms {
		if ms[i].ID != target {
			continue
		}
		if ms[i].Reactions == nil {
			ms[i].Reactions = map[string]int{}
		}
		ms[i].Reactions[key]++
		return true
	}
	return false
}

func editMessage(ms []Message, target, body, format, formatted string) bool {
	for i := range ms {
		if ms[i].ID != target {
			continue
		}
		if ms[i].Body != body {
			ms[i].Edits = append(ms[i].Edits, ms[i].Body)
		}
		ms[i].Body = body
		ms[i].Edited = true
		ms[i].Format = format
		ms[i].Formatted = formatted
		return true
	}
	return false
}

// applyRichEventLocked must run with s.mu held. It dedupes the relation event
// itself; the caller (ApplySync / PrependHistory) is responsible for notify.
func (s *Store) applyRichEventLocked(roomID, evID string, action func([]Message) bool) {
	if evID != "" && s.seen[evID] {
		return
	}
	if !action(s.messages[roomID]) {
		// The target may arrive later via history pagination; do not mark the
		// relation as seen so it can be replayed once the row exists.
		return
	}
	if evID != "" {
		s.seen[evID] = true
	}
}

// SetHistoryToken records the next pagination cursor. An empty token means
// the beginning of the room's locally available timeline was reached.
func (s *Store) SetHistoryToken(roomID, token string) {
	s.mu.Lock()
	if token == "" {
		delete(s.history, roomID)
	} else {
		s.history[roomID] = token
	}
	s.mu.Unlock()
	s.notify()
}

func (s *Store) HistoryToken(roomID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.history[roomID]
}

// PrependHistory merges one backward /messages page into the transcript.
// Events must already be decrypted by the caller: the decryptor hook may do
// work that must not run under the store lock.
func (s *Store) PrependHistory(roomID string, evs []Event, endToken string) int {
	s.mu.Lock()
	names := s.namesFor(roomID)
	older := make([]Message, 0, len(evs))
	var actions []struct {
		id     string
		action func([]Message) bool
	}
	for _, ev := range evs {
		if action := richEventAction(ev); action != nil {
			actions = append(actions, struct {
				id     string
				action func([]Message) bool
			}{ev.EventID, action})
			continue
		}
		msg, ok := eventMessage(ev, names, s.userID)
		if !ok {
			continue
		}
		msg.RoomID = roomID
		if rel := ParseRelation(ev.Content); rel.Type == relInReplyTo {
			msg.ReplyTo = rel.EventID
		}
		msg.Format, _ = ev.Content["format"].(string)
		msg.Formatted, _ = ev.Content["formatted_body"].(string)
		older = append(older, msg)
	}
	cur := s.messages[roomID]
	added := 0
	if len(older) > 0 {
		curIDs := make(map[string]bool, len(cur))
		for _, m := range cur {
			if m.ID != "" {
				curIDs[m.ID] = true
			}
		}
		merged := make([]Message, 0, len(older)+len(cur))
		merged = append(merged, older...)
		merged = append(merged, cur...)
		// /messages returns newest-first for dir=b; sort by timestamp but keep
		// insertion order for equal timestamps (Matrix ms resolution is coarse).
		sort.SliceStable(merged, func(i, j int) bool { return merged[i].TS < merged[j].TS })
		seen := make(map[string]bool, len(merged))
		out := merged[:0]
		for _, m := range merged {
			key := m.ID
			if key == "" {
				key = roomID + "\x00" + m.TxnID
			}
			if key != "" && seen[key] {
				continue
			}
			if key != "" {
				seen[key] = true
				if !curIDs[key] {
					s.seen[key] = true
					added++
				}
			}
			out = append(out, m)
		}
		s.messages[roomID] = out
		for _, a := range actions {
			s.applyRichEventLocked(roomID, a.id, a.action)
		}
		if len(out) > maxMessagesPerRoom {
			s.messages[roomID] = append([]Message(nil), out[len(out)-maxMessagesPerRoom:]...)
		}
	}
	if endToken == "" {
		delete(s.history, roomID)
	} else {
		s.history[roomID] = endToken
	}
	s.mu.Unlock()
	s.notify()
	return added
}

// FindMessage looks up a single row across the local transcript.
func (s *Store) FindMessage(roomID, eventID string) (Message, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, m := range s.messages[roomID] {
		if m.ID == eventID {
			return m, true
		}
	}
	return Message{}, false
}

// ThreadMessages returns the root row followed by every locally known reply,
// in timestamp order. It is a detached read: /relations pages can be merged
// by the UI without ever putting thread replies into the main transcript.
func (s *Store) ThreadMessages(roomID, rootID string) []Message {
	st := s.Snapshot()
	rows := st.Messages[roomID]
	out := make([]Message, 0, 8)
	for _, m := range rows {
		if m.ID == rootID || m.ThreadRoot == rootID {
			out = append(out, m)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].TS < out[j].TS })
	return out
}

// LastThreadEvent returns the event ID and body the next thread reply should
// point at via m.in_reply_to. When there is no reply yet that is the root.
func (s *Store) LastThreadEvent(roomID, rootID string) (string, string) {
	ms := s.ThreadMessages(roomID, rootID)
	if len(ms) == 0 {
		return rootID, ""
	}
	last := ms[len(ms)-1]
	if last.ID == "" {
		last.ID = rootID
	}
	return last.ID, last.Body
}

// MessageFromEvent converts one already-decrypted event using the room's
// display names. Unlike appendEvent it does not mutate the store, so callers
// can render /relations or /context results in a side pane.
func (s *Store) MessageFromEvent(roomID string, ev Event) (Message, bool) {
	s.mu.RLock()
	names := cloneNames(s.names[roomID])
	self := s.userID
	s.mu.RUnlock()
	m, ok := eventMessage(ev, names, self)
	if !ok {
		return m, false
	}
	m.RoomID = roomID
	if rel := ParseRelation(ev.Content); rel.Type == relInReplyTo {
		m.ReplyTo = rel.EventID
	}
	m.Format, _ = ev.Content["format"].(string)
	m.Formatted, _ = ev.Content["formatted_body"].(string)
	return m, true
}

// MergeThreadMessages unions two sets of thread rows by event ID, keeping
// the locally known row when both have it (it carries receipts, edits and
// reactions folded by /sync), and sorts the result by timestamp.
func MergeThreadMessages(local, remote []Message) []Message {
	seen := make(map[string]bool, len(local)+len(remote))
	out := make([]Message, 0, len(local)+len(remote))
	for _, m := range local {
		if m.ID != "" {
			if seen[m.ID] {
				continue
			}
			seen[m.ID] = true
		}
		out = append(out, m)
	}
	for _, m := range remote {
		if m.ID != "" {
			if seen[m.ID] {
				continue
			}
			seen[m.ID] = true
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].TS < out[j].TS })
	return out
}

// SearchMessages is a local full-text search over the retained transcript.
// Results are ordered newest first and capped so a broad query cannot stall
// the render thread.
func (s *Store) SearchMessages(query string, limit int) []Message {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	candidates, restricted := map[messageKey]bool{}, false
	if s.SearchIndexEnabled() {
		if keys, ok := s.candidateKeys(q); ok && keys != nil {
			candidates, restricted = keys, true
		}
	}
	s.mu.RLock()
	var hits []Message
	for roomID, ms := range s.messages {
		for _, m := range ms {
			if restricted {
				key := messageKey{roomID: roomID, event: m.ID}
				if key.event == "" {
					key.event = m.TxnID
				}
				if !candidates[key] {
					continue
				}
			}
			if strings.Contains(strings.ToLower(m.Body), q) ||
				(m.Attachment != nil && strings.Contains(strings.ToLower(m.Attachment.Filename), q)) {
				hits = append(hits, m)
			}
		}
	}
	s.mu.RUnlock()
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].TS > hits[j].TS })
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// Restore replaces the in-memory state with a persisted snapshot. It is
// called before the sync loop starts, so no notification is needed.
func (s *Store) Restore(st PersistedState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.userID, s.server, s.since = st.UserID, st.Server, st.Since
	s.rooms = append([]Room(nil), st.Rooms...)
	s.messages = make(map[string][]Message, len(st.Messages))
	for id, rows := range st.Messages {
		s.messages[id] = append([]Message(nil), rows...)
		for _, m := range rows {
			if m.ID != "" {
				s.seen[m.ID] = true
			}
		}
	}
	s.history = make(map[string]string, len(st.History))
	for k, v := range st.History {
		s.history[k] = v
	}
	s.directRooms = make(map[string]bool)
	for i := range s.rooms {
		if s.rooms[i].Direct {
			s.directRooms[s.rooms[i].ID] = true
		}
		// Snapshots written by older builds have no governance state. A
		// zero PowerLevels would make the UI think every user is an admin
		// until the next full /sync, so start from the spec defaults.
		if s.rooms[i].Power.Users == nil && s.rooms[i].Power.Events == nil {
			s.rooms[i].Power = DefaultPowerLevels()
		}
	}
	// Receipts are ephemeral EDUs and are not persisted; /sync will refill
	// them for rooms that change.
	s.receipts = make(map[string]map[string]string)
}

// ApplyLocal* mirror a successful write immediately, so the UI does not
// have to wait for the /sync echo (which may take a long poll).
func (s *Store) ApplyLocalRedaction(roomID, eventID string) {
	s.mu.Lock()
	redactMessages(s.messages[roomID], eventID, "")
	s.mu.Unlock()
	s.notify()
	s.MaybePersist(false)
}

func (s *Store) ApplyLocalEdit(roomID, eventID, body string) {
	s.mu.Lock()
	editMessage(s.messages[roomID], eventID, body, "", "")
	s.mu.Unlock()
	s.notify()
	s.MaybePersist(false)
}

func (s *Store) ApplyLocalReaction(roomID, eventID, key string) {
	s.mu.Lock()
	addReaction(s.messages[roomID], eventID, key)
	s.mu.Unlock()
	s.notify()
	s.MaybePersist(false)
}

// SetMemberCount replaces the /sync-derived estimate with the exact
// /joined_members count.
func (s *Store) SetMemberCount(roomID string, n int) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		s.rooms[i].Members = n
	}
	s.mu.Unlock()
	s.notify()
}

// RoomByID returns a detached copy of one room row for action handlers.
func (s *Store) RoomByID(roomID string) (Room, bool) {
	st := s.Snapshot()
	for _, r := range st.Rooms {
		if r.ID == roomID {
			return r, true
		}
	}
	return Room{}, false
}

// SetRoomPinnedEvents is the optimistic half of pin/unpin. The /sync echo
// of m.room.pinned_events will set the same list again.
func (s *Store) SetRoomPinnedEvents(roomID string, ids []string) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		s.rooms[i].PinnedEvents = append([]string(nil), ids...)
	}
	s.mu.Unlock()
	s.notify()
	s.MaybePersist(false)
}

// ApplyRoomState folds a full /rooms/{id}/state response into the room. The
// settings screen needs authoritative governance state; an incremental
// /sync only carries the state events that changed in that window.
func (s *Store) ApplyRoomState(roomID string, evs []Event) {
	if roomID == "" || len(evs) == 0 {
		return
	}
	s.mu.Lock()
	r := s.room(roomID)
	names := s.namesFor(roomID)
	for _, ev := range evs {
		s.applyStateEvent(r, names, ev)
	}
	r.DisplayName = cloneNames(names)
	s.mu.Unlock()
	s.notify()
	s.MaybePersist(false)
}

func (s *Store) SetRoomPublished(roomID string, published bool) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		s.rooms[i].Published = published
	}
	s.mu.Unlock()
	s.notify()
}

// SetRoomAllowedSpaces mirrors a join_rules write locally so the settings
// sheet shows the new allowlist before the /sync echo arrives.
func (s *Store) SetRoomAllowedSpaces(roomID string, ids []string) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		s.rooms[i].AllowedSpaces = append([]string(nil), ids...)
	}
	s.mu.Unlock()
	s.notify()
	s.MaybePersist(false)
}

func (s *Store) SetRoomJoinRule(roomID, rule string) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		s.rooms[i].JoinRule = rule
	}
	s.mu.Unlock()
	s.notify()
}

// SetRoomSpaceLinks mirrors a batch of m.space.child / m.space.parent
// writes so the hierarchy sheet re-renders without waiting for /sync.
func (s *Store) SetRoomSpaceLinks(roomID string, children, parents []string) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		s.rooms[i].SpaceChildren = append([]string(nil), children...)
		s.rooms[i].SpaceParents = append([]string(nil), parents...)
	}
	s.mu.Unlock()
	s.notify()
	s.MaybePersist(false)
}

func (s *Store) SetRoomPower(roomID string, pl PowerLevels) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		s.rooms[i].Power = pl.clone()
	}
	s.mu.Unlock()
	s.notify()
	s.MaybePersist(false)
}

// DropRoom removes a rejected invitation (or a forgotten room) locally.
// The /sync leave section does the same for a normal leave.
func (s *Store) DropRoom(roomID string) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		s.rooms = append(s.rooms[:i], s.rooms[i+1:]...)
	}
	delete(s.messages, roomID)
	delete(s.names, roomID)
	delete(s.members, roomID)
	delete(s.directRooms, roomID)
	delete(s.receipts, roomID)
	delete(s.history, roomID)
	s.mu.Unlock()
	s.notify()
	s.MaybePersist(false)
}

// SetInvited flips a room between invite and joined state locally, so an
// accepted invitation can be composed immediately instead of waiting for
// the next /sync.
func (s *Store) SetInvited(roomID string, invited bool) {
	s.mu.Lock()
	if i := s.roomIndex(roomID); i >= 0 {
		s.rooms[i].Invited = invited
	}
	s.mu.Unlock()
	s.notify()
}

// RoomFlag reads the local pinned (which=true) or muted (which=false) flag.
func (s *Store) RoomFlag(roomID string, pinned bool) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	i := s.roomIndex(roomID)
	if i < 0 {
		return false
	}
	if pinned {
		return s.rooms[i].Pinned
	}
	return s.rooms[i].Muted
}

func (s *Store) ClearPersisted() {
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	s.mu.RLock()
	p := s.persister
	s.mu.RUnlock()
	if p != nil {
		_ = p.Remove()
	}
}

func (s *Store) SetPersister(p *Persister) {
	s.mu.Lock()
	s.persister = p
	s.mu.Unlock()
}

// MaybePersist writes the transcript at most once every few seconds. A
// detached snapshot is taken before any file IO so the sync loop never
// holds the store lock while writing to disk.
func (s *Store) MaybePersist(force bool) {
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	if !force && time.Since(s.lastPersist) < 2*time.Second {
		return
	}
	s.mu.RLock()
	p := s.persister
	s.mu.RUnlock()
	if p == nil {
		return
	}
	snap := s.Snapshot()
	_ = p.Save(PersistedState{
		UserID: snap.UserID, Server: snap.Server, Since: snap.Since,
		Rooms: snap.Rooms, Messages: snap.Messages, History: snap.History,
	})
	s.lastPersist = time.Now()
}
