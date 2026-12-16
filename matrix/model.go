// Package matrix implements the small slice of the Matrix Client-Server API
// a desktop chat client needs: password/token login, long-polling /sync,
// sending m.room.message events and read markers. It has no UI dependency,
// so the protocol shape can be tested without a windowing backend.
package matrix

import (
	"sort"
	"strings"
	"time"
)

// Room is the list-row view of a joined room. Last* fields are derived from
// the most recent timeline event so the left pane can render without walking
// the whole transcript on every frame.
type Room struct {
	ID         string
	Name       string
	Avatar     string // mxc:// URI, empty when the room has no avatar
	Topic      string
	Members    int
	Unread     int
	Highlight  int
	LastBody   string
	LastSender string
	LastTS     int64 // unix milliseconds
	Direct     bool
	Encrypted  bool
	Pinned     bool
	Muted      bool
	// Invited marks a room that only appears in /sync's invite section. Such
	// a row has no transcript and needs accept/reject actions instead of a
	// composer.
	Invited bool
	// PinnedEvents is the room's m.room.pinned_events state content.
	PinnedEvents []string
	Typing       []string
	DisplayName  map[string]string // user ID -> room display name

	// Governance state, folded from /sync state and timeline events. These
	// let the UI tell whether an action is allowed before hitting a
	// homeserver that would only answer M_FORBIDDEN.
	Power             PowerLevels
	JoinRule          string
	AllowedSpaces     []string // join_rule=restricted: spaces whose members may join
	HistoryVisibility string
	GuestAccess       string
	CanonicalAlias    string
	AltAliases        []string
	RoomVersion       string
	Creator           string
	IsSpace           bool
	Tombstone         string // replacement room from m.room.tombstone
	TombstoneBody     string
	SpaceParents      []string
	SpaceChildren     []string
	Published         bool // directory visibility, read separately from /sync
}

// PowerLevels mirrors the m.room.power_levels content. Zero values are
// meaningful, so no field is omitempty: writing a partial content resets
// every threshold the server would otherwise default to 50.
type PowerLevels struct {
	Ban           int            `json:"ban"`
	Events        map[string]int `json:"events"`
	EventsDefault int            `json:"events_default"`
	Invite        int            `json:"invite"`
	Kick          int            `json:"kick"`
	Notifications map[string]int `json:"notifications"`
	Redact        int            `json:"redact"`
	StateDefault  int            `json:"state_default"`
	Users         map[string]int `json:"users"`
	UsersDefault  int            `json:"users_default"`
}

// DefaultPowerLevels is what a homeserver assumes when the room has no
// explicit m.room.power_levels event: the creator has 100, state changes
// need 50 and ordinary messages need 0.
func DefaultPowerLevels() PowerLevels {
	return PowerLevels{
		Ban: 50, EventsDefault: 0, Invite: 50, Kick: 50,
		Notifications: map[string]int{"room": 50}, Redact: 50,
		StateDefault: 50, UsersDefault: 0,
		Events: map[string]int{}, Users: map[string]int{},
	}
}

func (p PowerLevels) clone() PowerLevels {
	out := p
	out.Events = make(map[string]int, len(p.Events))
	out.Users = make(map[string]int, len(p.Users))
	out.Notifications = make(map[string]int, len(p.Notifications))
	for k, v := range p.Events {
		out.Events[k] = v
	}
	for k, v := range p.Users {
		out.Users[k] = v
	}
	for k, v := range p.Notifications {
		out.Notifications[k] = v
	}
	return out
}

// UserLevel resolves a user's power, falling back to users_default.
func (p PowerLevels) UserLevel(userID string) int {
	if v, ok := p.Users[userID]; ok {
		return v
	}
	return p.UsersDefault
}

// Needed returns the power required for one action. "state" means sending
// an arbitrary state event; any other name is treated as an event type.
func (p PowerLevels) Needed(action string) int {
	switch action {
	case "ban":
		return p.Ban
	case "invite":
		return p.Invite
	case "kick":
		return p.Kick
	case "redact":
		return p.Redact
	case "state", "state_default":
		return p.StateDefault
	case "events_default":
		return p.EventsDefault
	case "users_default":
		return p.UsersDefault
	case "room":
		return p.Notifications["room"]
	default:
		if v, ok := p.Events[action]; ok {
			return v
		}
		return p.EventsDefault
	}
}

// Can reports whether a user may perform an action (message events use
// events_default unless the type has its own entry).
func (p PowerLevels) Can(userID, action string) bool {
	return p.Allowed(p.UserLevel(userID), action)
}

// CanState checks state event writes: state_default is the fallback, not
// events_default, and a per-type entry in events overrides it.
func (p PowerLevels) CanState(userID, eventType string) bool {
	return p.AllowedState(p.UserLevel(userID), eventType)
}

func (p PowerLevels) Allowed(level int, action string) bool {
	return level >= p.Needed(action)
}

func (p PowerLevels) AllowedState(level int, eventType string) bool {
	need := p.StateDefault
	if v, ok := p.Events[eventType]; ok {
		need = v
	}
	return level >= need
}

// EffectivePower resolves the power of a user in this room. Homeservers on
// newer room versions may omit the room creator from power_levels.users and
// still authorize them at level 100; treating them as users_default would
// make every admin action look forbidden. An explicit entry always wins.
func (r Room) EffectivePower(userID string) int {
	if userID != "" && userID == r.Creator {
		if level, ok := r.Power.Users[userID]; ok {
			return level
		}
		if r.Power.UsersDefault < 100 {
			return 100
		}
	}
	return r.Power.UserLevel(userID)
}

// Attachment describes media carried by an m.room.message event. URI always
// points at the media repository; EncryptedFile is non-nil when the bytes at
// that URI are ciphertext and must be decrypted with the event's file object.
type Attachment struct {
	URI      string
	Kind     string // m.image / m.file / m.audio / m.video
	Filename string
	MimeType string
	Size     int64
	// Duration is info.duration in milliseconds (Matrix audio/video events).
	Duration      int
	Width         int
	Height        int
	ThumbnailURI  string
	EncryptedFile map[string]any
	// ThumbnailFile is the encrypted thumbnail's own file object. Matrix
	// encrypts thumbnails with a separate key; reusing EncryptedFile here
	// would fail authentication on every thumbnail download.
	ThumbnailFile map[string]any
}

// Message is one renderable timeline row. Matrix has many event types; the
// ones that are not plain text are kept as a readable placeholder instead of
// being dropped, so the transcript never silently loses an event.
type Message struct {
	ID         string
	RoomID     string
	Sender     string
	SenderName string
	Body       string
	TS         int64  // unix milliseconds
	Kind       string // "m.text", "m.notice", "m.image", "m.room.member", ...
	Mine       bool
	Pending    bool // optimistic local echo before the server acknowledges
	Failed     bool
	TxnID      string
	Attachment *Attachment    // nil for non-media events
	ReplyTo    string         // event ID quoted by an m.in_reply_to relation
	Edited     bool           // this row was replaced by an m.replace relation
	Redacted   bool           // this row was redacted
	Reactions  map[string]int // annotation key -> number of reactions
	Format     string         // org.matrix.custom.html when Formatted is set
	Formatted  string         // sanitized-by-the-renderer HTML body
	// Pinned is derived from the room's m.room.pinned_events state on every
	// snapshot, so pin/unpin never needs a second copy of the truth.
	Pinned bool
	// RedactReason is the reason supplied with m.room.redaction, if any.
	RedactReason string
	// Edits holds the previous bodies of an edited message, oldest first.
	// Body is always the newest version.
	Edits []string
	// ReadBy lists users whose m.read receipt points at this row.
	ReadBy []string
	// ThreadRoot is set on thread replies; ThreadCount is derived on the root
	// message in every snapshot so the UI can show a "N 条回复" affordance.
	ThreadRoot  string
	ThreadCount int
	// ThreadUnread is the server-side notification count for this thread root
	// (MSC3773), derived from the Store's /sync badge map in every snapshot.
	ThreadUnread int
}

// ReactionKeys returns annotation keys in a stable order for rendering.
func (m Message) ReactionKeys() []string {
	if len(m.Reactions) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m.Reactions))
	for k := range m.Reactions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// State is a detached snapshot for the UI.rooms and messages are copies, so a
// background sync cannot mutate what the renderer is currently reading.
type State struct {
	UserID    string
	Server    string
	Connected bool
	LastError string
	Since     string
	Rooms     []Room
	Messages  map[string][]Message
	History   map[string]string // room ID -> next /messages pagination token
}

// SenderLabel returns a short human name for a Matrix user ID. Room-level
// display names win over the raw localpart.
func SenderLabel(userID string, names map[string]string) string {
	if n := strings.TrimSpace(names[userID]); n != "" {
		return n
	}
	local := strings.TrimPrefix(userID, "@")
	if i := strings.IndexByte(local, ':'); i > 0 {
		local = local[:i]
	}
	if local == "" {
		return userID
	}
	return local
}

// Initials derives up to two characters for an avatar placeholder.
func Initials(name string) string {
	name = strings.TrimSpace(strings.TrimPrefix(name, "@"))
	if name == "" {
		return "?"
	}
	if i := strings.IndexByte(name, ':'); i > 0 {
		name = name[:i]
	}
	runes := []rune(name)
	if len(runes) >= 2 && isASCIILetterOrDigit(runes[0]) && isASCIILetterOrDigit(runes[1]) {
		return strings.ToUpper(string(runes[:2]))
	}
	return strings.ToUpper(string(runes[:min(1, len(runes))]))
}

func isASCIILetterOrDigit(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// DayKey groups messages under a date separator in local time.
func DayKey(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.UnixMilli(ts).Local().Format("2006-01-02")
}
