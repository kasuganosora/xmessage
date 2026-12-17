package panel

import (
	"strings"

	uimath "github.com/kasuganosora/ui/math"
)

// The settings sheet follows Telegram Desktop's Settings panel: a tall
// centred surface with an account card, grouped icon rows and a scale
// footer. Functionality still comes from appSettingsRows() and the generic
// row dispatcher, so every toggle keeps working and stays testable.

func (c *Controller) drawSettingsPanel(p *painter, b uimath.Rect) {
	// Two extra chrome icons beside the shared close button.
	close := c.overlayCloseRect()
	for i, kind := range []string{"search", "more"} {
		btn := uimath.NewRect(close.X-8-36*float32(2-i), close.Y, 28, 28)
		drawHeaderIcon(p, kind, btn.X+7, btn.Y+7, light.secondary, light.modal)
	}
	// Account card.
	name := c.menuDisplayName()
	c.drawAvatar(p, b.X+22, b.Y+58, 62, "", name, 20)
	p.text(p.truncate(name, 15, b.Width-130), b.X+98, b.Y+68, 15, b.Width-130, light.text, zText)
	id := "@" + name + ":example.org"
	if c.session != nil && c.session.Client != nil && c.session.Client.UserID != "" {
		id = c.session.Client.UserID
	}
	p.text(p.truncate(id, 11, b.Width-130), b.X+98, b.Y+92, 11, b.Width-130, light.secondary, zText)
	// QR-like account decoration, matching the reference panel.
	for row := 0; row < 3; row++ {
		for col := 0; col < 3; col++ {
			p.rect(uimath.NewRect(b.X+b.Width-56+float32(col)*10,
				b.Y+66+float32(row)*10, 7, 7), light.link, 1, zFill)
		}
	}
	// A short gradient of accent swatches, like Telegram's theme strip.
	for i := 0; i < 10; i++ {
		shade := light.link
		shade.A = 0.35 + float32(i)*0.065
		p.rect(uimath.NewRect(b.X+22+float32(i)*((b.Width-44)/10), b.Y+140,
			(b.Width-44)/10-2, 12), shade, 2, zFill)
	}
	p.rect(uimath.NewRect(b.X+16, b.Y+196, b.Width-32, 1), light.line, 0, zFill)

	for i, row := range c.visibleOverlayRows() {
		r := c.overlayRowRect(b, i)
		if r.Y+r.Height > b.Y+b.Height-70 {
			break
		}
		// Telegram separates settings sections with a slightly darker band.
		if i > 0 && i%3 == 0 {
			p.rect(uimath.NewRect(b.X, r.Y-7, b.Width, 6), light.rail, 0, zFill)
		}
		label, state := settingsRowParts(row.Label)
		drawRailIcon(p, settingsRowIcon(row.Key), r.X+10, r.Y+10, light.secondary, light.modal)
		p.text(p.truncate(label, 13, r.Width-150), r.X+52, r.Y+13, 13, r.Width-150, light.text, zText)
		if state != "" {
			w := p.measure(state, 10)
			p.text(p.truncate(state, 10, r.Width-150), r.X+r.Width-12-w, r.Y+15, 10, r.Width-150, light.link, zText)
		}
	}
	// Footer: interface scale hint + paging.
	p.rect(uimath.NewRect(b.X+16, b.Y+b.Height-104, b.Width-32, 1), light.line, 0, zFill)
	p.text("界面缩放", b.X+22, b.Y+b.Height-90, 12, b.Width-44, light.secondary, zText)
	track := uimath.NewRect(b.X+22, b.Y+b.Height-64, b.Width-140, 4)
	p.rect(track, light.line, 2, zFill)
	filled := uimath.NewRect(track.X, track.Y, track.Width*(c.settings.TextScale-0.8)/0.6, 4)
	p.rect(filled, light.accent, 2, zFill)
	p.rect(uimath.NewRect(track.X+filled.Width-7, track.Y-5, 14, 14), light.accent, 7, zFill)
	if c.overlayPages() > 1 {
		for i, label := range []string{"‹ 上一页", "下一页 ›"} {
			r := c.overlayButtonRect(b, i)
			enabled := (i == 0 && c.ovPage > 0) || (i == 1 && c.ovPage < c.overlayPages()-1)
			bg, fg := light.hover, light.muted
			if enabled {
				bg, fg = light.accent, light.accentText
			}
			p.rect(r, bg, 8, zFill)
			p.text(label, r.X+8, r.Y+9, 11, r.Width-16, fg, zText)
		}
	}
}

// settingsRowParts splits "桌面通知 ✓ 开启 · 点击关闭" into a left label
// and a right-hand state caption, as Telegram's settings rows do.
func settingsRowParts(label string) (string, string) {
	if i := strings.Index(label, " "); i > 0 {
		return label[:i], strings.TrimSpace(label[i+1:])
	}
	return label, ""
}

func settingsRowIcon(key string) string {
	switch {
	case strings.Contains(key, "login"), strings.Contains(key, "account"):
		return "accounts"
	case strings.Contains(key, "notify"), strings.Contains(key, "pushrules"):
		return "chats"
	case strings.Contains(key, "theme"), strings.Contains(key, "scale"), strings.Contains(key, "font"):
		return "settings"
	default:
		return "rooms"
	}
}
