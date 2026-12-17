package panel

import (
	"sort"

	uimath "github.com/kasuganosora/ui/math"

	"matrix-client/matrix"
)

// ovInfo is the centred chat/room info card from the reference design: large
// avatar, four square action tiles, shared-media rows and a short member
// list. It is additive — the resizable right detail pane still exists — but
// it is what the header's info button opens so the visual language matches.

const infoPanelW = 380

func (c *Controller) infoTileRect(b uimath.Rect, i int) uimath.Rect {
	gap := float32(8)
	w := (b.Width - 40 - 3*gap) / 4
	return uimath.NewRect(b.X+20+float32(i)*(w+gap), b.Y+186, w, 62)
}

func (c *Controller) infoRowRect(b uimath.Rect, i int) uimath.Rect {
	return uimath.NewRect(b.X+16, b.Y+272+float32(i)*44, b.Width-32, 42)
}

func (c *Controller) infoMemberRect(b uimath.Rect, i int) uimath.Rect {
	return uimath.NewRect(b.X+16, b.Y+442+float32(i)*54, b.Width-32, 50)
}

func (c *Controller) infoTiles() []struct{ label, icon, key string } {
	return []struct{ label, icon, key string }{
		{label: "免打扰", icon: "mute", key: "mute"},
		{label: "管理", icon: "manage", key: "manage"},
		{label: "加密", icon: "crypto", key: "crypto"},
		{label: "更多", icon: "moreTile", key: "more"},
	}
}

func (c *Controller) infoRows(r matrix.Room) []struct{ label, value, key, icon string } {
	return []struct{ label, value, key, icon string }{
		{label: "成员", value: itoa(r.Members) + " 位成员", key: "rooms", icon: "members"},
		{label: "置顶消息", value: itoa(len(r.PinnedEvents)) + " 条", key: "pins", icon: "pins"},
		{label: "房间设置", value: joinRuleText(r.JoinRule), key: "settings", icon: "settings"},
	}
}

// infoMember is deliberately local to the panel: the info card only needs a
// display name and power level, not the full server-side membership model.
type infoMember struct {
	ID, Name string
	Power    int
}

func (c *Controller) infoMembers(r matrix.Room) []infoMember {
	ids := make([]string, 0, len(r.DisplayName))
	for id := range r.DisplayName {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]infoMember, 0, 3)
	for _, id := range ids {
		if len(out) == 3 {
			break
		}
		out = append(out, infoMember{
			ID: id, Name: r.DisplayName[id], Power: r.Power.Users[id],
		})
	}
	if len(out) == 0 {
		out = append(out, infoMember{ID: "@me:example.org", Name: "我", Power: 100})
	}
	return out
}

func (c *Controller) drawInfoPanel(p *painter, b uimath.Rect) {
	r, ok := c.SelectedRoom()
	if !ok {
		p.text("未选择会话", b.X+24, b.Y+80, 13, b.Width-48, light.muted, zText)
		return
	}
	const av float32 = 88
	c.drawAvatar(p, b.X+(b.Width-av)/2, b.Y+24, av, r.Avatar, r.Name, 28)
	name := p.truncate(r.Name, 16, b.Width-40)
	p.text(name, b.X+(b.Width-p.measure(name, 16))/2, b.Y+128, 16, 0, light.text, zText)
	sub := itoa(r.Members) + " members"
	if r.Direct {
		sub = c.roomSubtitle(r)
	}
	sw := p.measure(sub, 11)
	p.text(sub, b.X+(b.Width-sw)/2, b.Y+154, 11, 0, light.secondary, zText)
	for i, tile := range c.infoTiles() {
		t := c.infoTileRect(b, i)
		p.rect(t, light.rail, 10, zFill)
		p.border(t, light.line, 1, 10, zFill)
		drawRailIcon(p, tile.icon, t.X+(t.Width-24)/2, t.Y+8, light.link, light.rail)
		lw := p.measure(tile.label, 9.5)
		p.text(tile.label, t.X+(t.Width-lw)/2, t.Y+38, 9.5, t.Width, light.text, zText)
	}
	p.rect(uimath.NewRect(b.X+16, b.Y+260, b.Width-32, 1), light.line, 0, zFill)
	for i, row := range c.infoRows(r) {
		rr := c.infoRowRect(b, i)
		drawRailIcon(p, row.icon, rr.X+8, rr.Y+9, light.secondary, light.modal)
		p.text(row.label, rr.X+48, rr.Y+12, 12, rr.Width-140, light.text, zText)
		p.text(p.truncate(row.value, 10, 90), rr.X+rr.Width-96, rr.Y+13, 10, 90, light.secondary, zText)
	}
	p.rect(uimath.NewRect(b.X+16, b.Y+410, b.Width-32, 1), light.line, 0, zFill)
	p.text(itoa(r.Members)+" MEMBERS", b.X+24, b.Y+420, 10, b.Width-48, light.secondary, zText)
	drawRailIcon(p, "add", b.X+b.Width-40, b.Y+412, light.secondary, light.modal)
	for i, m := range c.infoMembers(r) {
		mr := c.infoMemberRect(b, i)
		if mr.Y+mr.Height > b.Y+b.Height-12 {
			break
		}
		c.drawAvatar(p, mr.X+4, mr.Y+3, 40, "", m.Name, 14)
		p.text(p.truncate(m.Name, 12, mr.Width-120), mr.X+56, mr.Y+8, 12, mr.Width-120, light.text, zText)
		p.text("last seen recently", mr.X+56, mr.Y+27, 10, mr.Width-120, light.muted, zText)
		if m.Power >= 50 {
			role, badge := "admin", uimath.ColorHex("#4CC38A")
			if m.Power >= 100 {
				role, badge = "owner", uimath.ColorHex("#A67BE8")
			}
			p.rect(uimath.NewRect(mr.X+mr.Width-64, mr.Y+25, 56, 18), light.hover, 6, zFill)
			p.text(role, mr.X+mr.Width-59, mr.Y+28, 10, 0, badge, zText)
		}
	}
}

func (c *Controller) clickInfoPanel(x, y float32, b uimath.Rect) bool {
	r, ok := c.SelectedRoom()
	if !ok {
		return false
	}
	for i, tile := range c.infoTiles() {
		if !inRect(x, y, c.infoTileRect(b, i)) {
			continue
		}
		switch tile.key {
		case "mute":
			c.setMuted(r.ID, !r.Muted)
		case "manage", "more":
			c.ovInput = ""
			c.openOverlay(ovRooms, "房间与成员")
		case "crypto":
			c.ovInput = ""
			c.openOverlay(ovCrypto, "端到端加密")
		}
		return true
	}
	for i, row := range c.infoRows(r) {
		if !inRect(x, y, c.infoRowRect(b, i)) {
			continue
		}
		c.ovInput = ""
		switch row.key {
		case "settings":
			c.openOverlay(ovSettings, "设置")
		default:
			c.openOverlay(ovRooms, "房间与成员")
		}
		return true
	}
	return false
}
