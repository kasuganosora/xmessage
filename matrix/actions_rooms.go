package matrix

import (
	"context"
	"fmt"
	"strings"
)

// Room governance actions. The UI only calls Session, never Client, so every
// write can check local power levels first and keep Store in step.

func (s *Session) myUserID() string {
	if s.Client != nil {
		return s.Client.UserID
	}
	if s.Store != nil {
		return s.Store.Snapshot().UserID
	}
	return ""
}

// CanManage reports whether the current user may perform a governance
// action. "state" checks state_default; a concrete event type checks its
// per-type threshold; "invite"/"kick"/"ban"/"redact" use their own fields.
func (s *Session) CanManage(roomID, action string) bool {
	if s.Store == nil {
		return false
	}
	r, ok := s.Store.RoomByID(roomID)
	if !ok {
		return false
	}
	me := s.myUserID()
	if me == "" {
		return false
	}
	level := r.EffectivePower(me)
	switch action {
	case "invite", "kick", "ban", "redact":
		return r.Power.Allowed(level, action)
	default:
		return r.Power.AllowedState(level, action)
	}
}

func (s *Session) effectivePower(roomID string) int {
	if s.Store == nil {
		return 0
	}
	r, ok := s.Store.RoomByID(roomID)
	if !ok {
		return 0
	}
	return r.EffectivePower(s.myUserID())
}

// LoadRoomSettings fetches the authoritative state snapshot for the settings
// screen. /sync only delivers changed state events, so a long-lived client
// can be missing power levels or join rules for an old room.
func (s *Session) LoadRoomSettings(ctx context.Context, roomID string) (Room, error) {
	if err := s.requireClient(); err != nil {
		return Room{}, err
	}
	evs, err := s.Client.RoomState(ctx, roomID)
	if err != nil {
		return Room{}, err
	}
	s.Store.ApplyRoomState(roomID, evs)
	if vis, err := s.Client.DirectoryVisibility(ctx, roomID); err == nil {
		s.Store.SetRoomPublished(roomID, vis == "public")
	}
	r, ok := s.Store.RoomByID(roomID)
	if !ok {
		return Room{}, fmt.Errorf("房间不在本地列表中")
	}
	return r, nil
}

func (s *Session) RoomStateEvents(ctx context.Context, roomID string) ([]Event, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	evs, err := s.Client.RoomState(ctx, roomID)
	if err != nil {
		return nil, err
	}
	s.Store.ApplyRoomState(roomID, evs)
	return evs, nil
}

func (s *Session) RoomPowerLevels(ctx context.Context, roomID string) (PowerLevels, error) {
	if err := s.requireClient(); err != nil {
		return PowerLevels{}, err
	}
	return s.Client.RoomPowerLevels(ctx, roomID)
}

// SetUserPower changes one user's level with a read-modify-write of
// m.room.power_levels. The homeserver also enforces these rules; checking
// locally turns a confusing M_FORBIDDEN into a clear message.
func (s *Session) SetUserPower(ctx context.Context, roomID, userID string, level int) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	me := s.myUserID()
	pl, err := s.Client.RoomPowerLevels(ctx, roomID)
	if err != nil {
		return err
	}
	mine := s.effectivePower(roomID)
	targetPower := pl.UserLevel(userID)
	if r, ok := s.Store.RoomByID(roomID); ok {
		targetPower = r.EffectivePower(userID)
	}
	if !pl.AllowedState(mine, "m.room.power_levels") || level > mine {
		return fmt.Errorf("不能把成员权限设得高于自己的权限")
	}
	if userID != me && targetPower >= mine {
		return fmt.Errorf("不能修改同级或更高权限的成员")
	}
	if pl.Users == nil {
		pl.Users = map[string]int{}
	}
	if level == pl.UsersDefault {
		delete(pl.Users, userID)
	} else {
		pl.Users[userID] = level
	}
	if err := s.Client.SetPowerLevels(ctx, roomID, pl); err != nil {
		return err
	}
	s.Store.SetRoomPower(roomID, pl)
	return nil
}

// UpdatePowerThreshold changes one scalar threshold (ban/kick/invite/redact/
// state_default/events_default/users_default) or a per-event override.
func (s *Session) UpdatePowerThreshold(ctx context.Context, roomID, key string, level int) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	pl, err := s.Client.RoomPowerLevels(ctx, roomID)
	if err != nil {
		return err
	}
	mine := s.effectivePower(roomID)
	if !pl.AllowedState(mine, "m.room.power_levels") || level > mine {
		return fmt.Errorf("不能把权限门槛设得高于自己的权限")
	}
	switch key {
	case "ban":
		pl.Ban = level
	case "kick":
		pl.Kick = level
	case "invite":
		pl.Invite = level
	case "redact":
		pl.Redact = level
	case "state_default":
		pl.StateDefault = level
	case "events_default":
		pl.EventsDefault = level
	case "users_default":
		pl.UsersDefault = level
	default:
		if !strings.HasPrefix(key, "m.") {
			return fmt.Errorf("未知的权限项")
		}
		if pl.Events == nil {
			pl.Events = map[string]int{}
		}
		pl.Events[key] = level
	}
	if err := s.Client.SetPowerLevels(ctx, roomID, pl); err != nil {
		return err
	}
	s.Store.SetRoomPower(roomID, pl)
	return nil
}

// WriteRoomState is the guarded common path for the state writes that do not
// need a read-modify-write of their own content.
func (s *Session) WriteRoomState(ctx context.Context, roomID, eventType string, write func() error) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	if !s.CanManage(roomID, eventType) {
		return fmt.Errorf("当前账号权限不足，无法修改该房间设置")
	}
	return write()
}

func (s *Session) SetJoinRule(ctx context.Context, roomID, rule string) error {
	return s.WriteRoomState(ctx, roomID, "m.room.join_rules", func() error {
		return s.Client.SetJoinRules(ctx, roomID, rule)
	})
}

// SetJoinRuleAllowed writes a restricted join rule with an explicit list of
// spaces whose members may join. Changing the rule to a non-restricted value
// must drop the list, otherwise the server keeps stale allowed entries.
func (s *Session) SetJoinRuleAllowed(ctx context.Context, roomID, rule string, allowed []string) error {
	if rule != "restricted" && rule != "knock_restricted" {
		allowed = nil
	}
	if (rule == "restricted" || rule == "knock_restricted") && len(allowed) == 0 {
		return fmt.Errorf("受限加入方式至少需要一个允许的空间")
	}
	return s.WriteRoomState(ctx, roomID, "m.room.join_rules", func() error {
		return s.Client.SetJoinRulesAllowed(ctx, roomID, rule, allowed)
	})
}

func (s *Session) JoinRules(ctx context.Context, roomID string) (string, []string, error) {
	if err := s.requireClient(); err != nil {
		return "", nil, err
	}
	return s.Client.JoinRules(ctx, roomID)
}

func (s *Session) SetHistoryVisibility(ctx context.Context, roomID, visibility string) error {
	return s.WriteRoomState(ctx, roomID, "m.room.history_visibility", func() error {
		return s.Client.SetHistoryVisibility(ctx, roomID, visibility)
	})
}

func (s *Session) SetGuestAccess(ctx context.Context, roomID, access string) error {
	return s.WriteRoomState(ctx, roomID, "m.room.guest_access", func() error {
		return s.Client.SetGuestAccess(ctx, roomID, access)
	})
}

func (s *Session) SetCanonicalAlias(ctx context.Context, roomID, alias string, alts []string) error {
	return s.WriteRoomState(ctx, roomID, "m.room.canonical_alias", func() error {
		return s.Client.SetCanonicalAlias(ctx, roomID, alias, alts)
	})
}

func (s *Session) SetRoomDirectoryVisibility(ctx context.Context, roomID, visibility string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	if err := s.Client.SetDirectoryVisibility(ctx, roomID, visibility); err != nil {
		return err
	}
	s.Store.SetRoomPublished(roomID, visibility == "public")
	return nil
}

func (s *Session) RoomDirectoryVisibility(ctx context.Context, roomID string) (string, error) {
	if err := s.requireClient(); err != nil {
		return "", err
	}
	return s.Client.DirectoryVisibility(ctx, roomID)
}

func (s *Session) CreateRoomWithOptions(ctx context.Context, opt RoomCreateOptions) (string, error) {
	if err := s.requireClient(); err != nil {
		return "", err
	}
	id, err := s.Client.CreateRoomEx(ctx, opt)
	if err != nil {
		return "", err
	}
	s.Store.EnsureRooms([]string{id})
	return id, nil
}

func (s *Session) RoomBans(ctx context.Context, roomID string) ([]Member, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	return s.Client.RoomBans(ctx, roomID)
}

func (s *Session) SpaceHierarchy(ctx context.Context, roomID string) ([]HierarchyRoom, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	return s.Client.RoomHierarchy(ctx, roomID, 5)
}

func (s *Session) UpgradeRoom(ctx context.Context, roomID, version string) (string, error) {
	if err := s.requireClient(); err != nil {
		return "", err
	}
	return s.Client.UpgradeRoom(ctx, roomID, version)
}

func (s *Session) RoomVersions(ctx context.Context) ([]string, string, error) {
	if err := s.requireClient(); err != nil {
		return nil, "", err
	}
	return s.Client.RoomVersions(ctx)
}

func (s *Session) KnockRoom(ctx context.Context, roomIDOrAlias string) (string, error) {
	if err := s.requireClient(); err != nil {
		return "", err
	}
	return s.Client.KnockRoom(ctx, roomIDOrAlias)
}

func (s *Session) PublishAlias(ctx context.Context, alias, roomID string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	if !s.CanManage(roomID, "m.room.canonical_alias") {
		return fmt.Errorf("当前账号权限不足，无法设置房间别名")
	}
	return s.Client.SetAlias(ctx, alias, roomID)
}

func (s *Session) RemoveAlias(ctx context.Context, alias string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.DeleteAlias(ctx, alias)
}

func (s *Session) ResolveAlias(ctx context.Context, alias string) (string, error) {
	if err := s.requireClient(); err != nil {
		return "", err
	}
	return s.Client.ResolveAlias(ctx, alias)
}

func (s *Session) SetSpaceChild(ctx context.Context, roomID, child string, via []string) error {
	return s.WriteRoomState(ctx, roomID, "m.space.child", func() error {
		return s.Client.SetSpaceChild(ctx, roomID, child, via)
	})
}

func (s *Session) SetSpaceParent(ctx context.Context, roomID, parent string, via []string) error {
	return s.WriteRoomState(ctx, roomID, "m.space.parent", func() error {
		return s.Client.SetSpaceParent(ctx, roomID, parent, via)
	})
}
