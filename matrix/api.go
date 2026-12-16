package matrix

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// This file extends the thin transport with the endpoints a real desktop
// client needs beyond read/send: history pagination, room management, rich
// events, account data and presence. Every call still goes through do/doBytes
// so auth, error decoding and response size limits stay in one place.

func userPath(userID string) string { return apiPrefix + "/user/" + url.PathEscape(userID) }

func roomPath(roomID string) string { return apiPrefix + "/rooms/" + url.PathEscape(roomID) }

// MessagesPage is one backward (or forward) chunk of a room timeline.
// End is the token to pass as `from` for the next page; an empty End means
// the beginning of the locally available history has been reached.
type MessagesPage struct {
	Events []Event `json:"chunk"`
	Start  string  `json:"start"`
	End    string  `json:"end"`
	State  []Event `json:"state"`
}

// Messages walks a room timeline. dir must be "b" (backwards) or "f".
// from is a prev_batch token from /sync or the End token of a prior page.
func (c *Client) Messages(ctx context.Context, roomID, from, to, dir string, limit int) (*MessagesPage, error) {
	if dir != "b" && dir != "f" {
		return nil, fmt.Errorf("分页方向无效: %q", dir)
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	q := url.Values{}
	q.Set("dir", dir)
	q.Set("limit", strconv.Itoa(limit))
	if from != "" {
		q.Set("from", from)
	}
	if to != "" {
		q.Set("to", to)
	}
	var out MessagesPage
	if err := c.do(ctx, http.MethodGet, roomPath(roomID)+"/messages?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateRoom makes a room and returns its ID. `direct` is also written to
// account_data m.direct by the caller: homeservers do not persist is_direct.
func (c *Client) CreateRoom(ctx context.Context, name, topic string, direct bool, invite []string, encrypted bool) (string, error) {
	body := map[string]any{
		"preset":    "private_chat",
		"is_direct": direct,
	}
	if name != "" {
		body["name"] = name
	}
	if topic != "" {
		body["topic"] = topic
	}
	if len(invite) > 0 {
		body["invite"] = invite
	}
	if encrypted {
		body["initial_state"] = []map[string]any{{
			"type": "m.room.encryption", "state_key": "",
			"content": map[string]any{"algorithm": "m.megolm.v1.aes-sha2"},
		}}
	}
	var out struct {
		RoomID string `json:"room_id"`
	}
	if err := c.do(ctx, http.MethodPost, apiPrefix+"/createRoom", body, &out); err != nil {
		return "", err
	}
	if out.RoomID == "" {
		return "", fmt.Errorf("创建房间响应缺少 room_id")
	}
	return out.RoomID, nil
}

// JoinRoom joins by room ID or alias. The server accepts aliases directly,
// so only the ID needs to be escaped as a single path segment.
func (c *Client) JoinRoom(ctx context.Context, roomIDOrAlias string) (string, error) {
	var out struct {
		RoomID string `json:"room_id"`
	}
	if err := c.do(ctx, http.MethodPost, apiPrefix+"/join/"+url.PathEscape(roomIDOrAlias),
		map[string]any{}, &out); err != nil {
		return "", err
	}
	if out.RoomID == "" {
		return "", fmt.Errorf("加入房间响应缺少 room_id")
	}
	return out.RoomID, nil
}

func (c *Client) LeaveRoom(ctx context.Context, roomID string) error {
	return c.do(ctx, http.MethodPost, roomPath(roomID)+"/leave", map[string]any{}, nil)
}

// InviteUser is the membership write used by the member/invite UI.
func (c *Client) InviteUser(ctx context.Context, roomID, userID string) error {
	return c.do(ctx, http.MethodPost, roomPath(roomID)+"/invite",
		map[string]any{"user_id": userID}, nil)
}

// KickUser changes membership to leave for another user.
func (c *Client) KickUser(ctx context.Context, roomID, userID, reason string) error {
	body := map[string]any{"user_id": userID}
	if reason != "" {
		body["reason"] = reason
	}
	return c.do(ctx, http.MethodPost, roomPath(roomID)+"/kick", body, nil)
}

// Redact removes an event. The returned event ID can be used to reconcile
// the local transcript if the /sync echo is slow.
func (c *Client) Redact(ctx context.Context, roomID, eventID, reason string) (string, error) {
	body := map[string]any{}
	if reason != "" {
		body["reason"] = reason
	}
	txn := "redact-" + url.PathEscape(eventID)
	var out struct {
		EventID string `json:"event_id"`
	}
	path := roomPath(roomID) + "/redact/" + url.PathEscape(eventID) + "/" + txn
	if err := c.do(ctx, http.MethodPut, path, body, &out); err != nil {
		return "", err
	}
	return out.EventID, nil
}

// SetTyping tells the server whether the local user is composing. EDU
// receivers should not treat this as a message, so it is a separate call.
func (c *Client) SetTyping(ctx context.Context, roomID string, typing bool, timeoutMS int) error {
	if timeoutMS <= 0 {
		timeoutMS = 8000
	}
	return c.do(ctx, http.MethodPut, roomPath(roomID)+"/typing/"+url.PathEscape(c.UserID),
		map[string]any{"typing": typing, "timeout": timeoutMS}, nil)
}

// Logout invalidates the access token on the server. Deleting the local
// session file alone leaves a live device behind.
func (c *Client) Logout(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, apiPrefix+"/logout", map[string]any{}, nil)
}

// LoginFlows lets the UI tell apart password-only servers from SSO ones.
func (c *Client) LoginFlows(ctx context.Context) ([]string, error) {
	var out struct {
		Flows []struct {
			Type string `json:"type"`
		} `json:"flows"`
	}
	if err := c.do(ctx, http.MethodGet, apiPrefix+"/login", nil, &out); err != nil {
		return nil, err
	}
	types := make([]string, 0, len(out.Flows))
	for _, f := range out.Flows {
		if f.Type != "" {
			types = append(types, f.Type)
		}
	}
	return types, nil
}

// PutAccountData writes global account data, e.g. m.direct or push rules.
func (c *Client) PutAccountData(ctx context.Context, eventType string, content any) error {
	if c.UserID == "" {
		return fmt.Errorf("尚未登录，无法写入账号数据")
	}
	return c.do(ctx, http.MethodPut, userPath(c.UserID)+"/account_data/"+url.PathEscape(eventType), content, nil)
}

// GetAccountData reads one global account data event.
func (c *Client) GetAccountData(ctx context.Context, eventType string) (json.RawMessage, error) {
	if c.UserID == "" {
		return nil, fmt.Errorf("尚未登录，无法读取账号数据")
	}
	var out json.RawMessage
	if err := c.do(ctx, http.MethodGet, userPath(c.UserID)+"/account_data/"+url.PathEscape(eventType), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// PutRoomAccountData writes per-room data such as m.fully_read or m.tag.
func (c *Client) PutRoomAccountData(ctx context.Context, roomID, eventType string, content any) error {
	return c.do(ctx, http.MethodPut, userPath(c.UserID)+"/rooms/"+url.PathEscape(roomID)+
		"/account_data/"+url.PathEscape(eventType), content, nil)
}

// RoomTags returns the tags of one room (m.tag account data).
func (c *Client) RoomTags(ctx context.Context, roomID string) (map[string]map[string]any, error) {
	var out struct {
		Tags map[string]map[string]any `json:"tags"`
	}
	err := c.do(ctx, http.MethodGet, userPath(c.UserID)+"/rooms/"+url.PathEscape(roomID)+"/tags", nil, &out)
	return out.Tags, err
}

func (c *Client) SetRoomTag(ctx context.Context, roomID, tag string, content map[string]any) error {
	if content == nil {
		content = map[string]any{}
	}
	return c.do(ctx, http.MethodPut, userPath(c.UserID)+"/rooms/"+url.PathEscape(roomID)+
		"/tags/"+url.PathEscape(tag), content, nil)
}

func (c *Client) DeleteRoomTag(ctx context.Context, roomID, tag string) error {
	return c.do(ctx, http.MethodDelete, userPath(c.UserID)+"/rooms/"+url.PathEscape(roomID)+
		"/tags/"+url.PathEscape(tag), nil, nil)
}

// SetPushRuleMute adds or removes a room-level override rule that suppresses
// notifications. Reading the whole m.push_rules and patching one rule keeps
// other rules (including server defaults) untouched.
func (c *Client) SetPushRuleMute(ctx context.Context, roomID string, muted bool) error {
	var rules struct {
		Global map[string]any `json:"global"`
	}
	if err := c.do(ctx, http.MethodGet, apiPrefix+"/pushrules/", nil, &rules); err != nil {
		return err
	}
	global := rules.Global
	if global == nil {
		global = map[string]any{}
	}
	override, _ := global["override"].([]any)
	ruleID := "mute." + roomID
	out := make([]any, 0, len(override)+1)
	found := false
	for _, raw := range override {
		r, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if id, _ := r["rule_id"].(string); id == ruleID {
			found = true
			if !muted {
				continue
			}
			out = append(out, r)
			continue
		}
		out = append(out, r)
	}
	if muted && !found {
		out = append(out, map[string]any{
			"rule_id":    ruleID,
			"default":    false,
			"enabled":    true,
			"conditions": []any{},
			"actions":    []any{"dont_notify"},
		})
	}
	global["override"] = out
	return c.do(ctx, http.MethodPut, apiPrefix+"/pushrules/", map[string]any{"global": global}, nil)
}

// PublicRoom is one row of the public room directory.
type PublicRoom struct {
	ID        string `json:"room_id"`
	Name      string `json:"name"`
	Topic     string `json:"topic"`
	Members   int    `json:"num_joined_members"`
	Avatar    string `json:"avatar_url"`
	WorldRead bool   `json:"world_readable"`
	GuestJoin bool   `json:"guest_can_join"`
	// RoomType is "m.space" for a space, empty for an ordinary room.
	RoomType string `json:"room_type"`
}

// PublicRooms lists the server (or a remote server) directory.
func (c *Client) PublicRooms(ctx context.Context, server, search string, limit int) ([]PublicRoom, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	body := map[string]any{"limit": limit}
	if search != "" {
		body["filter"] = map[string]any{"generic_search_term": search}
	}
	q := ""
	if server != "" {
		q = "?server=" + url.QueryEscape(server)
	}
	var out struct {
		Chunk []PublicRoom `json:"chunk"`
	}
	if err := c.do(ctx, http.MethodPost, apiPrefix+"/publicRooms"+q, body, &out); err != nil {
		return nil, err
	}
	return out.Chunk, nil
}

// Member describes one joined member from /joined_members.
type Member struct {
	UserID      string
	DisplayName string
	Avatar      string
}

// JoinedMembers is the authoritative member list; /sync with
// lazy_load_members only carries the members visible in the timeline.
func (c *Client) JoinedMembers(ctx context.Context, roomID string) ([]Member, error) {
	var out struct {
		Joined map[string]struct {
			DisplayName string `json:"display_name"`
			Avatar      string `json:"avatar_url"`
		} `json:"joined"`
	}
	if err := c.do(ctx, http.MethodGet, roomPath(roomID)+"/joined_members", nil, &out); err != nil {
		return nil, err
	}
	members := make([]Member, 0, len(out.Joined))
	for id, m := range out.Joined {
		members = append(members, Member{UserID: id, DisplayName: m.DisplayName, Avatar: m.Avatar})
	}
	return members, nil
}

// Profile reads a user's global display name and avatar.
func (c *Client) Profile(ctx context.Context, userID string) (string, string, error) {
	var out struct {
		DisplayName string `json:"displayname"`
		Avatar      string `json:"avatar_url"`
	}
	if err := c.do(ctx, http.MethodGet, apiPrefix+"/profile/"+url.PathEscape(userID), nil, &out); err != nil {
		return "", "", err
	}
	return out.DisplayName, out.Avatar, nil
}

// GetPresence reads one user's presence state. Presence is excluded from the
// /sync filter, so it is fetched lazily only for the detail pane.
func (c *Client) GetPresence(ctx context.Context, userID string) (string, error) {
	var out struct {
		Presence string `json:"presence"`
	}
	if err := c.do(ctx, http.MethodGet, apiPrefix+"/presence/"+url.PathEscape(userID)+"/status", nil, &out); err != nil {
		return "", err
	}
	return out.Presence, nil
}

// SendState puts a state event. Used for room name/topic/encryption changes.
func (c *Client) SendState(ctx context.Context, roomID, eventType, stateKey string, content any) (string, error) {
	var out struct {
		EventID string `json:"event_id"`
	}
	path := roomPath(roomID) + "/state/" + url.PathEscape(eventType)
	if stateKey != "" {
		path += "/" + url.PathEscape(stateKey)
	}
	if err := c.doWithRateLimit(ctx, http.MethodPut, path, content, &out, maxSendRetries); err != nil {
		return "", err
	}
	return out.EventID, nil
}

// SearchUsers queries the user directory for invite autocompletion.
func (c *Client) SearchUsers(ctx context.Context, term string, limit int) ([]Member, error) {
	if strings.TrimSpace(term) == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	var out struct {
		Results []struct {
			UserID      string `json:"user_id"`
			DisplayName string `json:"display_name"`
			Avatar      string `json:"avatar_url"`
		} `json:"results"`
	}
	body := map[string]any{"search_term": term, "limit": limit}
	if err := c.do(ctx, http.MethodPost, apiPrefix+"/user_directory/search", body, &out); err != nil {
		return nil, err
	}
	members := make([]Member, 0, len(out.Results))
	for _, r := range out.Results {
		members = append(members, Member{UserID: r.UserID, DisplayName: r.DisplayName, Avatar: r.Avatar})
	}
	return members, nil
}
