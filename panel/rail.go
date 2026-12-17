package panel

import (
	uimath "github.com/kasuganosora/ui/math"
)

// The left icon rail mirrors Telegram Desktop's narrow navigation column.
// It lives inside the sidebar surface (drawn before the room list) so every
// other pane keeps using the same leftW/chatW coordinates as before.

const (
	railItemH = 62
	railTop   = 76
)

type railItem struct {
	key   string // tool key handled by openTool, or "chats" / "menu"
	label string
	icon  string
}

var railItems = []railItem{
	{key: "chats", label: "全部会话", icon: "chats"},
	{key: "search", label: "搜索", icon: "search"},
	{key: "rooms", label: "房间", icon: "rooms"},
	{key: "accounts", label: "账号", icon: "accounts"},
	{key: "settings", label: "设置", icon: "settings"},
}

func (c *Controller) railRect() uimath.Rect {
	return uimath.NewRect(0, 0, c.frame.railW, c.height)
}

func (c *Controller) railMenuRect() uimath.Rect {
	return uimath.NewRect(8, 16, c.frame.railW-16, 44)
}

func (c *Controller) railItemRect(i int) uimath.Rect {
	return uimath.NewRect(4, railTop+float32(i)*railItemH, c.frame.railW-8, railItemH)
}

func (c *Controller) drawRail(p *painter, b uimath.Rect) {
	rail := c.railRect()
	p.rect(rail, light.rail, 0, zFill)
	p.rect(uimath.NewRect(rail.Width-1, 0, 1, rail.Height), light.line, 0, zFill)
	menu := c.railMenuRect()
	cx := menu.X + menu.Width/2
	for i, dy := range []float32{-6, 0, 6} {
		w := float32(18)
		if i == 1 {
			w = 14
		}
		p.rect(uimath.NewRect(cx-w/2, menu.Y+menu.Height/2+dy-1, w, 2), light.secondary, 1, zFill)
	}
	for i, item := range railItems {
		r := c.railItemRect(i)
		active := item.key == "chats" && c.ovKind != ovMainMenu
		fg := light.muted
		if active || c.railHover == i {
			fg = light.link
		}
		if active {
			p.rect(uimath.NewRect(r.X+6, r.Y+2, r.Width-12, r.Height-6), light.hover, 10, zFill)
		}
		ix := r.X + r.Width/2 - 12
		iy := r.Y + 9
		drawRailIcon(p, item.icon, ix, iy, fg, light.rail)
		lw := p.measure(item.label, 9.5)
		p.text(item.label, r.X+(r.Width-lw)/2, r.Y+38, 9.5, r.Width, fg, zText)
		if item.key == "chats" {
			if n := c.totalUnread(); n > 0 {
				c.drawRailBadge(p, r, n)
			}
		}
	}
}

func (c *Controller) totalUnread() int {
	n := 0
	for _, r := range c.rooms {
		if !r.Muted {
			n += r.Unread
		}
	}
	return n
}

func (c *Controller) drawRailBadge(p *painter, r uimath.Rect, n int) {
	label := formatCount(n)
	w := p.measure(label, 9) + 12
	if w < 18 {
		w = 18
	}
	bx := r.X + r.Width - w - 6
	p.rect(uimath.NewRect(bx, r.Y+8, w, 18), light.badge, 9, zFill)
	p.text(label, bx+(w-p.measure(label, 9))/2, r.Y+12, 9, 0, light.badgeText, zText)
}

// drawRailIcon draws compact vector-ish glyphs from rectangles/circles so no
// icon font atlas is required; geometry is relative to a 24x24 box.
func drawRailIcon(p *painter, kind string, x, y float32, fg, bg uimath.Color) {
	switch kind {
	case "chats":
		p.rect(uimath.NewRect(x+1, y+2, 22, 16), fg, 7, zFill)
		p.rect(uimath.NewRect(x+5, y+16, 7, 6), fg, 2, zFill)
		p.rect(uimath.NewRect(x+5, y+7, 13, 2), bg, 1, zFill)
		p.rect(uimath.NewRect(x+5, y+11, 9, 2), bg, 1, zFill)
	case "search":
		p.rect(uimath.NewRect(x+2, y+2, 16, 16), fg, 8, zFill)
		p.rect(uimath.NewRect(x+5, y+5, 10, 10), bg, 5, zFill)
		p.rect(uimath.NewRect(x+17, y+17, 7, 3), fg, 1, zFill)
	case "rooms":
		p.rect(uimath.NewRect(x+9, y+2, 7, 7), fg, 3.5, zFill)
		p.rect(uimath.NewRect(x+2, y+7, 7, 7), fg, 3.5, zFill)
		p.rect(uimath.NewRect(x+16, y+7, 7, 7), fg, 3.5, zFill)
		p.rect(uimath.NewRect(x+5, y+16, 15, 6), fg, 3, zFill)
	case "accounts":
		p.rect(uimath.NewRect(x+8, y+2, 9, 9), fg, 4.5, zFill)
		p.rect(uimath.NewRect(x+3, y+14, 19, 8), fg, 4, zFill)
	case "settings":
		p.rect(uimath.NewRect(x+3, y+3, 19, 19), fg, 9.5, zFill)
		p.rect(uimath.NewRect(x+8, y+8, 9, 9), bg, 4.5, zFill)
		for _, d := range []float32{0, 8, 16} {
			p.rect(uimath.NewRect(x+11, y+1+d, 3, 4), fg, 1, zFill)
		}
	}
}

func (c *Controller) moveRail(x, y float32) {
	i := c.railHit(x, y)
	if c.railHover != i {
		c.railHover = i
		c.tree.MarkDirty(c.tree.Root())
	}
}

func (c *Controller) railHit(x, y float32) int {
	if x < 0 || x > c.frame.railW {
		return -1
	}
	for i := range railItems {
		if inRect(x, y, c.railItemRect(i)) {
			return i
		}
	}
	return -1
}

func (c *Controller) clickRail(x, y float32) {
	if inRect(x, y, c.railMenuRect()) {
		c.openOverlay(ovMainMenu, "")
		return
	}
	i := c.railHit(x, y)
	if i < 0 {
		return
	}
	item := railItems[i]
	if item.key == "chats" {
		c.closeOverlay()
		c.filter = ""
		c.search.SetValue("")
		c.roomOff = 0
		c.refresh()
		c.tree.MarkDirty(c.tree.Root())
		return
	}
	c.ovInput = ""
	c.openTool(item.key)
}

// Main menu drawer ---------------------------------------------------------

const mainMenuW = 264

type mainMenuRow struct {
	key, label, icon string
	toggle           bool
}

func (c *Controller) mainMenuRows() []mainMenuRow {
	return []mainMenuRow{
		{key: "menu:profile", label: "我的资料", icon: "accounts"},
		{key: "menu:room", label: "新建房间", icon: "rooms"},
		{key: "menu:dm", label: "发起私聊", icon: "chats"},
		{key: "menu:contacts", label: "查找用户", icon: "search"},
		{key: "menu:saved", label: "置顶消息", icon: "settings"},
		{key: "menu:accounts", label: "切换账号", icon: "accounts"},
		{key: "menu:settings", label: "设置", icon: "settings"},
		{key: "menu:night", label: "夜间模式", icon: "settings", toggle: true},
	}
}

func (c *Controller) mainMenuRowRect(b uimath.Rect, i int) uimath.Rect {
	return uimath.NewRect(b.X, b.Y+172+float32(i)*46, b.Width, 44)
}

func (c *Controller) drawMainMenu(p *painter, b uimath.Rect) {
	p.rect(b, light.modal, 0, zFill)
	// Account header: avatar, display name, status hint.
	c.drawAvatar(p, b.X+20, b.Y+22, 52, "", c.menuDisplayName(), 18)
	p.text(p.truncate(c.menuDisplayName(), 14, b.Width-90), b.X+84, b.Y+32, 14, b.Width-90, light.text, zText)
	p.text("Set Emoji Status", b.X+84, b.Y+56, 11, b.Width-90, light.link, zText)
	p.rect(uimath.NewRect(b.X+16, b.Y+96, b.Width-32, 1), light.line, 0, zFill)
	for i, row := range c.mainMenuRows() {
		r := c.mainMenuRowRect(b, i)
		drawRailIcon(p, row.icon, r.X+22, r.Y+10, light.secondary, light.modal)
		p.text(row.label, r.X+64, r.Y+13, 13, r.Width-120, light.text, zText)
		if row.toggle {
			on := c.settings.Theme != "light"
			x := r.X + r.Width - 58
			bg := light.badgeMuted
			if on {
				bg = light.accent
			}
			p.rect(uimath.NewRect(x, r.Y+12, 36, 20), bg, 10, zFill)
			knob := x + 2
			if on {
				knob = x + 18
			}
			p.rect(uimath.NewRect(knob, r.Y+14, 16, 16), light.accentText, 8, zFill)
		}
	}
	p.text("Matrix Client · 演示模式", b.X+20, b.Height-42, 10, b.Width-40, light.muted, zText)
	p.text("基于 GoUI", b.X+20, b.Height-26, 10, b.Width-40, light.muted, zText)
}

func (c *Controller) menuDisplayName() string {
	if c.session != nil && c.session.Client != nil {
		if u := c.session.Client.UserID; u != "" {
			return matrixSenderLabel(u)
		}
	}
	return "Sion Reitsuki"
}

// matrixSenderLabel avoids pulling matrix into this file's import set just for
// a display name; the raw user id is already short enough for the drawer.
func matrixSenderLabel(id string) string {
	for i := 0; i < len(id); i++ {
		if id[i] == ':' {
			return id[1:i]
		}
	}
	return id
}

func (c *Controller) clickMainMenu(x, y float32, b uimath.Rect) bool {
	for i, row := range c.mainMenuRows() {
		if !inRect(x, y, c.mainMenuRowRect(b, i)) {
			continue
		}
		switch row.key {
		case "menu:night":
			c.settingsAction("theme")
			return true
		case "menu:settings":
			c.openOverlay(ovSettings, "设置")
		case "menu:accounts":
			c.ovInput = ""
			c.openOverlay(ovAccounts, "账号")
		case "menu:profile":
			c.ovInput = ""
			c.openOverlay(ovRooms, "房间与成员")
		case "menu:room":
			c.ovInput = ""
			c.openOverlay(ovRooms, "房间与成员")
		case "menu:dm", "menu:contacts", "menu:saved":
			c.ovInput = ""
			c.openOverlay(ovRooms, "房间与成员")
		}
		return true
	}
	return false
}
