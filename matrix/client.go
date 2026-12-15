package matrix

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const apiPrefix = "/_matrix/client/v3"

// Client is a thin, dependency-free Matrix Client-Server API transport.
// All calls take a context so the sync loop can be cancelled cleanly.
type Client struct {
	Server string // scheme + host, e.g. https://example.org
	Token  string
	UserID string
	HTTP   *http.Client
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
	return &Client{Server: strings.TrimSuffix(u.String(), "/"), HTTP: hc}, nil
}

// MatrixError is the JSON error body returned by a homeserver.
type MatrixError struct {
	Code   string `json:"errcode"`
	Reason string `json:"error"`
	Status int    `json:"-"`
}

func (e *MatrixError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("Matrix %s (%d): %s", e.Code, e.Status, e.Reason)
	}
	return fmt.Sprintf("Matrix %s (HTTP %d)", e.Code, e.Status)
}

// do performs one JSON request. Empty out means "discard the body".
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("序列化请求失败: %w", err)
		}
		reader = strings.NewReader(string(data))
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Server+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var m MatrixError
		_ = json.Unmarshal(data, &m)
		m.Status = resp.StatusCode
		if m.Code == "" {
			m.Code = "M_UNKNOWN"
		}
		return &m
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
	c.Token, c.UserID = out.AccessToken, out.UserID
	return nil
}

// Whoami validates a stored token and returns the user ID.
func (c *Client) Whoami(ctx context.Context) (string, error) {
	var out struct {
		UserID string `json:"user_id"`
	}
	if err := c.do(ctx, http.MethodGet, apiPrefix+"/account/whoami", nil, &out); err != nil {
		return "", err
	}
	if out.UserID == "" {
		return "", fmt.Errorf("whoami 响应缺少 user_id")
	}
	c.UserID = out.UserID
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
	Unsigned       struct {
		TransactionID string `json:"transaction_id"`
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
	Unread struct {
		NotificationCount int `json:"notification_count"`
		HighlightCount    int `json:"highlight_count"`
	} `json:"unread_notifications"`
}

// SyncResponse is the subset of /sync the client consumes.
type SyncResponse struct {
	NextBatch string `json:"next_batch"`
	Rooms     struct {
		Join   map[string]JoinedRoom `json:"join"`
		Invite map[string]struct {
			State struct {
				Events []Event `json:"events"`
			} `json:"invite_state"`
		} `json:"invite"`
		Leave map[string]json.RawMessage `json:"leave"`
	} `json:"rooms"`
}

// Sync performs one long poll. An empty since triggers an initial (fast)
// sync; the filter keeps the initial payload bounded on large accounts.
func (c *Client) Sync(ctx context.Context, since string) (*SyncResponse, error) {
	q := url.Values{}
	q.Set("timeout", "30000")
	if since == "" {
		q.Set("filter", `{"room":{"timeline":{"limit":30},"state":{"lazy_load_members":true}}}`)
	} else {
		q.Set("since", since)
	}
	var out SyncResponse
	if err := c.do(ctx, http.MethodGet, apiPrefix+"/sync?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	if out.NextBatch == "" {
		return nil, fmt.Errorf("/sync 响应缺少 next_batch")
	}
	return &out, nil
}

// Send puts an m.room.message event. txnID must be stable across retries.
func (c *Client) Send(ctx context.Context, roomID, body, txnID string) (string, error) {
	var out struct {
		EventID string `json:"event_id"`
	}
	path := apiPrefix + "/rooms/" + url.PathEscape(roomID) +
		"/send/m.room.message/" + url.PathEscape(txnID)
	err := c.do(ctx, http.MethodPut, path, map[string]any{
		"msgtype": "m.text", "body": body,
	}, &out)
	if err != nil {
		return "", err
	}
	return out.EventID, nil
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

// MarkRead moves the read marker and receipt to eventID.
func (c *Client) MarkRead(ctx context.Context, roomID, eventID string) error {
	if eventID == "" {
		return nil
	}
	return c.do(ctx, http.MethodPost, apiPrefix+"/rooms/"+url.PathEscape(roomID)+"/read_markers",
		map[string]any{
			"m.fully_read": eventID,
			"m.read":       eventID,
		}, nil)
}
