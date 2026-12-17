package panel

import (
	"fmt"
	"sort"
	"strings"
)

// Sub-sheets of the room settings panel. All of them reuse ovList so paging,
// dismissal and the shared input behave identically to the older sheets.

func (c *Controller) showAliasOptions() {
	r, ok := c.SelectedRoom()
	if !ok {
		return
	}
	rows := []overlayRow{
		{Key: "hint", Label: "房间别名", Sub: "主别名 " + nonEmpty(r.CanonicalAlias, "（无）")},
		{Key: "gov:settings", Label: "‹ 返回房间设置"},
		{Key: "gov:canonical", Label: "设置主别名", Sub: "输入框填 #alias:server"},
		{Key: "gov:setalias", Label: "发布别名指向本房间", Sub: "输入框填 #alias:server"},
		{Key: "gov:delalias", Label: "删除别名", Sub: "输入框填 #alias:server"},
		{Key: "gov:resolve", Label: "解析别名", Sub: "输入框填 #alias:server"},
		{Key: "gov:child", Label: "添加子房间（本房间作空间）", Sub: "输入框填子房间 ID"},
		{Key: "gov:parent", Label: "设置父空间", Sub: "输入框填父空间 ID"},
	}
	for _, a := range r.AltAliases {
		rows = append(rows, overlayRow{Key: "hint", Label: "备用别名 " + a, Sub: a})
	}
	for _, p := range r.SpaceParents {
		rows = append(rows, overlayRow{Key: "gov:goto|" + p, Label: "父空间 " + p, Sub: p})
	}
	for _, ch := range r.SpaceChildren {
		rows = append(rows, overlayRow{Key: "gov:goto|" + ch, Label: "子房间 " + ch, Sub: ch})
	}
	c.openList("房间别名与空间", rows)
}

func (c *Controller) showRoomTags() {
	room := c.selected
	epoch := c.ovEpoch()
	go func() {
		tags, err := c.session.RoomTags(c.ctx, room)
		if err != nil {
			c.toastAsync("读取标签失败：" + err.Error())
			return
		}
		rows := []overlayRow{
			{Key: "hint", Label: "房间标签", Sub: "account_data 中的房间级标签"},
			{Key: "gov:settings", Label: "‹ 返回房间设置"},
		}
		keys := make([]string, 0, len(tags))
		for k := range tags {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			rows = append(rows, overlayRow{Key: "hint", Label: k, Sub: fmt.Sprint(tags[k])})
		}
		if len(keys) == 0 {
			rows = append(rows, overlayRow{Key: "hint", Label: "没有房间标签"})
		}
		c.openListAsync(epoch, "房间标签", rows)
	}()
}

func (c *Controller) showBans() {
	room := c.selected
	epoch := c.ovEpoch()
	go func() {
		bans, err := c.session.RoomBans(c.ctx, room)
		if err != nil {
			c.toastAsync("读取封禁列表失败：" + err.Error())
			return
		}
		rows := []overlayRow{
			{Key: "hint", Label: "封禁列表", Sub: fmt.Sprintf("共 %d 人，点击解除封禁", len(bans))},
			{Key: "gov:settings", Label: "‹ 返回房间设置"},
		}
		for _, m := range bans {
			label := m.DisplayName
			if label == "" {
				label = m.UserID
			}
			rows = append(rows, overlayRow{
				Key: "gov:unban|" + m.UserID, Label: label, Sub: m.UserID})
		}
		if len(bans) == 0 {
			rows = append(rows, overlayRow{Key: "hint", Label: "没有被封禁的成员"})
		}
		c.openListAsync(epoch, "封禁列表", rows)
	}()
}

func (c *Controller) showHierarchy() {
	room := c.selected
	epoch := c.ovEpoch()
	go func() {
		rooms, err := c.session.SpaceHierarchy(c.ctx, room)
		if err != nil {
			c.toastAsync("读取空间层级失败：" + err.Error())
			return
		}
		rows := []overlayRow{
			{Key: "hint", Label: "空间层级", Sub: fmt.Sprintf("共 %d 个房间", len(rooms))},
			{Key: "gov:settings", Label: "‹ 返回房间设置"},
		}
		for _, r := range rooms {
			label := r.Name
			if label == "" {
				label = nonEmpty(r.CanonicalAlias, r.RoomID)
			}
			sub := fmt.Sprintf("%s · 成员 %d", r.RoomID, r.NumMembers)
			if r.RoomType == "m.space" {
				sub = "空间 · " + sub
			}
			rows = append(rows, overlayRow{Key: "gov:goto|" + r.RoomID, Label: label, Sub: sub})
		}
		if len(rooms) == 0 {
			rows = append(rows, overlayRow{Key: "hint", Label: "没有子房间"})
		}
		c.openListAsync(epoch, "空间层级", rows)
	}()
}

func (c *Controller) showUpgradeVersions() {
	r, ok := c.SelectedRoom()
	if !ok {
		return
	}
	epoch := c.ovEpoch()
	go func() {
		versions, def, err := c.session.RoomVersions(c.ctx)
		if err != nil {
			c.toastAsync("读取房间版本失败：" + err.Error())
			return
		}
		rows := []overlayRow{
			{Key: "hint", Label: "升级房间版本",
				Sub: "当前 " + nonEmpty(r.RoomVersion, "1") + " · 服务端默认 " + nonEmpty(def, "未知")},
			{Key: "gov:settings", Label: "‹ 返回房间设置"},
		}
		for _, v := range versions {
			sub := "点此升级并创建后继房间"
			if v == def {
				sub = "服务端默认版本 · " + sub
			}
			rows = append(rows, overlayRow{Key: "gov:upgradeversion|" + v, Label: "版本 " + v, Sub: sub})
		}
		if len(versions) == 0 {
			rows = append(rows, overlayRow{Key: "hint", Label: "服务端未公布可用版本"})
		}
		c.openListAsync(epoch, "升级房间版本", rows)
	}()
}

func (c *Controller) showStateEvents() {
	room := c.selected
	epoch := c.ovEpoch()
	go func() {
		evs, err := c.session.RoomStateEvents(c.ctx, room)
		if err != nil {
			c.toastAsync("读取状态事件失败：" + err.Error())
			return
		}
		rows := []overlayRow{
			{Key: "hint", Label: "完整状态事件", Sub: fmt.Sprintf("共 %d 条", len(evs))},
			{Key: "gov:settings", Label: "‹ 返回房间设置"},
		}
		seen := map[string]bool{}
		for _, ev := range evs {
			key := ev.Type
			if ev.StateKey != nil && *ev.StateKey != "" {
				key += " / " + *ev.StateKey
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			rows = append(rows, overlayRow{Key: "hint", Label: key,
				Sub: strings.TrimSpace(fmt.Sprint(ev.Sender))})
		}
		c.openListAsync(epoch, "完整状态事件", rows)
	}()
}
