package panel

import (
	"strings"

	uimath "github.com/kasuganosora/ui/math"

	"matrix-client/matrix"
)

const (
	roomRowH = 66
	footerH  = 28
	avatarSm = 44
)

func (c *Controller) roomListBounds() (float32, float32, float32) {
	f := c.frame
	return f.railW, f.listTop, f.listH
}

func (c *Controller) roomListWidth() float32 { return c.frame.leftW - c.frame.railW }

func (c *Controller) maxRoomScroll() float32 {
	_, _, h := c.roomListBounds()
	return clampMax(float32(len(c.rooms))*roomRowH-h, 0)
}

func clampMax(v, lo float32) float32 {
	if v < lo {
		return lo
	}
	return v
}

func (c *Controller) drawSidebar(p *painter, b uimath.Rect) {
	p.rect(b, light.sidebar, 0, zBack)
	x, top, h := c.roomListBounds()
	width := c.roomListWidth()
	c.drawRail(p, b)
	p.rect(uimath.NewRect(x, top-1, width, 1), light.line, 0, zFill)
	p.clip(uimath.NewRect(x, top, width, h))
	start := int(c.roomOff / roomRowH)
	if start < 0 {
		start = 0
	}
	for i := start; i < len(c.rooms); i++ {
		y := top + float32(i)*roomRowH - c.roomOff
		if y > top+h {
			break
		}
		if y+roomRowH < top {
			continue
		}
		c.drawRoomRow(p, c.rooms[i], x, width, y, i == c.hoverRow, c.rooms[i].ID == c.selected)
	}
	p.unclip()
	c.drawScrollbar(p, x+width-4, top, h, c.maxRoomScroll(), c.roomOff)
	c.drawFooter(p, uimath.NewRect(x, b.Y, width, b.Height))
}

func (c *Controller) drawRoomRow(p *painter, r matrix.Room, x, width, y float32, hover, selected bool) {
	const inset float32 = 8
	// Telegram's selected chat is a square, edge-to-edge blue band; hover
	// rows stay inset and rounded so the two states read differently.
	if selected {
		p.rect(uimath.NewRect(x, y, width, roomRowH), light.selected, 0, zFill)
	} else if hover {
		p.rect(uimath.NewRect(x+inset, y+2, width-2*inset, roomRowH-4), light.hover, 10, zFill)
	}
	fg, sub := light.text, light.secondary
	if selected {
		fg, sub = light.accentText, uimath.ColorHex("#E8F2FF")
	}
	ax, ay := x+12, y+11
	c.drawAvatar(p, ax, ay, avatarSm, r.Avatar, r.Name, 16)

	tx := ax + avatarSm + 12
	nameSize := float32(13.5)
	timeText := matrixClock(r.LastTS)
	tw := p.measure(timeText, 11)
	right := x + width - 14
	if timeText != "" {
		p.text(timeText, right-tw, y+12, 11, 0, sub, zText)
	}
	// Pinned marker is a small rounded square next to the name; muted rooms
	// use a grey unread pill instead of the accent colour.
	nameW := right - tx - tw - 10
	if r.Pinned {
		p.rect(uimath.NewRect(tx+p.measure(p.truncate(r.Name, nameSize, nameW), nameSize)+7,
			y+15, 7, 7), sub, 2, zFill)
	}
	p.text(p.truncate(r.Name, nameSize, nameW), tx, y+10, nameSize, nameW, fg, zText)

	preview := r.LastBody
	if len(r.Typing) > 0 {
		preview = r.Typing[0] + " 正在输入…"
	} else if r.LastSender != "" && r.LastSender != "我" && !r.Direct {
		preview = r.LastSender + ": " + preview
	} else if r.LastSender == "我" {
		preview = "我: " + preview
	}
	badgeW := float32(0)
	if r.Unread > 0 {
		label := formatCount(r.Unread)
		badgeW = p.measure(label, 10) + 14
		if badgeW < 20 {
			badgeW = 20
		}
	}
	previewW := right - tx - badgeW - 8
	if previewW < 20 {
		previewW = 20
	}
	p.text(p.truncate(preview, 12, previewW), tx, y+34, 12, previewW, sub, zText)
	if r.Unread > 0 {
		bg := light.badge
		if r.Muted || selected {
			bg = light.badgeMuted
		}
		bx := right - badgeW
		p.rect(uimath.NewRect(bx, y+34, badgeW, 20), bg, 10, zFill)
		label := formatCount(r.Unread)
		lw := p.measure(label, 10)
		p.text(label, bx+(badgeW-lw)/2, y+37, 10, 0, light.badgeText, zText)
	}
	// Telegram's night room list has no per-row dividers: the selected row's
	// blue fill and the avatar circles are the only separators.
}

func matrixClock(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return listTime(ts)
}

func (c *Controller) drawFooter(p *painter, b uimath.Rect) {
	y := b.Height - footerH
	p.rect(uimath.NewRect(b.X, y, b.Width, 1), light.line, 0, zFill)
	dot := light.online
	if !c.demo && strings.HasPrefix(c.status, "连接") {
		dot = light.badgeMuted
	}
	p.rect(uimath.NewRect(b.X+14, y+11, 7, 7), dot, 4, zFill)
	p.text(p.truncate(c.status, 11, b.Width-32), b.X+28, y+6, 11, b.Width-32, light.muted, zText)
}

func (c *Controller) drawScrollbar(p *painter, x, top, height, max, off float32) {
	if max <= 0 {
		return
	}
	thumb := height * (height / (height + max))
	if thumb < 24 {
		thumb = 24
	}
	y := top + (height-thumb)*(off/max)
	p.rect(uimath.NewRect(x-3, y, 3, thumb), light.scrollbar, 2, zFill)
}

func (c *Controller) moveSidebar(x, y float32) {
	if x <= c.frame.railW {
		c.moveRail(x, y)
		if c.hoverRow != -1 {
			c.hoverRow = -1
			c.tree.MarkDirty(c.tree.Root())
		}
		return
	}
	if c.railHover != -1 {
		c.railHover = -1
		c.tree.MarkDirty(c.tree.Root())
	}
	_, top, h := c.roomListBounds()
	if x < 0 || x > c.frame.leftW || y < top || y > top+h {
		c.hoverRow = -1
		return
	}
	i := int((y - top + c.roomOff) / roomRowH)
	if i < 0 || i >= len(c.rooms) {
		c.hoverRow = -1
		return
	}
	if c.hoverRow != i {
		c.hoverRow = i
		c.tree.MarkDirty(c.tree.Root())
	}
}

func (c *Controller) clickSidebar(x, y float32) {
	if x <= c.frame.railW {
		c.clickRail(x, y)
		return
	}
	_, top, h := c.roomListBounds()
	if x < 0 || x > c.frame.leftW || y < top || y > top+h {
		return
	}
	i := int((y - top + c.roomOff) / roomRowH)
	if i >= 0 && i < len(c.rooms) {
		c.selectRoom(c.rooms[i].ID)
	}
}
