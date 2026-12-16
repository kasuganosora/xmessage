package matrix

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const apiPrefix = "/_matrix/client/v3"

// syncFilter is sent with every /sync request. A filter is per request, not
// per session: sending it only on the initial sync silently switches to the
// server's default filter afterwards (different timeline limit, no lazy
// member loading, full presence/account_data). Keep one filter for both.
// Presence and push rules are explicitly excluded because this client does
// not render them and they can dominate the initial payload.
const syncFilter = `{"presence":{"not_types":["m.presence"]},` +
	`"account_data":{"not_types":["m.push_rules"]},` +
	// unread_thread_notifications (MSC3773, stable in recent Synapse) asks
	// the server for per-thread notification/highlight counts instead of
	// folding them into the main room count.
	`"room":{"timeline":{"limit":30,"unread_thread_notifications":true},"state":{"lazy_load_members":true}}}`

const maxSendRetries = 4

// Client is a thin, dependency-free Matrix Client-Server API transport.
// All calls take a context so the sync loop can be cancelled cleanly.
type Client struct {
	Server   string // scheme + host, e.g. https://example.org
	Token    string
	UserID   string
	DeviceID string // needed to address this device's Olm account
	// Password is kept in memory only for UIA flows (cross-signing setup).
	// It is never written to the session file or any log.
	Password string
	HTTP     *http.Client
	// SyncTimeout is the long-poll timeout for incremental syncs. The
	// initial sync always uses an immediate poll to get full room state.
	SyncTimeout time.Duration
}

// NewClient normalises the homeserver URL and warns callers about a missing
// scheme instead of letting net/http fail later with an opaque error.
func NewClient(server string, hc *http.Client) (*Client, error) {
	server = strings.TrimRight(strings.TrimSpace(server), "/")
	if server == "" {
		return nil, fmt.Errorf("homeserver 地址不能为空")
	}
	if !strings.Contains(server, "://") {
		server = "https://" + server
	}
	u, err := url.Parse(server)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("homeserver 地址无效: %q", server)
	}
	if hc == nil {
		// A /sync long poll can legitimately wait 30s, so the transport's
		// own timeout must be longer than the server-side poll timeout.
		hc = &http.Client{Timeout: 45 * time.Second}
	}
	return &Client{
		Server: strings.TrimSuffix(u.String(), "/"), HTTP: hc,
		SyncTimeout: 30 * time.Second,
	}, nil
}

// MatrixError is the JSON error body returned by a homeserver.
type MatrixError struct {
	Code         string `json:"errcode"`
	Reason       string `json:"error"`
	RetryAfterMS int    `json:"retry_after_ms"`
	Status       int    `json:"-"`
}

func (e *MatrixError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("Matrix %s (%d): %s", e.Code, e.Status, e.Reason)
	}
	return fmt.Sprintf("Matrix %s (HTTP %d)", e.Code, e.Status)
}

const maxJSONBytes = 8 << 20

// doBytes is the single HTTP path for JSON and binary bodies alike. Every
// response is size-limited: /sync can be large, media can be larger, but an
// unbounded read from an untrusted homeserver is never acceptable.
func (c *Client) doBytes(ctx context.Context, method, path, contentType string,
	body io.Reader, maxBytes int64) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.Server+path, body)
	if err != nil {
		return nil, nil, err
	}
	// NewRequest only infers ContentLength for *bytes.Reader / *bytes.Buffer /
	// *strings.Reader. Custom streaming bodies (e.g. the upload progress
	// reader) would otherwise go out as chunked, which Synapse rejects with
	// "Request must specify a Content-Length".
	if req.ContentLength == 0 && body != nil {
		if sized, ok := body.(interface{ Len() int }); ok {
			req.ContentLength = int64(sized.Len())
		}
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var m MatrixError
		_ = json.Unmarshal(data, &m)
		m.Status = resp.StatusCode
		if m.Code == "" {
			m.Code = "M_UNKNOWN"
		}
		return nil, resp.Header, &m
	}
	return data, resp.Header, nil
}

// do performs one JSON request. Empty out means "discard the body".
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("序列化请求失败: %w", err)
		}
		reader = bytes.NewReader(data)
	}
	contentType := ""
	if body != nil {
		contentType = "application/json"
	}
	data, _, err := c.doBytes(ctx, method, path, contentType, reader, maxJSONBytes)
	if err != nil {
		return err
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("解析响应失败: %w", err)
		}
	}
	return nil
}

// Login exchanges a password for an access token. Token login in main just
// sets Client.Token/UserID directly, so no password is ever persisted.
func (c *Client) Login(ctx context.Context, user, password string) error {
	var out struct {
		UserID      string `json:"user_id"`
		AccessToken string `json:"access_token"`
		DeviceID    string `json:"device_id"`
	}
	err := c.do(ctx, http.MethodPost, apiPrefix+"/login", map[string]any{
		"type": "m.login.password",
		"identifier": map[string]any{
			"type": "m.id.user", "user": user,
		},
		"password":                    password,
		"initial_device_display_name": "Matrix Client (GoUI)",
	}, &out)
	if err != nil {
		return err
	}
	if out.AccessToken == "" || out.UserID == "" {
		return fmt.Errorf("登录响应缺少 access_token 或 user_id")
	}
	c.Token, c.UserID, c.DeviceID = out.AccessToken, out.UserID, out.DeviceID
	return nil
}

// Whoami validates a stored token and returns the user ID. Modern servers
// also report the device ID, which E2EE needs to label our own keys.
func (c *Client) Whoami(ctx context.Context) (string, error) {
	var out struct {
		UserID   string `json:"user_id"`
		DeviceID string `json:"device_id"`
	}
	if err := c.do(ctx, http.MethodGet, apiPrefix+"/account/whoami", nil, &out); err != nil {
		return "", err
	}
	if out.UserID == "" {
		return "", fmt.Errorf("whoami 响应缺少 user_id")
	}
	c.UserID, c.DeviceID = out.UserID, out.DeviceID
	return out.UserID, nil
}

// Event is the common shape of a timeline/state event.
type Event struct {
	Type           string         `json:"type"`
	EventID        string         `json:"event_id"`
	Sender         string         `json:"sender"`
	StateKey       *string        `json:"state_key"`
	OriginServerTS int64          `json:"origin_server_ts"`
	Content        map[string]any `json:"content"`
	Redacts        string         `json:"redacts"` // top-level redaction target (newer spec)
	Unsigned       struct {
		TransactionID string `json:"transaction_id"`
		Redacts       string `json:"redacts"`
		// RedactedBecause carries the redaction event on a redacted row
		// delivered by /sync; its content may hold the reason.
		RedactedBecause *Event `json:"redacted_because"`
	} `json:"unsigned"`
}

func (e Event) stringField(key string) string {
	v, _ := e.Content[key].(string)
	return v
}

// JoinedRoom is one entry of rooms.join in a /sync response.
type JoinedRoom struct {
	State struct {
		Events []Event `json:"events"`
	} `json:"state"`
	Timeline struct {
		Events    []Event `json:"events"`
		Limited   bool    `json:"limited"`
		PrevBatch string  `json:"prev_batch"`
	} `json:"timeline"`
	Ephemeral struct {
		Events []json.RawMessage `json:"events"`
	} `json:"ephemeral"`
	AccountData struct {
		Events []json.RawMessage `json:"events"`
	} `json:"account_data"`
	Unread struct {
		NotificationCount int `json:"notification_count"`
		HighlightCount    int `json:"highlight_count"`
	} `json:"unread_notifications"`
	// UnreadThread maps a thread root event ID to its notification counts.
	UnreadThread map[string]struct {
		NotificationCount int `json:"notification_count"`
		HighlightCount    int `json:"highlight_count"`
	} `json:"unread_thread_notifications"`
}

// SyncResponse is the subset of /sync the client consumes. Raw keeps the
// original bytes so the crypto layer can parse the same response into its
// own event types without a second network round-trip.
type SyncResponse struct {
	NextBatch   string `json:"next_batch"`
	AccountData struct {
		Events []json.RawMessage `json:"events"`
	} `json:"account_data"`
	Rooms struct {
		Join   map[string]JoinedRoom `json:"join"`
		Invite map[string]struct {
			State struct {
				Events []Event `json:"events"`
			} `json:"invite_state"`
		} `json:"invite"`
		Leave map[string]json.RawMessage `json:"leave"`
	} `json:"rooms"`
	ToDevice struct {
		Events []json.RawMessage `json:"events"`
	} `json:"to_device"`
	DeviceLists struct {
		Changed []string `json:"changed"`
		Left    []string `json:"left"`
	} `json:"device_lists"`
	DeviceOTKCount map[string]int  `json:"device_one_time_keys_count"`
	Raw            json.RawMessage `json:"-"`
}

// Sync performs one long poll. An empty since triggers an initial (fast)
// sync; the same filter is applied on every poll so the server's view of
// this session stays consistent.
func (c *Client) Sync(ctx context.Context, since string) (*SyncResponse, error) {
	q := url.Values{}
	timeout := c.SyncTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	q.Set("timeout", fmt.Sprint(timeout.Milliseconds()))
	q.Set("filter", syncFilter)
	if since != "" {
		q.Set("since", since)
	} else {
		// A real homeserver treats a since-less long poll as "wait for new
		// activity", returning only rooms that changed during that wait
		// instead of the full joined-room state. The initial poll must be
		// immediate so encryption state, membership and previews are complete.
		q.Set("timeout", "0")
	}
	data, _, err := c.doBytes(ctx, http.MethodGet, apiPrefix+"/sync?"+q.Encode(), "", nil, maxJSONBytes)
	if err != nil {
		return nil, err
	}
	var out SyncResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("解析响应失败: %w", err)
	}
	if out.NextBatch == "" {
		return nil, fmt.Errorf("/sync 响应缺少 next_batch")
	}
	out.Raw = data
	return &out, nil
}

// Send puts an m.text event. txnID is kept stable across retries, which
// makes a retry of a rate-limited send idempotent: the homeserver returns
// the same event_id instead of inserting a duplicate message.
func (c *Client) Send(ctx context.Context, roomID, body, txnID string) (string, error) {
	return c.SendEvent(ctx, roomID, "m.room.message",
		map[string]any{"msgtype": "m.text", "body": body}, txnID)
}

// SendEvent puts an arbitrary event. Media messages and encrypted events
// use the same idempotent retry path as plain text.
func (c *Client) SendEvent(ctx context.Context, roomID, eventType string,
	content any, txnID string) (string, error) {
	path := apiPrefix + "/rooms/" + url.PathEscape(roomID) +
		"/send/" + url.PathEscape(eventType) + "/" + url.PathEscape(txnID)
	var out struct {
		EventID string `json:"event_id"`
	}
	if err := c.doWithRateLimit(ctx, http.MethodPut, path, content, &out, maxSendRetries); err != nil {
		return "", err
	}
	return out.EventID, nil
}

// doWithRateLimit honours M_LIMIT_EXCEEDED.retry_after_ms. Only idempotent
// PUTs use it: send events have a transaction ID and state events are keyed
// by (type, state_key), so a retry can never create a duplicate.
func (c *Client) doWithRateLimit(ctx context.Context, method, path string,
	body, out any, maxAttempts int) error {
	for attempt := 0; ; attempt++ {
		err := c.do(ctx, method, path, body, out)
		if err == nil {
			return nil
		}
		var me *MatrixError
		if attempt >= maxAttempts || !errors.As(err, &me) || me.Code != "M_LIMIT_EXCEEDED" {
			return err
		}
		wait := time.Duration(me.RetryAfterMS) * time.Millisecond
		if wait <= 0 {
			wait = 500 * time.Millisecond
		}
		if wait > 5*time.Second {
			wait = 5 * time.Second
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// JoinedRooms is used once after login when the initial /sync is empty.
func (c *Client) JoinedRooms(ctx context.Context) ([]string, error) {
	var out struct {
		Rooms []string `json:"joined_rooms"`
	}
	if err := c.do(ctx, http.MethodGet, apiPrefix+"/joined_rooms", nil, &out); err != nil {
		return nil, err
	}
	return out.Rooms, nil
}

// MarkRead moves the read marker and receipt to eventID. Optimistic local
// echoes have synthetic IDs that the homeserver cannot resolve (M_UNKNOWN),
// so they are skipped rather than sending a guaranteed-to-fail request.
func (c *Client) MarkRead(ctx context.Context, roomID, eventID string) error {
	if eventID == "" || strings.HasPrefix(eventID, "local:") {
		return nil
	}
	return c.do(ctx, http.MethodPost, apiPrefix+"/rooms/"+url.PathEscape(roomID)+"/read_markers",
		map[string]any{
			"m.fully_read": eventID,
			"m.read":       eventID,
		}, nil)
}
