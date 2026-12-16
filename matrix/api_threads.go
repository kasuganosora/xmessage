package matrix

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Thread notification preferences and subscriptions. MSC4306 is still an
// unstable prefix on current homeservers, so every method treats
// M_UNRECOGNIZED as "server does not implement thread subscriptions" and
// reports it clearly rather than failing with an opaque 404.

const threadSubscriptionPrefix = "/_matrix/client/unstable/io.element.msc4306"

func threadSubscriptionPath(roomID, rootID string) string {
	return threadSubscriptionPrefix + "/rooms/" + url.PathEscape(roomID) +
		"/thread/" + url.PathEscape(rootID) + "/subscription"
}

func validThreadRoot(rootID string) bool {
	return strings.HasPrefix(rootID, "$") && !strings.ContainsAny(rootID, "/\\")
}

// ThreadSubscription reports whether the current account is subscribed to a
// thread and whether the subscription is automatic (created by participating).
func (c *Client) ThreadSubscription(ctx context.Context, roomID, rootID string) (bool, bool, error) {
	if !validThreadRoot(rootID) {
		return false, false, fmt.Errorf("话题根事件 ID 无效")
	}
	// Synapse returns {"automatic": false|true}: a boolean indicating whether
	// the subscription was created by participation rather than manually.
	// A 200 response itself means "subscribed"; 404 means "not subscribed".
	var out struct {
		Automatic *bool `json:"automatic"`
	}
	err := c.do(ctx, http.MethodGet, threadSubscriptionPath(roomID, rootID), nil, &out)
	if err != nil {
		if isUnrecognized(err) {
			return false, false, fmt.Errorf("服务端不支持话题订阅（MSC4306）")
		}
		// Synapse replies 404 "Not subscribed."; that is a valid answer.
		if strings.Contains(err.Error(), "M_NOT_FOUND") || strings.Contains(err.Error(), "(404)") {
			return false, false, nil
		}
		return false, false, err
	}
	return true, out.Automatic != nil && *out.Automatic, nil
}

// SubscribeThread opts into notifications for a thread (manual subscription).
func (c *Client) SubscribeThread(ctx context.Context, roomID, rootID string) error {
	if !validThreadRoot(rootID) {
		return fmt.Errorf("话题根事件 ID 无效")
	}
	return c.doWithRateLimit(ctx, http.MethodPut,
		threadSubscriptionPath(roomID, rootID), map[string]any{}, nil, maxSendRetries)
}

// UnsubscribeThread opts out again. Deleting a non-existent subscription is
// idempotent on the server, so callers can use it as "turn notifications off".
func (c *Client) UnsubscribeThread(ctx context.Context, roomID, rootID string) error {
	if !validThreadRoot(rootID) {
		return fmt.Errorf("话题根事件 ID 无效")
	}
	return c.do(ctx, http.MethodDelete, threadSubscriptionPath(roomID, rootID), nil, nil)
}

// MarkThreadRead posts an m.read receipt scoped to a thread root. Synapse
// requires the event to actually belong to that thread, so callers must pass
// the newest known thread event (or the root itself when there are no replies).
func (c *Client) MarkThreadRead(ctx context.Context, roomID, rootID, eventID string) error {
	if !validThreadRoot(rootID) || eventID == "" || strings.HasPrefix(eventID, "local:") {
		return fmt.Errorf("话题已读回执缺少有效事件 ID")
	}
	return c.do(ctx, http.MethodPost,
		apiPrefix+"/rooms/"+url.PathEscape(roomID)+"/receipt/m.read/"+url.PathEscape(eventID),
		map[string]any{"thread_id": rootID}, nil)
}
