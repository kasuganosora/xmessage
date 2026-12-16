package matrix

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
)

// Room governance endpoints: power levels, join rules, visibility, aliases,
// spaces, upgrades and knocking. Together with the state events folded by
// Store they cover the admin half of a group chat.

// RoomCreateOptions is the full /createRoom body. CreateRoom keeps its old
// signature for simple callers; the UI uses CreateRoomEx so a room can be
// created as public, as a space, or with explicit initial power levels.
type RoomCreateOptions struct {
	Name       string
	Topic      string
	Direct     bool
	Encrypted  bool
	Invite     []string
	Preset     string // private_chat / trusted_private_chat / public_chat
	Visibility string // private / public
	Space      bool
	Power      *PowerLevels
}

const (
	dirRoomPath = apiPrefix + "/directory/room/"
	dirListPath = apiPrefix + "/directory/list/room/"
)

func (c *Client) CreateRoomEx(ctx context.Context, opt RoomCreateOptions) (string, error) {
	body := map[string]any{
		"preset":    "private_chat",
		"is_direct": opt.Direct,
	}
	if opt.Preset != "" {
		body["preset"] = opt.Preset
	}
	if opt.Name != "" {
		body["name"] = opt.Name
	}
	if opt.Topic != "" {
		body["topic"] = opt.Topic
	}
	if len(opt.Invite) > 0 {
		body["invite"] = opt.Invite
	}
	if opt.Visibility != "" {
		body["visibility"] = opt.Visibility
	}
	if opt.Space {
		body["creation_content"] = map[string]any{"type": "m.space"}
	}
	var initial []map[string]any
	if opt.Encrypted {
		initial = append(initial, map[string]any{
			"type": "m.room.encryption", "state_key": "",
			"content": map[string]any{"algorithm": "m.megolm.v1.aes-sha2"},
		})
	}
	if opt.Power != nil {
		initial = append(initial, map[string]any{
			"type": "m.room.power_levels", "state_key": "", "content": *opt.Power,
		})
	}
	if len(initial) > 0 {
		body["initial_state"] = initial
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

// RoomState reads the complete current state of a room. /sync only carries
// changes and lazy state for rooms that appear in that response, so settings
// screens need this explicit snapshot.
func (c *Client) RoomState(ctx context.Context, roomID string) ([]Event, error) {
	var out []Event
	if err := c.do(ctx, http.MethodGet, roomPath(roomID)+"/state", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) RoomPowerLevels(ctx context.Context, roomID string) (PowerLevels, error) {
	raw, err := c.GetRoomState(ctx, roomID, "m.room.power_levels", "")
	if err != nil {
		return PowerLevels{}, err
	}
	return parsePowerLevels(raw), nil
}

// parsePowerLevels applies the server defaults for every omitted field. A
// zero-valued map is valid (nobody has a custom level), so callers must not
// treat an empty result as "no data".
func parsePowerLevels(raw json.RawMessage) PowerLevels {
	out := DefaultPowerLevels()
	if len(raw) == 0 {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	if out.Events == nil {
		out.Events = map[string]int{}
	}
	if out.Users == nil {
		out.Users = map[string]int{}
	}
	if out.Notifications == nil {
		out.Notifications = map[string]int{}
	}
	return out
}

// SetPowerLevels writes the whole content: the API has no patch operation,
// so callers must read-modify-write.
func (c *Client) SetPowerLevels(ctx context.Context, roomID string, pl PowerLevels) error {
	_, err := c.SendState(ctx, roomID, "m.room.power_levels", "", pl)
	return err
}

func (c *Client) SetJoinRules(ctx context.Context, roomID, rule string) error {
	return c.SetJoinRulesAllowed(ctx, roomID, rule, nil)
}

// SetJoinRulesAllowed writes the join rule together with the `allowed` list
// required by restricted / knock_restricted rooms. Each entry is an object
// with a room_id; sending a bare string list is rejected by the server.
func (c *Client) SetJoinRulesAllowed(ctx context.Context, roomID, rule string, allowed []string) error {
	content := map[string]any{"join_rule": rule}
	if len(allowed) > 0 {
		list := make([]map[string]any, 0, len(allowed))
		for _, id := range allowed {
			if id != "" {
				list = append(list, map[string]any{"room_id": id})
			}
		}
		content["allowed"] = list
	}
	_, err := c.SendState(ctx, roomID, "m.room.join_rules", "", content)
	return err
}

// JoinRules reads the current join rule and its restricted-space allowlist.
func (c *Client) JoinRules(ctx context.Context, roomID string) (string, []string, error) {
	raw, err := c.GetRoomState(ctx, roomID, "m.room.join_rules", "")
	if err != nil {
		return "", nil, err
	}
	var out struct {
		Rule    string            `json:"join_rule"`
		Allowed []json.RawMessage `json:"allowed"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", nil, err
	}
	ids := make([]string, 0, len(out.Allowed))
	for _, entry := range out.Allowed {
		var a struct {
			RoomID string `json:"room_id"`
		}
		if json.Unmarshal(entry, &a) == nil && a.RoomID != "" {
			ids = append(ids, a.RoomID)
		}
	}
	return out.Rule, ids, nil
}

func (c *Client) SetHistoryVisibility(ctx context.Context, roomID, visibility string) error {
	_, err := c.SendState(ctx, roomID, "m.room.history_visibility", "",
		map[string]any{"history_visibility": visibility})
	return err
}

func (c *Client) SetGuestAccess(ctx context.Context, roomID, access string) error {
	_, err := c.SendState(ctx, roomID, "m.room.guest_access", "",
		map[string]any{"guest_access": access})
	return err
}

// SetCanonicalAlias publishes the room's primary alias and its alternatives.
func (c *Client) SetCanonicalAlias(ctx context.Context, roomID, alias string, alts []string) error {
	body := map[string]any{"alias": alias}
	if len(alts) > 0 {
		body["alt_aliases"] = alts
	}
	_, err := c.SendState(ctx, roomID, "m.room.canonical_alias", "", body)
	return err
}

func (c *Client) SetSpaceParent(ctx context.Context, roomID, parent string, via []string) error {
	content := map[string]any{}
	if len(via) > 0 {
		content["via"] = via
	}
	_, err := c.SendState(ctx, roomID, "m.space.parent", parent, content)
	return err
}

func (c *Client) SetSpaceChild(ctx context.Context, roomID, child string, via []string) error {
	content := map[string]any{}
	if len(via) > 0 {
		content["via"] = via
	}
	_, err := c.SendState(ctx, roomID, "m.space.child", child, content)
	return err
}

// DirectoryVisibility reads whether the room is listed in the public directory.
func (c *Client) DirectoryVisibility(ctx context.Context, roomID string) (string, error) {
	var out struct {
		Visibility string `json:"visibility"`
	}
	if err := c.do(ctx, http.MethodGet, dirListPath+url.PathEscape(roomID), nil, &out); err != nil {
		return "", err
	}
	return out.Visibility, nil
}

func (c *Client) SetDirectoryVisibility(ctx context.Context, roomID, visibility string) error {
	return c.do(ctx, http.MethodPut, dirListPath+url.PathEscape(roomID),
		map[string]any{"visibility": visibility}, nil)
}

func (c *Client) ResolveAlias(ctx context.Context, alias string) (string, error) {
	var out struct {
		RoomID string `json:"room_id"`
	}
	if err := c.do(ctx, http.MethodGet, dirRoomPath+url.PathEscape(alias), nil, &out); err != nil {
		return "", err
	}
	if out.RoomID == "" {
		return "", fmt.Errorf("别名解析响应缺少 room_id")
	}
	return out.RoomID, nil
}

func (c *Client) SetAlias(ctx context.Context, alias, roomID string) error {
	return c.do(ctx, http.MethodPut, dirRoomPath+url.PathEscape(alias),
		map[string]any{"room_id": roomID}, nil)
}

func (c *Client) DeleteAlias(ctx context.Context, alias string) error {
	return c.do(ctx, http.MethodDelete, dirRoomPath+url.PathEscape(alias), nil, nil)
}

// HierarchyRoom is one entry of a space's /hierarchy response.
type HierarchyRoom struct {
	RoomID         string `json:"room_id"`
	Name           string `json:"name"`
	Topic          string `json:"topic"`
	Avatar         string `json:"avatar_url"`
	CanonicalAlias string `json:"canonical_alias"`
	NumMembers     int    `json:"num_joined_members"`
	RoomType       string `json:"room_type"`
}

type hierarchyPage struct {
	Rooms     []HierarchyRoom `json:"rooms"`
	NextBatch string          `json:"next_batch"`
}

// RoomHierarchy walks a space's child rooms, following next_batch until the
// server has no more pages (bounded so a hostile server cannot loop forever).
func (c *Client) RoomHierarchy(ctx context.Context, roomID string, maxPages int) ([]HierarchyRoom, error) {
	if maxPages <= 0 {
		maxPages = 5
	}
	var all []HierarchyRoom
	since := ""
	for i := 0; i < maxPages; i++ {
		// MSC2946 was stabilised under /_matrix/client/v1, not the v3
		// prefix used by the rest of the room endpoints.
		path := "/_matrix/client/v1/rooms/" + url.PathEscape(roomID) + "/hierarchy"
		if since != "" {
			path += "?from=" + url.QueryEscape(since)
		}
		var page hierarchyPage
		if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Rooms...)
		if page.NextBatch == "" {
			break
		}
		since = page.NextBatch
	}
	return all, nil
}

func (c *Client) UpgradeRoom(ctx context.Context, roomID, version string) (string, error) {
	body := map[string]any{}
	if version != "" {
		body["new_version"] = version
	}
	var out struct {
		Replacement string `json:"replacement_room"`
	}
	if err := c.do(ctx, http.MethodPost, roomPath(roomID)+"/upgrade", body, &out); err != nil {
		return "", err
	}
	if out.Replacement == "" {
		return "", fmt.Errorf("升级房间响应缺少 replacement_room")
	}
	return out.Replacement, nil
}

// RoomVersions lists the versions the homeserver can create. /capabilities
// is unauthenticated on some servers but ours always sends the token.
func (c *Client) RoomVersions(ctx context.Context) ([]string, string, error) {
	var out struct {
		Capabilities struct {
			Versions struct {
				Default   string            `json:"default"`
				Available map[string]string `json:"available"`
			} `json:"m.room_versions"`
		} `json:"capabilities"`
	}
	if err := c.do(ctx, http.MethodGet, apiPrefix+"/capabilities", nil, &out); err != nil {
		return nil, "", err
	}
	v := out.Capabilities.Versions
	keys := make([]string, 0, len(v.Available))
	for k := range v.Available {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys, v.Default, nil
}

func (c *Client) KnockRoom(ctx context.Context, roomIDOrAlias string) (string, error) {
	var out struct {
		RoomID string `json:"room_id"`
	}
	if err := c.do(ctx, http.MethodPost, apiPrefix+"/knock/"+url.PathEscape(roomIDOrAlias),
		map[string]any{}, &out); err != nil {
		return "", err
	}
	if out.RoomID == "" {
		return "", fmt.Errorf("申请加入响应缺少 room_id")
	}
	return out.RoomID, nil
}

// RoomBans reads the banned members from the full state, since /sync only
// delivers membership events that changed during that window.
func (c *Client) RoomBans(ctx context.Context, roomID string) ([]Member, error) {
	events, err := c.RoomState(ctx, roomID)
	if err != nil {
		return nil, err
	}
	var out []Member
	for _, ev := range events {
		if ev.Type != "m.room.member" || ev.StateKey == nil {
			continue
		}
		if ev.stringField("membership") != "ban" {
			continue
		}
		out = append(out, Member{
			UserID:      *ev.StateKey,
			DisplayName: ev.stringField("displayname"),
			Avatar:      ev.stringField("avatar_url"),
		})
	}
	return out, nil
}
