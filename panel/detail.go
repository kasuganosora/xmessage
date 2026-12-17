package panel

import (
	"fmt"

	uimath "github.com/kasuganosora/ui/math"

	"matrix-client/matrix"
)

const detailRowH = 42

type detailAction int

const (
	actionNone detailAction = iota
	actionPin
	actionMute
	actionRead
)

func (c *Controller) drawDetail(p *painter, b uimath.Rect) {
	if b.Width <= 0 {
		return
	}
	p.rect(b, light.detail, 0, zBack)
	p.rect(uimath.NewRect(b.X, b.Y, 1, b.Height), light.line, 0, zFill)
	r, ok := c.SelectedRoom()
	if !ok {
		return
	}
	center := b.X + b.Width/2
	size := float32(96)
	if size > b.Width-60 {
		size = b.Width - 60
	}
	c.drawAvatar(p, center-size/2, b.Y+28, size, r.Avatar, r.Name, 30)
	p.text(p.truncate(r.Name, 16, b.Width-40), center-p.measure(p.truncate(r.Name, 16, b.Width-40), 16)/2,
		b.Y+142, 16, 0, light.text, zText)
	id := p.truncate(r.ID, 11, b.Width-40)
	p.text(id, center-p.measure(id, 11)/2, b.Y+170, 11, 0, light.muted, zText)

	y := b.Y + 206
	p.rect(uimath.NewRect(b.X+16, y, b.Width-32, 1), light.line, 0, zFill)
	y += 14
	c.detailInfo(p, b, &y, "成员", itoa(r.Members)+" 位成员")
	if r.Topic != "" {
		c.detailInfo(p, b, &y, "主题", r.Topic)
	}
	c.detailInfo(p, b, &y, "类型", map[bool]string{true: "私聊", false: "群聊"}[r.Direct])
	if r.Encrypted {
		c.detailInfo(p, b, &y, "加密", "端到端加密")
	}
	if r.Unread > 0 {
		c.detailInfo(p, b, &y, "未读", itoa(r.Unread)+" 条消息")
	}
	// One combined governance row keeps the detail column within the fixed
	// height; the settings sheet carries the full breakdown. EffectivePower
	// matches the permission checks in Session: room v12+ homeservers may omit
	// the creator from power_levels.users while still authorizing them at 100.
	governance := fmt.Sprintf("权限 %d · %s", r.EffectivePower(c.govUserID()), joinRuleText(r.JoinRule))
	if r.IsSpace {
		governance = "空间 · " + governance
	}
	if r.Tombstone != "" {
		governance = "已升级 · " + governance
	}
	c.detailInfo(p, b, &y, "房间治理", governance)
	y += 10
	p.rect(uimath.NewRect(b.X+16, y, b.Width-32, 1), light.line, 0, zFill)
	y += 12
	if r.Invited {
		c.detailInfo(p, b, &y, "状态", "等待你接受邀请")
		c.detailButton(p, b, &y, "接受邀请", actionNone)
		c.detailButton(p, b, &y, "拒绝邀请", actionNone)
	} else {
		c.detailToggle(p, b, &y, "置顶会话", r.Pinned, actionPin)
		c.detailToggle(p, b, &y, "消息通知", !r.Muted, actionMute)
		c.detailButton(p, b, &y, "标记已读", actionRead)
	}

	c.drawDetailTools(p, b)
}

var detailTools = []struct{ key, label, icon string }{
	{"search", "搜索", "search"}, {"rooms", "房间", "rooms"},
	{"accounts", "账号", "accounts"}, {"crypto", "加密", "chats"},
	{"settings", "设置", "settings"},
}

func (c *Controller) detailToolRect(b uimath.Rect, i int) uimath.Rect {
	n := float32(len(detailTools))
	w := (b.Width - 32 - (n-1)*6) / n
	return uimath.NewRect(b.X+16+float32(i)*(w+6), b.Height-76, w, 54)
}

func (c *Controller) drawDetailTools(p *painter, b uimath.Rect) {
	p.rect(uimath.NewRect(b.X+16, b.Height-88, b.Width-32, 1), light.line, 0, zFill)
	for i, tool := range detailTools {
		r := c.detailToolRect(b, i)
		p.rect(r, light.hover, 8, zFill)
		drawRailIcon(p, tool.icon, r.X+(r.Width-24)/2, r.Y+6, light.link, light.hover)
		lw := p.measure(tool.label, 9)
		p.text(tool.label, r.X+(r.Width-lw)/2, r.Y+34, 9, r.Width, light.secondary, zText)
	}
}

func (c *Controller) openTool(key string) {
	switch key {
	case "search":
		c.ovInput = ""
		c.openOverlay(ovSearch, "搜索消息")
	case "rooms":
		c.ovInput = ""
		c.openOverlay(ovRooms, "房间与成员")
	case "accounts":
		c.ovInput = ""
		c.openOverlay(ovAccounts, "账号")
	case "crypto":
		c.ovInput = ""
		c.openOverlay(ovCrypto, "端到端加密")
	case "settings":
		c.openOverlay(ovSettings, "设置")
	}
}

// detailInfoRows is the number of detailInfo rows above the action divider.
// drawDetail, clickDetail and the interaction test all derive hit regions
// from it, so they cannot drift apart when a field is added.
func detailInfoRows(r matrix.Room) int {
	rows := 1 // members
	if r.Topic != "" {
		rows++
	}
	rows++ // type
	if r.Encrypted {
		rows++
	}
	if r.Unread > 0 {
		rows++
	}
	rows++ // governance
	return rows
}

func (c *Controller) detailInfo(p *painter, b uimath.Rect, y *float32, key, value string) {
	p.text(key, b.X+20, *y, 11, 0, light.muted, zText)
	p.text(p.truncate(value, 12, b.Width-40), b.X+20, *y+18, 12, b.Width-40, light.text, zText)
	*y += 52
}

func (c *Controller) detailToggle(p *painter, b uimath.Rect, y *float32, label string, on bool, _ detailAction) {
	p.text(label, b.X+20, *y+10, 12, b.Width-90, light.text, zText)
	x := b.X + b.Width - 56
	bg := light.badgeMuted
	if on {
		bg = light.accent
	}
	p.rect(uimath.NewRect(x, *y+8, 36, 20), bg, 10, zFill)
	knob := x + 2
	if on {
		knob = x + 18
	}
	p.rect(uimath.NewRect(knob, *y+10, 16, 16), light.accentText, 8, zFill)
	*y += detailRowH
}

func (c *Controller) detailButton(p *painter, b uimath.Rect, y *float32, label string, _ detailAction) {
	p.rect(uimath.NewRect(b.X+16, *y+4, b.Width-32, 32), light.hover, 8, zFill)
	p.text(label, b.X+28, *y+12, 12, b.Width-56, light.accent, zText)
	*y += 44
}

func (c *Controller) clickDetail(x, y float32) {
	b := uimath.NewRect(c.width-c.frame.rightW, 0, c.frame.rightW, c.height)
	if x < b.X || x > b.X+b.Width {
		return
	}
	r, ok := c.SelectedRoom()
	if !ok {
		return
	}
	b2 := uimath.NewRect(c.width-c.frame.rightW, 0, c.frame.rightW, c.height)
	for i, tool := range detailTools {
		if inRect(x, y, c.detailToolRect(b2, i)) {
			c.openTool(tool.key)
			return
		}
	}
	// Geometry mirrors drawDetail; keeping the hit regions here avoids a
	// whole widget tree for three static actions.
	y0 := b.Y + 206 + 14
	rows := detailInfoRows(r)
	if r.Invited {
		rows++ // status line drawn above the invite buttons
	}
	actionY := y0 + float32(rows)*52 + 10 + 12
	rel := y - actionY
	if r.Invited {
		switch {
		case rel >= 0 && rel < 44:
			c.handleInvite("accept", r.ID)
		case rel >= 44 && rel < 88:
			c.handleInvite("reject", r.ID)
		}
		c.tree.MarkDirty(c.tree.Root())
		return
	}
	switch {
	case rel >= 0 && rel < detailRowH:
		c.setPinned(r.ID, !r.Pinned)
	case rel >= detailRowH && rel < 2*detailRowH:
		c.setMuted(r.ID, !r.Muted)
	case rel >= 2*detailRowH && rel < 2*detailRowH+44:
		c.markRoomRead(r.ID)
	default:
		return
	}
	c.tree.MarkDirty(c.tree.Root())
}

func (c *Controller) setPinned(roomID string, on bool) {
	c.store.SetRoomFlag(roomID, &on, nil)
	if c.session != nil {
		go func() {
			if err := c.session.SetPinned(c.ctx, roomID, on); err != nil {
				c.toastAsync("置顶未同步：" + err.Error())
			}
		}()
	}
	c.tree.MarkDirty(c.tree.Root())
}

func (c *Controller) setMuted(roomID string, muted bool) {
	c.store.SetRoomFlag(roomID, nil, &muted)
	if c.session != nil {
		go func() {
			if err := c.session.SetMuted(c.ctx, roomID, muted); err != nil {
				c.toastAsync("免打扰未同步：" + err.Error())
			}
		}()
	}
	c.tree.MarkDirty(c.tree.Root())
}
