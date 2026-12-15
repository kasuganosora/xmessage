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
}

// Attachment describes media carried by an m.room.message event. URI always
// points at the media repository; EncryptedFile is non-nil when the bytes at
// that URI are ciphertext and must be decrypted with the event's file object.
type Attachment struct {
	URI           string
	Kind          string // m.image / m.file / m.audio / m.video
	Filename      string
	MimeType      string
	Size          int64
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
