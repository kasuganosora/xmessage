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

const (
	maxMessagesPerRoom = 2000
	// seen grows with every event ever folded into the store. Once it gets
	// large it is rebuilt from the retained messages, which is bounded by
	// maxMessagesPerRoom * number of rooms.
	maxSeenEvents = 10000
)

// Store owns the client's observable state. Sync goroutines write and the UI
// reads once per frame; every accessor takes the lock and returns copies.
// Changed is a level-triggered, non-blocking notification so a burst of sync
// events cannot fill a channel or block the network loop.
type Store struct {
	mu          sync.RWMutex
	userID      string
	server      string
	since       string
	rooms       []Room // display order: pinned first, then most recent activity
	messages    map[string][]Message
	names       map[string]map[string]string
	members     map[string]map[string]bool // room ID -> joined user IDs
	directRooms map[string]bool            // account_data m.direct
	// receipts maps room ID -> user ID -> last m.read event ID. It is folded
	// from ephemeral EDUs and applied to messages in Snapshot.
	receipts  map[string]map[string]string
	seen      map[string]bool // event IDs already appended
	connected bool
	lastErr   string
	changed   chan struct{}
	// history holds the next /messages `from` token per room, populated by
	// timeline gaps and refined by each pagination page.
	history     map[string]string
	persister   *Persister
	persistMu   sync.Mutex
	lastPersist time.Time
	// decrypt is installed by the crypto layer. It turns m.room.encrypted
	// into the cleartext event before the normal render path sees it.
	decrypt func(roomID string, ev Event) (Event, bool)
	// threadUnread is room ID -> thread root ID -> notification count, folded
	// from /sync's unread_thread_notifications (MSC3773).
	threadUnread map[string]map[string]int
	// search holds the optional derived full-text index.
	search searchIndex
}

func NewStore() *Store {
	return &Store{
		messages:     make(map[string][]Message),
		names:        make(map[string]map[string]string),
		members:      make(map[string]map[string]bool),
		directRooms:  make(map[string]bool),
		receipts:     make(map[string]map[string]string),
		threadUnread: make(map[string]map[string]int),
		seen:         make(map[string]bool),
		history:      make(map[string]string),
		changed:      make(chan struct{}, 1),
	}
}

func (s *Store) Changed() <-chan struct{} { return s.changed }

// SignalChanged lets components that keep their own state (for example the
// interactive verification flow) ask the UI for a redraw without inventing
// a second notification channel.
func (s *Store) SignalChanged() { s.notify() }

// SetDecryptor installs the E2EE hook. It is called under the store lock, so
// implementations must not call back into Store.
func (s *Store) SetDecryptor(fn func(roomID string, ev Event) (Event, bool)) {
	s.mu.Lock()
	s.decrypt = fn
	s.mu.Unlock()
}

func (s *Store) notify() {
	s.bumpIndexVersion()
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
		History:  make(map[string]string, len(s.history)),
	}
	for k, v := range s.history {
		out.History[k] = v
	}
	pinnedByRoom := make(map[string]map[string]bool, len(s.rooms))
	for i, r := range s.rooms {
		// Clone before assigning: Room carries a slice and a map, so a plain
		// copy would still alias the live store behind the snapshot.
		r.Typing = append([]string(nil), r.Typing...)
		r.PinnedEvents = append([]string(nil), r.PinnedEvents...)
		r.AltAliases = append([]string(nil), r.AltAliases...)
		r.AllowedSpaces = append([]string(nil), r.AllowedSpaces...)
		r.SpaceParents = append([]string(nil), r.SpaceParents...)
		r.SpaceChildren = append([]string(nil), r.SpaceChildren...)
		r.DisplayName = cloneNames(r.DisplayName)
		r.Power = r.Power.clone()
		out.Rooms[i] = r
		set := make(map[string]bool, len(r.PinnedEvents))
		for _, evID := range r.PinnedEvents {
			set[evID] = true
		}
		pinnedByRoom[r.ID] = set
	}
	for id, ms := range s.messages {
		rows := make([]Message, len(ms))
		copy(rows, ms)
		byEvent := make(map[string][]string, len(s.receipts[id]))
		for user, evID := range s.receipts[id] {
			if user != s.userID {
				byEvent[evID] = append(byEvent[evID], user)
			}
		}
		pinned := pinnedByRoom[id]
		// ThreadCount is derived, never stored: a /sync replay or history
		// page can add replies out of order, and a cached count would drift.
		threadCounts := make(map[string]int, 8)
		for _, m := range rows {
			if m.ThreadRoot != "" {
				threadCounts[m.ThreadRoot]++
			}
		}
		for i := range rows {
			if a := rows[i].Attachment; a != nil {
				clone := *a
				clone.EncryptedFile = cloneAnyMap(a.EncryptedFile)
				clone.ThumbnailFile = cloneAnyMap(a.ThumbnailFile)
				rows[i].Attachment = &clone
			}
			if len(rows[i].Reactions) > 0 {
				r := make(map[string]int, len(rows[i].Reactions))
				for k, v := range rows[i].Reactions {
					r[k] = v
				}
				rows[i].Reactions = r
			}
			rows[i].Edits = append([]string(nil), rows[i].Edits...)
			rows[i].Pinned = pinned[rows[i].ID]
			rows[i].ThreadCount = threadCounts[rows[i].ID]
			rows[i].ThreadUnread = s.threadUnread[id][rows[i].ID]
			rows[i].ReadBy = append([]string(nil), byEvent[rows[i].ID]...)
			sort.Strings(rows[i].ReadBy)
		}
		out.Messages[id] = rows
	}
	return out
}

// ThreadUnreadCount is the server-provided badge for one thread root.
func (s *Store) ThreadUnreadCount(roomID, rootID string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.threadUnread[roomID][rootID]
}

// ClearThreadUnread removes the local badge immediately after the user reads
// the thread; the next /sync carries the authoritative count.
func (s *Store) ClearThreadUnread(roomID, rootID string) {
	s.mu.Lock()
	if counts := s.threadUnread[roomID]; counts != nil {
		delete(counts, rootID)
		if len(counts) == 0 {
			delete(s.threadUnread, roomID)
		}
	}
	s.mu.Unlock()
	s.notify()
}

func cloneAnyMap(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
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
	s.rooms = append(s.rooms, Room{
		ID: id, Name: fallbackRoomName(id), Direct: s.directRooms[id],
		DisplayName: map[string]string{}, Power: DefaultPowerLevels(),
	})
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
	s.applyAccountDataLocked(resp.AccountData.Events)
	for id, joined := range resp.Rooms.Join {
		r := s.room(id)
		r.Invited = false
		names := s.namesFor(id)
		for _, ev := range joined.State.Events {
			s.applyStateEvent(r, names, ev)
		}
		for _, ev := range joined.Timeline.Events {
			// A homeserver echoes our own send with unsigned.transaction_id.
			// A long poll can deliver the echo before the /send HTTP response
			// resolves the optimistic row; only swallow it when that row is
			// still there, otherwise render it as a normal event.
			if txn := ev.Unsigned.TransactionID; txn != "" &&
				s.ackSyncLocked(id, txn, ev.EventID, ev.Content) {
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
		// The server sends only the threads whose counts changed in this
		// sync; a zero/absent entry clears the local badge.
		counts := make(map[string]int, len(joined.UnreadThread))
		for root, n := range joined.UnreadThread {
			if n.NotificationCount > 0 || n.HighlightCount > 0 {
				counts[root] = n.NotificationCount + n.HighlightCount
			}
		}
		if len(counts) == 0 {
			delete(s.threadUnread, id)
		} else {
			s.threadUnread[id] = counts
		}
		// Ephemeral EDUs are sent only when they change. A room appearing in
		// join for an unrelated reason must not wipe an active typing indicator.
		if typing, ok := typingUsers(joined.Ephemeral.Events, names); ok {
			r.Typing = typing
		}
		s.applyReceiptsLocked(id, joined.Ephemeral.Events)
		s.applyRoomAccountDataLocked(r, joined.AccountData.Events)
		if r.Name == "" || r.Name == fallbackRoomName(id) {
			if n := derivedRoomName(id, names, s.userID); n != "" {
				r.Name = n
			}
		}
		r.DisplayName = cloneNames(names)
	}
	for id, invite := range resp.Rooms.Invite {
		r := s.room(id)
		r.Invited = true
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
			delete(s.members, id)
			delete(s.directRooms, id)
			delete(s.receipts, id)
		}
	}
	s.pruneSeenLocked()
	s.sortRooms()
	s.mu.Unlock()
	s.notify()
}

// applyAccountDataLocked folds account_data EDUs into the store. m.direct is
// the only durable signal that a room is a DM: /sync never repeats it on the
// room object, and is_direct on /createRoom is not persisted by homeservers
// (the caller is expected to write this account data itself).
func (s *Store) applyAccountDataLocked(events []json.RawMessage) {
	for _, raw := range events {
		var ev struct {
			Type    string              `json:"type"`
			Content map[string][]string `json:"content"`
		}
		if json.Unmarshal(raw, &ev) != nil || ev.Type != "m.direct" {
			continue
		}
		next := make(map[string]bool)
		for _, ids := range ev.Content {
			for _, id := range ids {
				if strings.TrimSpace(id) != "" {
					next[id] = true
				}
			}
		}
		s.directRooms = next
		for i := range s.rooms {
			s.rooms[i].Direct = next[s.rooms[i].ID]
		}
		return
	}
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
	case "m.room.pinned_events":
		list, _ := ev.Content["pinned"].([]any)
		ids := make([]string, 0, len(list))
		for _, v := range list {
			if eventID, ok := v.(string); ok && eventID != "" {
				ids = append(ids, eventID)
			}
		}
		r.PinnedEvents = ids
	case "m.room.power_levels":
		raw, err := json.Marshal(ev.Content)
		if err == nil {
			r.Power = parsePowerLevels(raw)
		}
	case "m.room.join_rules":
		r.JoinRule = ev.stringField("join_rule")
		r.AllowedSpaces = allowedRoomIDs(ev.Content["allowed"])
	case "m.room.history_visibility":
		r.HistoryVisibility = ev.stringField("history_visibility")
	case "m.room.guest_access":
		r.GuestAccess = ev.stringField("guest_access")
	case "m.room.canonical_alias":
		r.CanonicalAlias = ev.stringField("alias")
		r.AltAliases = stringList(ev.Content["alt_aliases"])
	case "m.room.create":
		r.RoomVersion = ev.stringField("room_version")
		r.Creator = ev.Sender
		r.IsSpace = ev.stringField("type") == "m.space"
	case "m.room.tombstone":
		r.Tombstone = ev.stringField("replacement_room")
		r.TombstoneBody = ev.stringField("body")
	case "m.space.parent":
		if ev.StateKey != nil && *ev.StateKey != "" {
			r.SpaceParents = appendUnique(r.SpaceParents, *ev.StateKey)
		}
	case "m.space.child":
		if ev.StateKey != nil && *ev.StateKey != "" {
			r.SpaceChildren = appendUnique(r.SpaceChildren, *ev.StateKey)
		}
	case "m.room.member":
		user := ""
		if ev.StateKey != nil {
			user = *ev.StateKey
		}
		if user == "" {
			return
		}
		set := s.members[r.ID]
		if set == nil {
			set = make(map[string]bool)
			s.members[r.ID] = set
		}
		switch ev.stringField("membership") {
		case "join":
			set[user] = true
			if v := ev.stringField("displayname"); v != "" {
				names[user] = v
			} else {
				delete(names, user)
			}
			if r.Direct && r.Avatar == "" {
				r.Avatar = ev.stringField("avatar_url")
			}
		case "invite":
			if v := ev.stringField("displayname"); v != "" {
				names[user] = v
			}
		case "leave", "ban":
			delete(set, user)
		}
		r.Members = len(set)
	}
}

func stringList(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// allowedRoomIDs reads the array of {"room_id": ...} objects used by the
// restricted and knock_restricted join rules.
func allowedRoomIDs(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, _ := m["room_id"].(string)
		if id != "" {
			out = append(out, id)
		}
	}
	return out
}

func appendUnique(list []string, value string) []string {
	for _, v := range list {
		if v == value {
			return list
		}
	}
	return append(list, value)
}

// appendEvent converts one timeline event into a Message and updates the
// room's preview fields. Unknown event types are skipped, not rendered as
// blank bubbles.
func (s *Store) appendEvent(id string, r *Room, names map[string]string, ev Event) {
	if s.decrypt != nil && ev.Type == "m.room.encrypted" {
		if plain, ok := s.decrypt(id, ev); ok {
			ev = plain
			// Keep the original event ID: read markers and dedup operate on
			// the ciphertext event's ID, not on a synthetic one.
		} else {
			ev = Event{
				Type: "m.room.message", EventID: ev.EventID, Sender: ev.Sender,
				OriginServerTS: ev.OriginServerTS,
				Content:        map[string]any{"msgtype": "m.notice", "body": "[加密消息无法解密]"},
			}
		}
	}
	// Relations and redactions mutate an existing row instead of adding one.
	// The relation event's own ID still goes into `seen` so a replay from
	// /sync and /messages cannot apply the same reaction twice.
	if action := richEventAction(ev); action != nil {
		s.applyRichEventLocked(id, ev.EventID, action)
		return
	}
	rel := ParseRelation(ev.Content)
	msg, ok := eventMessage(ev, names, s.userID)
	if !ok {
		return
	}
	msg.RoomID = id
	if rel.Type == relInReplyTo && rel.EventID != "" {
		msg.ReplyTo = rel.EventID
	}
	msg.Format, _ = ev.Content["format"].(string)
	msg.Formatted, _ = ev.Content["formatted_body"].(string)
	key := msg.ID
	if key == "" {
		key = id + "\x00" + msg.TxnID
	}
	if key != "" && s.seen[key] {
		// A /sync echo of an optimistic row (or a /messages row seen twice)
		// is deduplicated, but the first copy may be missing details that
		// only the wire event carries. Backfill them instead of dropping them.
		s.enrichExistingLocked(id, msg)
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

// enrichExistingLocked fills fields a deduplicated event can add to an
// already stored row. Optimistic rows are created before the send returns, so
// format/formatted_body and the reply target only arrive with the /sync echo.
func (s *Store) enrichExistingLocked(roomID string, msg Message) {
	ms := s.messages[roomID]
	for i := range ms {
		if ms[i].ID != msg.ID {
			continue
		}
		if ms[i].Format == "" && msg.Format != "" {
			ms[i].Format, ms[i].Formatted = msg.Format, msg.Formatted
		}
		if ms[i].ReplyTo == "" && msg.ReplyTo != "" {
			ms[i].ReplyTo = msg.ReplyTo
		}
		return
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
			m.Attachment = parseAttachment(ev.Content, msgtype)
			if a := m.Attachment; a != nil {
				label := a.Filename
				if label == "" {
					label = m.Body
				}
				m.Body = mediaLabel(msgtype, label)
			}
		}
	case "m.room.encrypted":
		m.Body = "[加密消息待解密]"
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
	case "m.room.avatar":
		m.Body = SenderLabel(ev.Sender, names) + " 更新了房间头像"
	case "m.room.encryption":
		m.Body = SenderLabel(ev.Sender, names) + " 开启了端到端加密"
	case "m.room.power_levels":
		m.Body = SenderLabel(ev.Sender, names) + " 更新了房间权限设置"
	case "m.room.join_rules":
		m.Body = SenderLabel(ev.Sender, names) + " 将加入方式改为 " + joinRuleLabel(ev.stringField("join_rule"))
	case "m.room.history_visibility":
		m.Body = SenderLabel(ev.Sender, names) + " 更新了历史消息可见范围"
	case "m.room.guest_access":
		m.Body = SenderLabel(ev.Sender, names) + " 更新了访客访问设置"
	case "m.room.canonical_alias":
		alias := ev.stringField("alias")
		if alias == "" {
			m.Body = SenderLabel(ev.Sender, names) + " 移除了房间主别名"
		} else {
			m.Body = SenderLabel(ev.Sender, names) + " 将房间主别名设为 " + alias
		}
	case "m.room.tombstone":
		body := ev.stringField("body")
		if body == "" {
			body = "此房间已被升级，请前往新房间"
		}
		m.Body = "[房间升级] " + body
	case "m.space.parent", "m.space.child":
		if ev.StateKey == nil {
			return m, false
		}
		m.Body = SenderLabel(ev.Sender, names) + " 更新了空间层级"
	default:
		return m, false
	}
	if ev.Type == "m.room.message" {
		if rel := ParseRelation(ev.Content); rel.Type == relThread && rel.EventID != "" {
			m.ThreadRoot = rel.EventID
			m.ReplyTo = rel.InReplyTo
			m.Body = stripReplyFallback(m.Body)
		}
	}
	if strings.TrimSpace(m.Body) == "" && m.Attachment == nil {
		return m, false
	}
	return m, true
}

// stripReplyFallback removes the "> " quoted lines and the following blank
// line that Matrix requires on fallback bodies. Our renderer shows the real
// relation, so leaving the quote would duplicate the text.
func stripReplyFallback(body string) string {
	lines := strings.Split(body, "\n")
	i := 0
	for i < len(lines) && strings.HasPrefix(lines[i], "> ") {
		i++
	}
	if i == 0 {
		return body
	}
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	return strings.Join(lines[i:], "\n")
}

func joinRuleLabel(rule string) string {
	switch rule {
	case "public":
		return "公开加入"
	case "invite":
		return "仅邀请"
	case "knock":
		return "申请加入"
	case "restricted":
		return "受限（空间成员）"
	default:
		return rule
	}
}

func mediaLabel(kind, label string) string {
	switch kind {
	case "m.image":
		return "[图片] " + label
	case "m.video":
		return "[视频] " + label
	case "m.audio":
		return "[语音] " + label
	default:
		return "[文件] " + label
	}
}

var mediaMsgTypes = map[string]bool{
	"m.image": true, "m.file": true, "m.audio": true, "m.video": true,
}

// parseAttachment reads the common message fields plus the "file" object
// used by encrypted media. A media event without a usable URI is still a
// renderable row (the UI shows a disabled card) rather than a dropped event.
func parseAttachment(content map[string]any, msgtype string) *Attachment {
	if !mediaMsgTypes[msgtype] {
		return nil
	}
	a := &Attachment{Kind: msgtype}
	info, _ := content["info"].(map[string]any)
	file, _ := content["file"].(map[string]any)
	if file != nil {
		a.URI, _ = file["url"].(string)
		a.EncryptedFile = cloneAnyMap(file)
	} else {
		a.URI, _ = content["url"].(string)
	}
	if name, _ := content["filename"].(string); name != "" {
		a.Filename = name
	} else {
		a.Filename, _ = content["body"].(string)
	}
	// Encrypted media puts the cleartext mime type and dimensions in the
	// event's info; the ciphertext URL lives in the file object.
	if info != nil {
		a.MimeType, _ = info["mimetype"].(string)
		a.Size = jsonNumber(info["size"])
		a.Duration = int(jsonNumber(info["duration"]))
		a.Width = int(jsonNumber(info["w"]))
		a.Height = int(jsonNumber(info["h"]))
	}
	if enc, ok := content["thumbnail_file"].(map[string]any); ok {
		a.ThumbnailURI, _ = enc["url"].(string)
		a.ThumbnailFile = cloneAnyMap(enc)
	} else {
		a.ThumbnailURI, _ = content["thumbnail_url"].(string)
		if a.ThumbnailURI == "" {
			a.ThumbnailURI, _ = info["thumbnail_url"].(string)
		}
	}
	if _, _, err := ParseMXC(a.URI); err != nil {
		a.URI = ""
	}
	if a.ThumbnailURI != "" {
		if _, _, err := ParseMXC(a.ThumbnailURI); err != nil {
			a.ThumbnailURI = ""
		}
	}
	return a
}

func jsonNumber(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

// typingUsers returns the typing list only when an m.typing EDU was present.
// The bool tells the caller whether to replace the cached list at all.
func typingUsers(events []json.RawMessage, names map[string]string) ([]string, bool) {
	for i := len(events) - 1; i >= 0; i-- {
		var ev struct {
			Type    string `json:"type"`
			Content struct {
				UserIDs []string `json:"user_ids"`
			} `json:"content"`
		}
		if json.Unmarshal(events[i], &ev) != nil || ev.Type != "m.typing" {
			continue
		}
		out := make([]string, 0, len(ev.Content.UserIDs))
		for _, id := range ev.Content.UserIDs {
			out = append(out, SenderLabel(id, names))
		}
		return out, true
	}
	return nil, false
}

// applyReceiptsLocked folds m.receipt EDUs into the last-read event per user.
// Receipts are ephemeral: they are only sent when they change, so an existing
// entry must be updated, never wholesale replaced.
func (s *Store) applyReceiptsLocked(roomID string, events []json.RawMessage) {
	for _, raw := range events {
		var ev struct {
			Type    string `json:"type"`
			Content map[string]struct {
				Read map[string]struct {
					TS int64 `json:"ts"`
				} `json:"m.read"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &ev) != nil || ev.Type != "m.receipt" {
			continue
		}
		if s.receipts[roomID] == nil {
			s.receipts[roomID] = make(map[string]string)
		}
		for eventID, users := range ev.Content {
			for user := range users.Read {
				s.receipts[roomID][user] = eventID
			}
		}
	}
}

// applyRoomAccountDataLocked keeps the local favourite flag in sync with a
// tag change made on another device. Muting uses push rules (which the sync
// filter excludes), so it is deliberately left alone here.
func (s *Store) applyRoomAccountDataLocked(r *Room, events []json.RawMessage) {
	for _, raw := range events {
		var ev struct {
			Type    string `json:"type"`
			Content struct {
				Tags map[string]json.RawMessage `json:"tags"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &ev) != nil || ev.Type != "m.tag" {
			continue
		}
		_, favourite := ev.Content.Tags["m.favourite"]
		r.Pinned = favourite
	}
}

func derivedRoomName(id string, names map[string]string, self string) string {
	var out []string
	for user, name := range names {
		if user == self || name == "" {
			continue
		}
		out = append(out, name)
	}
	if len(out) == 0 {
		return ""
	}
	// Map iteration order is random. Collect everything first, then sort and
	// truncate, otherwise the two names picked would still be arbitrary.
	sort.Strings(out)
	if len(out) > 2 {
		out = out[:2]
	}
	return strings.Join(out, ", ")
}

// AddLocal inserts an optimistic message before the network round trip.
func (s *Store) AddLocal(roomID, body, txnID string) Message {
	return s.addLocal(roomID, body, "m.text", nil, "", txnID)
}

// AddLocalFormatted is AddLocal for a composer message that also carries a
// formatted_body. The optimistic row renders with the same styles as the
// eventual /sync echo, so sending a Markdown message never flashes plain text.
func (s *Store) AddLocalFormatted(roomID, body, formatted, txnID string) Message {
	return s.addLocal(roomID, body, "m.text", nil, formatted, txnID)
}

// AddLocalAttachment is the media counterpart of AddLocal. The optimistic
// row is shown while the bytes are uploaded; ResolveLocal replaces it with
// the real event once the homeserver acknowledges it.
func (s *Store) AddLocalAttachment(roomID string, a *Attachment, txnID string) Message {
	name := "附件"
	if a != nil && a.Filename != "" {
		name = a.Filename
	}
	return s.addLocal(roomID, "[上传中] "+name, "m.file", a, "", txnID)
}

func (s *Store) addLocal(roomID, body, kind string, a *Attachment, formatted, txnID string) Message {
	s.mu.Lock()
	msg := Message{
		ID: "local:" + txnID, TxnID: txnID, RoomID: roomID, Body: body,
		TS: timeNowMS(), Kind: kind, Mine: true, Pending: true,
		Sender: s.userID, SenderName: SenderLabel(s.userID, s.names[roomID]),
	}
	if formatted != "" {
		msg.Format, msg.Formatted = FormatHTML, formatted
	}
	if a != nil {
		// The caller keeps filling in the upload result on its own copy;
		// storing that pointer would race with Snapshot's detached clone.
		clone := *a
		clone.EncryptedFile = cloneAnyMap(a.EncryptedFile)
		clone.ThumbnailFile = cloneAnyMap(a.ThumbnailFile)
		msg.Attachment = &clone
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
	s.resolveLocal(roomID, txnID, eventID, nil)
}

// ResolveLocalAttachment is the media counterpart. Because the /sync echo
// is deduplicated by event ID, the optimistic row itself must take on the
// final label and attachment metadata (including the uploaded mxc URI).
func (s *Store) ResolveLocalAttachment(roomID, txnID, eventID string, a *Attachment) {
	s.resolveLocal(roomID, txnID, eventID, a)
}

func (s *Store) resolveLocal(roomID, txnID, eventID string, a *Attachment) {
	s.mu.Lock()
	ms := s.messages[roomID]
	for i := range ms {
		if ms[i].TxnID == txnID {
			ms[i].Pending, ms[i].Failed = false, false
			if a != nil {
				ms[i].Kind = a.Kind
				if ms[i].Kind == "" {
					ms[i].Kind = AttachmentKind(a.MimeType)
				}
				ms[i].Body = mediaLabel(ms[i].Kind, a.Filename)
				clone := *a
				clone.EncryptedFile = cloneAnyMap(a.EncryptedFile)
				clone.ThumbnailFile = cloneAnyMap(a.ThumbnailFile)
				ms[i].Attachment = &clone
			}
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

// AckSync resolves a pending echo whose server event arrived on /sync.
func (s *Store) AckSync(roomID, txnID, eventID string, content map[string]any) {
	s.mu.Lock()
	s.ackSyncLocked(roomID, txnID, eventID, content)
	s.mu.Unlock()
	s.notify()
}

// ackSyncLocked resolves an optimistic row from its /sync echo. The old
// behaviour deleted the row and dropped the echo, so a long poll that beat
// the /send response made the user's own message disappear. Keep the row,
// give it the server event ID, and backfill any formatting the echo carries.
func (s *Store) ackSyncLocked(roomID, txnID, eventID string, content map[string]any) bool {
	ms := s.messages[roomID]
	for i := range ms {
		if !ms[i].Pending || ms[i].TxnID != txnID {
			continue
		}
		ms[i].Pending, ms[i].Failed = false, false
		if eventID != "" {
			ms[i].ID = eventID
			s.seen[eventID] = true
		}
		format, _ := content["format"].(string)
		formatted, _ := content["formatted_body"].(string)
		if ms[i].Format == "" && format != "" {
			ms[i].Format, ms[i].Formatted = format, formatted
		}
		return true
	}
	return false
}

// pruneSeenLocked keeps event de-duplication bounded for long-running
// sessions by rebuilding the set from the messages we still render.
func (s *Store) pruneSeenLocked() {
	if len(s.seen) <= maxSeenEvents {
		return
	}
	next := make(map[string]bool, maxSeenEvents)
	for _, ms := range s.messages {
		for _, m := range ms {
			if m.ID != "" {
				next[m.ID] = true
			}
		}
	}
	s.seen = next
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
