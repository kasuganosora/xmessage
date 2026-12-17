package panel

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"matrix-client/matrix"
)

// Room settings sheet. Every governance write goes through Session, which
// checks the local power levels first; rows that the current user cannot
// use are labelled instead of silently failing with M_FORBIDDEN.

func (c *Controller) govAllowed(eventType string) bool {
	return c.session != nil && !c.demo && c.session.CanManage(c.selected, eventType)
}

func (c *Controller) govUserID() string {
	if c.store == nil {
		return ""
	}
	return c.store.Snapshot().UserID
}

func (c *Controller) govLabel(eventType string) string {
	if c.govAllowed(eventType) {
		return "可修改"
	}
	return "需要更高权限"
}

func (c *Controller) openRoomSettings() {
	if c.session == nil || c.demo {
		c.showToast("房间设置需要连接 homeserver")
		return
	}
	room := c.selected
	if room == "" {
		c.showToast("先选择一个房间")
		return
	}
	c.openList("房间设置", []overlayRow{{Key: "hint", Label: "正在读取房间状态…"}})
	epoch := c.ovEpoch()
	go func() {
		r, err := c.session.LoadRoomSettings(c.ctx, room)
		if err != nil {
			c.toastAsync("读取房间设置失败：" + err.Error())
			return
		}
		c.publishUI(epoch, func() { c.setOverlayRows(c.settingsRows(r)) })
	}()
}

func (c *Controller) settingsRows(r matrix.Room) []overlayRow {
	me := c.govUserID()
	level := r.Power.UserLevel(me)
	rows := []overlayRow{
		{Key: "hint", Label: "房间设置 · " + r.Name,
			Sub: fmt.Sprintf("我的权限 %d · %s · 房间版本 %s", level,
				joinRuleText(r.JoinRule), nonEmpty(r.RoomVersion, "1"))},
		{Key: "gov:permissions", Label: "权限与管理员", Sub: "成员等级、各项操作门槛"},
		{Key: "gov:joinrule", Label: "加入方式", Sub: "当前 " + joinRuleText(r.JoinRule) + " · " + c.govLabel("m.room.join_rules")},
		{Key: "gov:allowed", Label: "受限空间名单", Sub: "当前 " + itoa(len(r.AllowedSpaces)) + " 个空间可授权加入"},
		{Key: "gov:spaces", Label: "空间层级批量管理", Sub: "一次添加 / 移除多个父子房间"},
		{Key: "gov:history", Label: "历史消息可见范围", Sub: "当前 " + historyText(r.HistoryVisibility) + " · " + c.govLabel("m.room.history_visibility")},
		{Key: "gov:guest", Label: "访客访问", Sub: "当前 " + guestText(r.GuestAccess) + " · " + c.govLabel("m.room.guest_access")},
		{Key: "gov:directory", Label: "公开目录", Sub: map[bool]string{true: "已发布到公开目录", false: "未发布"}[r.Published]},
		{Key: "gov:alias", Label: "房间别名", Sub: "主别名 " + nonEmpty(r.CanonicalAlias, "（无）")},
		{Key: "gov:avatar", Label: "设置房间头像", Sub: "输入框填 mxc:// 地址 · " + c.govLabel("m.room.avatar")},
		{Key: "gov:tags", Label: "房间标签", Sub: "查看本房间的 account_data 标签"},
		{Key: "gov:bans", Label: "封禁列表", Sub: "查看并解除封禁"},
		{Key: "gov:hierarchy", Label: "空间层级", Sub: "查看子房间 / 父空间"},
		{Key: "gov:upgrade", Label: "升级房间版本", Sub: "创建后继房间并写入 tombstone"},
		{Key: "gov:forget", Label: "从服务器忘记房间", Sub: "需要已离开该房间"},
		{Key: "gov:knock", Label: "申请加入房间", Sub: "输入框填房间 ID 或别名"},
		{Key: "gov:state", Label: "查看完整状态事件", Sub: "列出服务端当前 state"},
	}
	if r.Tombstone != "" {
		rows = append(rows, overlayRow{
			Key: "gov:successor|" + r.Tombstone, Label: "前往升级后的房间", Sub: r.Tombstone})
	}
	if r.IsSpace {
		rows[0].Label = "空间设置 · " + r.Name
	}
	return rows
}

func nonEmpty(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func joinRuleText(rule string) string {
	switch rule {
	case "public":
		return "公开加入"
	case "invite":
		return "仅邀请"
	case "knock":
		return "申请加入"
	case "restricted":
		return "受限（空间成员）"
	default:
		return "仅邀请（默认）"
	}
}

func historyText(vis string) string {
	switch vis {
	case "world_readable":
		return "任何人"
	case "shared":
		return "加入后可见全部"
	case "invited":
		return "受邀后可见"
	case "joined":
		return "仅加入后"
	default:
		return "加入后可见全部（默认）"
	}
}

func guestText(access string) string {
	switch access {
	case "can_join":
		return "允许访客"
	case "forbidden":
		return "禁止访客"
	default:
		return "禁止访客（默认）"
	}
}

func (c *Controller) governanceAction(rest string) {
	parts := strings.SplitN(rest, "|", 3)
	op := parts[0]
	value, extra := "", ""
	if len(parts) > 1 {
		value = parts[1]
	}
	if len(parts) > 2 {
		extra = parts[2]
	}
	input := strings.TrimSpace(c.modalInput.Value())
	room := c.selected
	if c.spaceBatchAction(op, value, input) {
		return
	}
	switch op {
	case "permissions":
		c.showPowerLevels()
	case "joinrule":
		c.showChoice("加入方式", "gov:setjoin|", []choice{
			{"public", "公开加入"}, {"invite", "仅邀请"},
			{"knock", "申请加入"}, {"restricted", "受限（空间成员）"},
			{"knock_restricted", "受限且需申请"},
		})
	case "allowed":
		c.showAllowedSpaces()
	case "spaces":
		c.showSpaceBatch()
	case "spacegraph":
		c.showSpaceGraph()
	case "history":
		c.showChoice("历史消息可见范围", "gov:sethistory|", []choice{
			{"world_readable", "任何人"}, {"shared", "加入后可见全部"},
			{"invited", "受邀后可见"}, {"joined", "仅加入后"},
		})
	case "guest":
		c.showChoice("访客访问", "gov:setguest|", []choice{
			{"can_join", "允许访客"}, {"forbidden", "禁止访客"},
		})
	case "directory":
		c.showChoice("公开目录", "gov:setdirectory|", []choice{
			{"public", "发布到公开目录"}, {"private", "从公开目录移除"},
		})
	case "alias":
		c.showAliasOptions()
	case "avatar":
		c.runGov(func() error {
			return c.session.WriteRoomState(c.ctx, room, "m.room.avatar", func() error {
				return c.session.SetRoomAvatar(c.ctx, room, input)
			})
		}, "房间头像已更新", "先填写 mxc:// 地址")
	case "tags":
		c.showRoomTags()
	case "bans":
		c.showBans()
	case "hierarchy":
		c.showHierarchy()
	case "upgrade":
		c.showUpgradeVersions()
	case "forget":
		c.runGov(func() error {
			if err := c.session.ForgetRoom(c.ctx, room); err != nil {
				return err
			}
			c.store.DropRoom(room)
			return nil
		}, "已从服务器忘记该房间", "")
	case "knock":
		if input == "" {
			c.showToast("先填写房间 ID 或别名")
			return
		}
		c.runGov(func() error {
			_, err := c.session.KnockRoom(c.ctx, input)
			return err
		}, "申请已提交", "")
	case "state":
		c.showStateEvents()
	case "successor":
		c.showChoice("升级后的房间", "gov:goto|", []choice{{value, "跳转到 " + value}})
	case "goto":
		c.selected = value
		c.chatOff = 0
		c.closeOverlay()
		c.refresh()
	case "setjoin":
		if value == "restricted" || value == "knock_restricted" {
			r, _ := c.SelectedRoom()
			if len(r.AllowedSpaces) == 0 {
				c.showToast("先在「受限空间名单」里添加一个空间")
				return
			}
			allowed := append([]string(nil), r.AllowedSpaces...)
			c.runGov(func() error {
				return c.session.SetJoinRuleAllowed(c.ctx, room, value, allowed)
			}, "加入方式已更新", "")
			return
		}
		c.runGov(func() error { return c.session.SetJoinRule(c.ctx, room, value) }, "加入方式已更新", "")
	case "allowedadd":
		if !strings.HasPrefix(input, "!") {
			c.showToast("先在输入框填空间房间 ID（! 开头）")
			return
		}
		r, _ := c.SelectedRoom()
		allowed := append([]string(nil), r.AllowedSpaces...)
		for _, id := range allowed {
			if id == input {
				c.showToast("该空间已在名单中")
				return
			}
		}
		allowed = append(allowed, input)
		rule := r.JoinRule
		if rule != "restricted" && rule != "knock_restricted" {
			rule = "restricted"
		}
		finalRule := rule
		c.writeAllowedSpaces(room, finalRule, allowed, "受限空间已添加")
	case "alloweddel":
		r, _ := c.SelectedRoom()
		out := make([]string, 0, len(r.AllowedSpaces))
		for _, id := range r.AllowedSpaces {
			if id != value {
				out = append(out, id)
			}
		}
		rule := r.JoinRule
		if len(out) == 0 {
			// No allowed space means restricted cannot be valid; fall back
			// to invite instead of sending an invalid state event.
			rule = "invite"
		} else if rule != "restricted" && rule != "knock_restricted" {
			rule = "restricted"
		}
		c.writeAllowedSpaces(room, rule, out, "受限空间已移除")
	case "sethistory":
		c.runGov(func() error { return c.session.SetHistoryVisibility(c.ctx, room, value) }, "历史可见范围已更新", "")
	case "setguest":
		c.runGov(func() error { return c.session.SetGuestAccess(c.ctx, room, value) }, "访客访问已更新", "")
	case "setdirectory":
		c.runGov(func() error { return c.session.SetRoomDirectoryVisibility(c.ctx, room, value) },
			"目录可见性已更新", "")
	case "poweruser":
		c.showPowerInput(value)
	case "powerbyid":
		if !strings.HasPrefix(input, "@") {
			c.showToast("先在输入框填 @user:server")
			return
		}
		c.showPowerInput(input)
	case "threshold":
		c.showThresholdInput(value)
	case "setlevel":
		level, err := strconv.Atoi(extra)
		if err != nil {
			c.showToast("权限等级无效")
			return
		}
		c.runGov(func() error { return c.session.SetUserPower(c.ctx, room, value, level) },
			"成员权限已更新", "")
	case "setthresholdlevel":
		level, err := strconv.Atoi(extra)
		if err != nil {
			c.showToast("权限门槛无效")
			return
		}
		c.runGov(func() error { return c.session.UpdatePowerThreshold(c.ctx, room, value, level) },
			"权限门槛已更新", "")
	case "unban":
		c.runGov(func() error { return c.session.UnbanUser(c.ctx, room, value) }, "已解除封禁", "")
	case "upgradeversion":
		c.runGov(func() error {
			id, err := c.session.UpgradeRoom(c.ctx, room, value)
			if err == nil {
				c.showToast("已升级，新房间 " + id)
			}
			return err
		}, "房间已升级", "")
	case "setalias":
		c.runGov(func() error { return c.session.PublishAlias(c.ctx, input, room) },
			"别名已发布", "先填写 #alias:server")
	case "canonical":
		c.runGov(func() error { return c.session.SetCanonicalAlias(c.ctx, room, input, nil) },
			"主别名已更新", "先填写 #alias:server")
	case "delalias":
		c.runGov(func() error { return c.session.RemoveAlias(c.ctx, input) },
			"别名已删除", "先填写 #alias:server")
	case "resolve":
		if input == "" {
			c.showToast("先填写 #alias:server")
			return
		}
		epoch := c.ovEpoch()
		go func() {
			id, err := c.session.ResolveAlias(c.ctx, input)
			if err != nil {
				c.toastAsync("解析失败：" + err.Error())
				return
			}
			c.toastAsync("别名指向 " + id)
			c.setOverlayRowsAsync(epoch, []overlayRow{
				{Key: "hint", Label: input, Sub: id},
				{Key: "gov:goto|" + id, Label: "切换到该房间"},
			})
		}()
	case "child":
		c.runGov(func() error {
			return c.session.SetSpaceChild(c.ctx, room, input, nil)
		}, "已添加子房间", "先填写子房间 ID")
	case "parent":
		c.runGov(func() error {
			return c.session.SetSpaceParent(c.ctx, room, input, nil)
		}, "已设置父空间", "先填写父空间 ID")
	case "settings":
		c.openRoomSettings()
	}
}

type choice struct{ value, label string }

func (c *Controller) showChoice(title, prefix string, choices []choice) {
	rows := make([]overlayRow, 0, len(choices)+1)
	rows = append(rows, overlayRow{Key: "hint", Label: title, Sub: "点选一项立即生效"})
	for _, ch := range choices {
		rows = append(rows, overlayRow{Key: prefix + ch.value, Label: ch.label})
	}
	rows = append(rows, overlayRow{Key: "gov:settings", Label: "‹ 返回房间设置"})
	c.openList(title, rows)
}

// writeAllowedSpaces writes join_rules and mirrors the result in the local
// room state so the settings sheet does not show a stale allowlist.
func (c *Controller) writeAllowedSpaces(room, rule string, ids []string, ok string) {
	c.runGov(func() error {
		if err := c.session.SetJoinRuleAllowed(c.ctx, room, rule, ids); err != nil {
			return err
		}
		c.store.SetRoomAllowedSpaces(room, ids)
		c.store.SetRoomJoinRule(room, rule)
		return nil
	}, ok, "")
}

// showAllowedSpaces reads the authoritative join_rules state; /sync only
// sends changed state events, so the local copy can be out of date here.
func (c *Controller) showAllowedSpaces() {
	if c.session == nil {
		c.showToast("读取加入规则需要连接 homeserver")
		return
	}
	room := c.selected
	c.openList("受限空间名单", []overlayRow{{Key: "hint", Label: "正在读取加入规则…"}})
	epoch := c.ovEpoch()
	go func() {
		rule, ids, err := c.session.JoinRules(c.ctx, room)
		if err != nil {
			c.toastAsync("读取加入规则失败：" + err.Error())
			return
		}
		c.store.SetRoomAllowedSpaces(room, ids)
		rows := []overlayRow{
			{Key: "hint", Label: "加入方式 " + joinRuleText(rule),
				Sub: "restricted / knock_restricted 需要至少一个空间"},
			{Key: "gov:allowedadd", Label: "添加空间到名单", Sub: "输入框填空间房间 ID（! 开头）"},
		}
		for _, id := range ids {
			rows = append(rows, overlayRow{
				Key: "gov:alloweddel|" + id, Label: "移除 " + id, Sub: id,
			})
		}
		rows = append(rows, overlayRow{Key: "gov:settings", Label: "‹ 返回房间设置"})
		c.openListAsync(epoch, "受限空间名单", rows)
	}()
}

// runGov closes the sheet, runs the write on a goroutine and reports the
// outcome. Empty input is only required when needInput is set.
func (c *Controller) runGov(fn func() error, ok, needInput string) {
	if needInput != "" && strings.TrimSpace(c.modalInput.Value()) == "" {
		c.showToast(needInput)
		return
	}
	c.runAsync(fn, ok)
}

func (c *Controller) showPowerLevels() {
	room, me := c.selected, c.govUserID()
	epoch := c.ovEpoch()
	go func() {
		pl, err := c.session.RoomPowerLevels(c.ctx, room)
		if err != nil {
			c.toastAsync("读取权限失败：" + err.Error())
			return
		}
		rows := []overlayRow{
			{Key: "hint", Label: "权限管理", Sub: fmt.Sprintf("我的权限 %d · 改权限需要 %d",
				pl.UserLevel(me), pl.StateDefault)},
			{Key: "gov:settings", Label: "‹ 返回房间设置"},
		}
		users := make([]string, 0, len(pl.Users))
		for u := range pl.Users {
			users = append(users, u)
		}
		sort.Strings(users)
		rows = append(rows, overlayRow{
			Key: "gov:powerbyid", Label: "给任意成员设置权限",
			Sub: "输入框填 @user:server 后点此行"})
		for _, u := range users {
			rows = append(rows, overlayRow{
				Key: "gov:poweruser|" + u, Label: u,
				Sub: "当前 " + strconv.Itoa(pl.Users[u]) + " · 点选新等级"})
		}
		for _, item := range []struct{ key, label string }{
			{"ban", "封禁门槛"}, {"kick", "移出门槛"},
			{"invite", "邀请门槛"}, {"redact", "撤回他人消息门槛"},
			{"state_default", "改房间设置门槛"}, {"events_default", "发消息门槛"},
			{"users_default", "新成员默认权限"},
		} {
			rows = append(rows, overlayRow{
				Key: "gov:threshold|" + item.key, Label: item.label,
				Sub: "当前 " + strconv.Itoa(pl.Needed(item.key)) + " · 点选新门槛"})
		}
		c.openListAsync(epoch, "权限与管理员", rows)
	}()
}

func (c *Controller) showPowerInput(userID string) {
	c.showChoice("设置 "+userID+" 的权限", "gov:setlevel|"+userID+"|", []choice{
		{"0", "0 · 普通成员"}, {"50", "50 · 版主"}, {"100", "100 · 管理员"},
	})
}

func (c *Controller) showThresholdInput(key string) {
	c.showChoice("设置门槛", "gov:setthresholdlevel|"+key+"|", []choice{
		{"0", "0 · 所有人"}, {"50", "50 · 版主以上"}, {"100", "100 · 仅管理员"},
	})
}
