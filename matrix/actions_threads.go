package matrix

import (
	"context"
	"fmt"
	"strings"

	"maunium.net/go/mautrix/event"
)

// Thread support follows MSC3440 as stabilised in Matrix 1.10: replies carry
// an m.thread relation with the root's event ID, and the optional inner
// m.in_reply_to points at the event being answered. /relations on the root
// with relType=m.thread returns the whole thread.
//
// Older homeservers expose the same endpoint under an unstable prefix and
// some do not expose it at all, so every read degrades to the locally known
// transcript instead of failing the UI.

// ThreadRelationPath returns the stable path used by Client.Relations.
const ThreadRelationType = "m.thread"

// SendThreadReply answers inside an existing thread. The latest event known
// locally becomes m.in_reply_to; its body is used for the fallback quote so
// non-thread clients still show some context.
func (s *Session) SendThreadReply(ctx context.Context, roomID, rootID, body string) (string, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return "", fmt.Errorf("回复内容不能为空")
	}
	if err := s.requireClient(); err != nil {
		return "", err
	}
	if rootID == "" || strings.HasPrefix(rootID, "local:") {
		return "", fmt.Errorf("该消息尚未同步到服务器，无法开启话题")
	}
	prevID, quoted := s.Store.LastThreadEvent(roomID, rootID)
	if prevID == "" {
		prevID = rootID
	}
	plain, formatted := s.formatText(body)
	content := ThreadContent(plain, rootID, prevID, quoted)
	if formatted != "" {
		AddFormatted(content, quoteFallbackHTML(content["body"].(string))+formatted)
	}
	return s.SendEventContent(ctx, roomID, event.EventMessage, content)
}

// ThreadReplies loads the thread from /relations and converts the events to
// renderable rows. It never writes into the main transcript: thread replies
// belong in the thread pane, not the room timeline.
func (s *Session) ThreadReplies(ctx context.Context, roomID, rootID string, limit int) ([]Message, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	if rootID == "" {
		return nil, fmt.Errorf("话题根消息为空")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	page, err := s.Client.Relations(ctx, roomID, rootID, ThreadRelationType, "", "", "f", limit)
	if err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(page.Chunk))
	for _, ev := range s.decryptEvents(roomID, page.Chunk) {
		if m, ok := s.Store.MessageFromEvent(roomID, ev); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// ThreadMessages is the UI's no-network entry point: local rows first, with
// an optional /relations merge when a homeserver supports the endpoint.
func (s *Session) ThreadMessages(ctx context.Context, roomID, rootID string) []Message {
	local := s.Store.ThreadMessages(roomID, rootID)
	if s.Client == nil {
		return local
	}
	remote, err := s.ThreadReplies(ctx, roomID, rootID, 50)
	if err != nil {
		return local
	}
	return MergeThreadMessages(local, remote)
}

// Thread subscription / notification preference facades. The UI only sees
// detached booleans and never builds the unstable MSC4306 path.
func (s *Session) ThreadSubscription(ctx context.Context, roomID, rootID string) (bool, bool, error) {
	if err := s.requireClient(); err != nil {
		return false, false, err
	}
	return s.Client.ThreadSubscription(ctx, roomID, rootID)
}

func (s *Session) SubscribeThread(ctx context.Context, roomID, rootID string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.SubscribeThread(ctx, roomID, rootID)
}

func (s *Session) UnsubscribeThread(ctx context.Context, roomID, rootID string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.UnsubscribeThread(ctx, roomID, rootID)
}

// MarkThreadRead sends the thread-scoped receipt and clears the local badge
// immediately; the next /sync supplies the authoritative count.
func (s *Session) MarkThreadRead(ctx context.Context, roomID, rootID, eventID string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	err := s.Client.MarkThreadRead(ctx, roomID, rootID, eventID)
	if err == nil {
		s.Store.ClearThreadUnread(roomID, rootID)
	}
	return err
}
