package panel

import (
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
	p.circle(center-size/2, b.Y+28, size, avatarColor(r.ID), matrix.Initials(r.Name), 30)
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
	y += 10
	p.rect(uimath.NewRect(b.X+16, y, b.Width-32, 1), light.line, 0, zFill)
	y += 12
	c.detailToggle(p, b, &y, "置顶会话", r.Pinned, actionPin)
	c.detailToggle(p, b, &y, "消息通知", !r.Muted, actionMute)
	c.detailButton(p, b, &y, "标记已读", actionRead)

	foot := "Matrix · " + c.status
	p.text(p.truncate(foot, 10, b.Width-32), b.X+16, b.Height-32, 10, b.Width-32, light.muted, zText)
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
	// Geometry mirrors drawDetail; keeping the hit regions here avoids a
	// whole widget tree for three static actions.
	y0 := b.Y + 206 + 14
	rows := 1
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
	actionY := y0 + float32(rows)*52 + 10 + 12
	rel := y - actionY
	switch {
	case rel >= 0 && rel < detailRowH:
		on := !r.Pinned
		c.store.SetRoomFlag(r.ID, &on, nil)
	case rel >= detailRowH && rel < 2*detailRowH:
		muted := !r.Muted
		c.store.SetRoomFlag(r.ID, nil, &muted)
	case rel >= 2*detailRowH && rel < 2*detailRowH+44:
		c.markRoomRead(r.ID)
	default:
		return
	}
	c.tree.MarkDirty(c.tree.Root())
}
