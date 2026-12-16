package matrix

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// /relations was stabilised in Matrix 1.10 under the v1 prefix. Older
// servers only expose the v3 unstable path (MSC2675); newer ones (Synapse
// 1.167, for one) reject the v3 path with M_UNRECOGNIZED.
const relationsPrefix = "/_matrix/client/v1"

// Second wave of Client-Server endpoints: invitation handling, moderation,
// event lookup, relation aggregation and writable profile/room state.
// These all go through do() so auth, error decoding and size limits stay in
// one place.

// ForgetRoom removes a left room from the server's remember list. Without it
// a rejected invitation keeps coming back in /sync.
func (c *Client) ForgetRoom(ctx context.Context, roomID string) error {
	return c.do(ctx, http.MethodPost, roomPath(roomID)+"/forget", map[string]any{}, nil)
}

func (c *Client) BanUser(ctx context.Context, roomID, userID, reason string) error {
	body := map[string]any{"user_id": userID}
	if reason != "" {
		body["reason"] = reason
	}
	return c.do(ctx, http.MethodPost, roomPath(roomID)+"/ban", body, nil)
}

func (c *Client) UnbanUser(ctx context.Context, roomID, userID string) error {
	return c.do(ctx, http.MethodPost, roomPath(roomID)+"/unban",
		map[string]any{"user_id": userID}, nil)
}

// ReportEvent reports one event to the server's moderation queue. A negative
// score stands for a strongly abusive report.
func (c *Client) ReportEvent(ctx context.Context, roomID, eventID, reason string, score int) error {
	if eventID == "" || strings.HasPrefix(eventID, "local:") {
		return fmt.Errorf("该消息尚未同步到服务器，无法举报")
	}
	body := map[string]any{"reason": reason, "score": score}
	return c.do(ctx, http.MethodPost, roomPath(roomID)+"/report/"+url.PathEscape(eventID), body, nil)
}

// GetEvent reads a single event by ID. Used to show the original body of an
// edited or redacted row when it is not in the retained transcript.
func (c *Client) GetEvent(ctx context.Context, roomID, eventID string) (Event, error) {
	var ev Event
	err := c.do(ctx, http.MethodGet, roomPath(roomID)+"/event/"+url.PathEscape(eventID), nil, &ev)
	return ev, err
}

// EventContext is the /context response: events around one anchor event plus
// the state at that point. Search results jump to a message through it.
type EventContext struct {
	Start        string  `json:"start"`
	End          string  `json:"end"`
	EventsBefore []Event `json:"events_before"`
	Event        Event   `json:"event"`
	EventsAfter  []Event `json:"events_after"`
	State        []Event `json:"state"`
}

func (c *Client) Context(ctx context.Context, roomID, eventID string, limit int) (*EventContext, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	var out EventContext
	path := roomPath(roomID) + "/context/" + url.PathEscape(eventID) + "?" + q.Encode()
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RelationsPage is one page of /relations. m.replace gives the edit history
// of a message, m.annotation its reactions, m.thread the replies to a root.
type RelationsPage struct {
	Chunk     []Event `json:"chunk"`
	NextBatch string  `json:"next_batch"`
	PrevBatch string  `json:"prev_batch"`
}

func (c *Client) Relations(ctx context.Context, roomID, eventID, relType, from, to, dir string, limit int) (*RelationsPage, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if dir != "" {
		q.Set("dir", dir)
	}
	if from != "" {
		q.Set("from", from)
	}
	if to != "" {
		q.Set("to", to)
	}
	// roomPath() carries the v3 prefix; rebuild the same suffix on v1.
	suffix := strings.TrimPrefix(roomPath(roomID), apiPrefix) +
		"/relations/" + url.PathEscape(eventID)
	if relType != "" {
		suffix += "/" + url.PathEscape(relType)
	}
	suffix += "?" + q.Encode()
	var out RelationsPage
	err := c.do(ctx, http.MethodGet, relationsPrefix+suffix, nil, &out)
	if err != nil && isUnrecognized(err) {
		err = c.do(ctx, http.MethodGet, apiPrefix+suffix, nil, &out)
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func isUnrecognized(err error) bool {
	var m *MatrixError
	return errors.As(err, &m) && m.Code == "M_UNRECOGNIZED"
}

// PublicRoomsPage is a pageable public room directory result.
type PublicRoomsPage struct {
	Chunk    []PublicRoom `json:"chunk"`
	Next     string       `json:"next_batch"`
	Prev     string       `json:"prev_batch"`
	Estimate int          `json:"total_room_count_estimate"`
}

// DirectoryQuery is the full filter set for /publicRooms. RoomType is one of
// "" (all), "m.space" (spaces only) or "room" (ordinary rooms only). The
// Matrix filter uses room_types: [null] for ordinary rooms, so the JSON value
// must be an explicit null rather than an empty string.
type DirectoryQuery struct {
	Server   string
	Search   string
	Since    string
	Limit    int
	RoomType string
}

func (q DirectoryQuery) Normalized() DirectoryQuery {
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 20
	}
	if q.RoomType != "m.space" && q.RoomType != "room" {
		q.RoomType = ""
	}
	q.Server = strings.TrimSpace(q.Server)
	q.Search = strings.TrimSpace(q.Search)
	return q
}

func (q DirectoryQuery) filterBody() map[string]any {
	body := map[string]any{"limit": q.Limit}
	filter := map[string]any{}
	if q.Search != "" {
		filter["generic_search_term"] = q.Search
	}
	switch q.RoomType {
	case "m.space":
		filter["room_types"] = []any{"m.space"}
	case "room":
		filter["room_types"] = []any{nil}
	}
	if len(filter) > 0 {
		body["filter"] = filter
	}
	return body
}

// PublicRoomsFiltered applies server, keyword, room type and page size in one
// request. Keeping them in one body matters: room_types and
// generic_search_term are both fields of the same filter object.
func (c *Client) PublicRoomsFiltered(ctx context.Context, query DirectoryQuery) (*PublicRoomsPage, error) {
	q := query.Normalized()
	values := url.Values{}
	if q.Server != "" {
		values.Set("server", q.Server)
	}
	if q.Since != "" {
		values.Set("since", q.Since)
	}
	path := apiPrefix + "/publicRooms"
	if len(values) > 0 {
		path += "?" + values.Encode()
	}
	var out PublicRoomsPage
	if err := c.do(ctx, http.MethodPost, path, q.filterBody(), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PublicRoomsPaged is the paginated form of PublicRooms. `since` is the
// next_batch token of the previous page.
func (c *Client) PublicRoomsPaged(ctx context.Context, server, search, since string, limit int) (*PublicRoomsPage, error) {
	return c.PublicRoomsFiltered(ctx, DirectoryQuery{
		Server: server, Search: search, Since: since, Limit: limit,
	})
}

// SetDisplayName / SetAvatarURL / SetPresence write the local user's own
// profile. The server restricts these to the authenticated user.
func (c *Client) SetDisplayName(ctx context.Context, userID, name string) error {
	return c.doWithRateLimit(ctx, http.MethodPut,
		apiPrefix+"/profile/"+url.PathEscape(userID)+"/displayname",
		map[string]any{"displayname": name}, nil, maxSendRetries)
}

func (c *Client) SetAvatarURL(ctx context.Context, userID, uri string) error {
	return c.doWithRateLimit(ctx, http.MethodPut,
		apiPrefix+"/profile/"+url.PathEscape(userID)+"/avatar_url",
		map[string]any{"avatar_url": uri}, nil, maxSendRetries)
}

func (c *Client) SetPresence(ctx context.Context, userID, presence, status string) error {
	body := map[string]any{"presence": presence}
	if status != "" {
		body["status_msg"] = status
	}
	return c.doWithRateLimit(ctx, http.MethodPut,
		apiPrefix+"/presence/"+url.PathEscape(userID)+"/status", body, nil, maxSendRetries)
}

// GetRoomState reads one state event's content.
func (c *Client) GetRoomState(ctx context.Context, roomID, eventType, stateKey string) (json.RawMessage, error) {
	path := roomPath(roomID) + "/state/" + url.PathEscape(eventType)
	if stateKey != "" {
		path += "/" + url.PathEscape(stateKey)
	}
	var out json.RawMessage
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// RoomPinnedEvents reads the m.room.pinned_events state content.
func (c *Client) RoomPinnedEvents(ctx context.Context, roomID string) ([]string, error) {
	raw, err := c.GetRoomState(ctx, roomID, "m.room.pinned_events", "")
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	var out struct {
		Pinned []string `json:"pinned"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return nil, nil
	}
	return out.Pinned, nil
}

// SetPinnedEvents writes the whole pinned list; the API has no per-event
// add/remove, so callers read-modify-write under their own retry policy.
func (c *Client) SetPinnedEvents(ctx context.Context, roomID string, ids []string) error {
	if ids == nil {
		ids = []string{}
	}
	_, err := c.SendState(ctx, roomID, "m.room.pinned_events", "",
		map[string]any{"pinned": ids})
	return err
}

func (c *Client) SetRoomTopic(ctx context.Context, roomID, topic string) error {
	_, err := c.SendState(ctx, roomID, "m.room.topic", "", map[string]any{"topic": topic})
	return err
}

func (c *Client) SetRoomAvatar(ctx context.Context, roomID, uri string) error {
	_, err := c.SendState(ctx, roomID, "m.room.avatar", "", map[string]any{"url": uri})
	return err
}

// EnableEncryption is a one-way room state transition, exactly like the
// server-side one: removing m.room.encryption is not allowed by the spec.
func (c *Client) EnableEncryption(ctx context.Context, roomID string) error {
	_, err := c.SendState(ctx, roomID, "m.room.encryption", "",
		map[string]any{"algorithm": "m.megolm.v1.aes-sha2"})
	return err
}
