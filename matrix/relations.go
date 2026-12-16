package matrix

import (
	"context"
	"fmt"
	"strings"

	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// Rich event contents. Matrix encodes replies, edits and reactions as
// relations on ordinary events; keeping the constructors here lets the UI
// stay protocol-agnostic and makes the wire shape unit-testable.

const (
	relReplace    = "m.replace"
	relAnnotation = "m.annotation"
	relInReplyTo  = "m.in_reply_to"
	relThread     = "m.thread"
)

func relates(eventID, relType string) map[string]any {
	return map[string]any{"m.relates_to": map[string]any{
		"rel_type": relType, "event_id": eventID,
	}}
}

// ReplyContent builds a Matrix reply. The quoted fallback body is required
// by the spec for clients that do not render relations.
func ReplyContent(body string, to Message) map[string]any {
	quoted := strings.TrimSpace(to.Body)
	if quoted == "" {
		quoted = "…"
	}
	prefix := "> <" + to.Sender + "> "
	lines := strings.Split(quoted, "\n")
	for i, l := range lines {
		lines[i] = "> " + l
	}
	fallback := prefix + strings.TrimPrefix(lines[0], "> ") + "\n" +
		strings.Join(lines[1:], "\n") + "\n\n" + body
	content := map[string]any{
		"msgtype": "m.text",
		"body":    fallback,
		"m.relates_to": map[string]any{
			"m.in_reply_to": map[string]any{"event_id": to.ID},
		},
	}
	return content
}

// EditContent builds a replacement event. m.new_content carries the new
// body while the top-level body is a "* " fallback for old clients.
func EditContent(body string, eventID string) map[string]any {
	content := relates(eventID, relReplace)
	content["msgtype"] = "m.text"
	content["body"] = "* " + body
	content["m.new_content"] = map[string]any{"msgtype": "m.text", "body": body}
	return content
}

// ThreadContent builds an m.thread reply. The root event ID identifies the
// thread; m.in_reply_to points at the latest event in the thread. A fallback
// quote is required for clients that do not render thread relations.
func ThreadContent(body, rootID, prevID string, quoted string) map[string]any {
	rel := map[string]any{
		"rel_type":        relThread,
		"event_id":        rootID,
		"is_falling_back": true,
	}
	if prevID != "" {
		rel["m.in_reply_to"] = map[string]any{"event_id": prevID}
	}
	quoted = strings.TrimSpace(quoted)
	if quoted == "" {
		quoted = "…"
	}
	lines := strings.Split(quoted, "\n")
	for i, l := range lines {
		lines[i] = "> " + l
	}
	fallback := strings.Join(lines, "\n") + "\n\n" + body
	return map[string]any{
		"msgtype":      "m.text",
		"body":         fallback,
		"m.relates_to": rel,
	}
}

// ReactionContent builds an m.annotation relation.
func ReactionContent(key, eventID string) map[string]any {
	content := relates(eventID, relAnnotation)
	content["key"] = key
	return content
}

// Relation describes a parsed m.relates_to block for the store.
type Relation struct {
	Type      string
	EventID   string
	Key       string
	InReplyTo string // m.in_reply_to inside an m.thread relation
}

// ParseRelation extracts the relation of a timeline event. Unknown relation
// shapes are ignored rather than breaking the render path.
func ParseRelation(content map[string]any) Relation {
	raw, _ := content["m.relates_to"].(map[string]any)
	if raw == nil {
		return Relation{}
	}
	r := Relation{}
	r.Type, _ = raw["rel_type"].(string)
	r.EventID, _ = raw["event_id"].(string)
	// m.reaction carries the annotation key on the outer content, not
	// inside m.relates_to.
	r.Key, _ = content["key"].(string)
	if r.Key == "" {
		r.Key, _ = raw["key"].(string)
	}
	if in, ok := raw["m.in_reply_to"].(map[string]any); ok {
		r.InReplyTo, _ = in["event_id"].(string)
		// A plain reply has no rel_type; an m.thread relation keeps its
		// own type and root event ID in EventID, using InReplyTo for the
		// latest event in that thread.
		if r.Type == "" {
			r.Type = relInReplyTo
			r.EventID = r.InReplyTo
		}
	}
	return r
}

// EncryptContent is the general counterpart of EncryptText: it encrypts an
// arbitrary event content so relations and reactions work in encrypted rooms.
func (cr *Crypto) EncryptContent(ctx context.Context, roomID string, evType event.Type, content any) (any, error) {
	rid := id.RoomID(roomID)
	users := cr.roomUsers(rid)
	if len(users) == 0 {
		users = []id.UserID{cr.client.UserID}
	}
	if err := cr.machine.ShareGroupSession(ctx, rid, users); err != nil {
		return nil, fmt.Errorf("建立加密会话失败: %w", err)
	}
	enc, err := cr.machine.EncryptMegolmEvent(ctx, rid, evType, content)
	if err != nil {
		return nil, fmt.Errorf("加密事件失败: %w", err)
	}
	_ = cr.machine.FlushStore(ctx)
	return enc, nil
}

// SendEventContent delivers either a plaintext or an encrypted rich event,
// choosing the encrypted path from the room's known state.
func (s *Session) SendEventContent(ctx context.Context, roomID string, evType event.Type, content any) (string, error) {
	if s.Client == nil {
		return "", fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	txn := s.nextTxn()
	if s.crypto != nil && s.crypto.RoomEncrypted(roomID) {
		enc, err := s.crypto.EncryptContent(ctx, roomID, evType, content)
		if err != nil {
			return "", err
		}
		return s.Client.SendEvent(ctx, roomID, "m.room.encrypted", enc, txn)
	}
	return s.Client.SendEvent(ctx, roomID, evType.Type, content, txn)
}

// SendReply sends a text reply to a specific event.
func (s *Session) SendReply(ctx context.Context, roomID, body string, to Message) (string, error) {
	if to.ID == "" || strings.HasPrefix(to.ID, "local:") {
		return "", s.Send(ctx, roomID, body)
	}
	plain, formatted := s.formatText(body)
	content := ReplyContent(plain, to)
	if formatted != "" {
		AddFormatted(content, quoteFallbackHTML(content["body"].(string))+formatted)
	}
	return s.SendEventContent(ctx, roomID, event.EventMessage, content)
}

// EditMessage sends an m.replace relation for an existing event.
func (s *Session) EditMessage(ctx context.Context, roomID, eventID, body string) (string, error) {
	if eventID == "" || strings.HasPrefix(eventID, "local:") {
		return "", fmt.Errorf("该消息尚未同步到服务器，无法编辑")
	}
	plain, formatted := s.formatText(body)
	content := EditContent(plain, eventID)
	if formatted != "" {
		AddFormatted(content, "* "+formatted)
		if nc, ok := content["m.new_content"].(map[string]any); ok {
			AddFormatted(nc, formatted)
		}
	}
	return s.SendEventContent(ctx, roomID, event.EventMessage, content)
}

// SendReaction sends an m.annotation relation for an existing event.
func (s *Session) SendReaction(ctx context.Context, roomID, eventID, key string) (string, error) {
	if eventID == "" || strings.HasPrefix(eventID, "local:") {
		return "", fmt.Errorf("该消息尚未同步到服务器，无法回应")
	}
	return s.SendEventContent(ctx, roomID, event.EventReaction, ReactionContent(key, eventID))
}
