package panel

import (
	"strings"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render"
)

// A single overlay surface hosts every modal interaction (context menu,
// search, room management, accounts, crypto devices, image viewer and the
// multiline composer). It follows the same pattern as the file picker: a
// custom surface paints the frame, and library widgets are positioned on top.

const (
	ovNone = iota
	ovMenu
	ovSearch
	ovRooms
	ovAccounts
	ovCrypto
	ovViewer
	ovCompose
	// ovList is a generic paged result sheet (members, pins, edit history,
	// invitations, user directory, public room directory).
	ovList
	ovSettings
	ovLogin
	ovVerify
	ovThread
	// ovDirectory is the dedicated public-room filter sheet; ovSpaceGraph is
	// the drag-and-drop space hierarchy editor. Both use custom surfaces.
	ovDirectory
	ovSpaceGraph
	// ovMainMenu is the left drawer opened from the rail's hamburger.
	ovMainMenu
	// ovInfo is the centred chat/room info card opened from the header.
	ovInfo
)

// overlayRowsPerPage keeps long result lists reachable: the sheet has a
// fixed height, so rows beyond the first page need explicit paging.
const overlayRowsPerPage = 6

// settingsRowsPerPage is larger: the settings sheet has a tall account card
// and a short footer, and Telegram groups its rows into visible sections.
const settingsRowsPerPage = 7

type overlayRow struct {
	Key   string
	Label string
	Sub   string
}

const (
	modalW    = 520.0
	modalH    = 480.0
	rowH      = 52.0
	rowTop    = 104.0
	menuItemH = 34.0
)

func (c *Controller) overlayBounds(w, h float32) uimath.Rect {
	switch c.ovKind {
	case ovNone:
		return uimath.Rect{}
	case ovMainMenu:
		return uimath.NewRect(0, 0, mainMenuW, h)
	case ovMenu:
		mh := float32(len(c.ovRows))*menuItemH + 16
		x, y := c.menuX, c.menuY
		if x+220 > w {
			x = w - 228
		}
		if y+mh > h {
			y = h - mh - 8
		}
		if x < 8 {
			x = 8
		}
		if y < 8 {
			y = 8
		}
		return uimath.NewRect(x, y, 220, mh)
	case ovViewer:
		return uimath.NewRect((w-760)/2, (h-620)/2, 760, 620)
	case ovCompose:
		return uimath.NewRect((w-560)/2, (h-300)/2, 560, 300)
	case ovLogin:
		return uimath.NewRect((w-480)/2, (h-520)/2, 480, 520)
	case ovThread:
		return uimath.NewRect((w-620)/2, (h-560)/2, 620, 560)
	case ovDirectory:
		return uimath.NewRect((w-560)/2, (h-420)/2, 560, 420)
	case ovSpaceGraph:
		return uimath.NewRect((w-720)/2, (h-560)/2, 720, 560)
	case ovSettings:
		return uimath.NewRect((w-400)/2, 32, 400, h-64)
	case ovInfo:
		ph := h - 120
		if ph > 640 {
			ph = 640
		}
		return uimath.NewRect((w-infoPanelW)/2, 60, infoPanelW, ph)
	default:
		return uimath.NewRect((w-modalW)/2, (h-modalH)/2, modalW, modalH)
	}
}

func (c *Controller) placeOverlay(w, h float32) {
	b := c.overlayBounds(w, h)
	// Login has its own inputs; all other sheets must hide them so they do
	// not paint over the dim layer (native widgets ignore our z-order).
	hideLogin := func() {
		for _, inp := range c.loginInputs() {
			c.set(inp, 0, 0, 0, 0)
		}
	}
	if c.ovKind == ovNone {
		c.set(c.overlay, 0, 0, 0, 0)
		c.set(c.modalInput, 0, 0, 0, 0)
		c.set(c.modalArea, 0, 0, 0, 0)
		hideLogin()
		return
	}
	// The surface spans the whole window so clicks on the dim layer can
	// dismiss the sheet; the panel itself is drawn at overlayBounds().
	c.set(c.overlay, 0, 0, w, h)
	switch c.ovKind {
	case ovDirectory:
		c.placeDirectoryInput(b)
		c.set(c.modalArea, 0, 0, 0, 0)
		hideLogin()
	case ovSearch, ovRooms, ovAccounts, ovCrypto, ovList, ovVerify:
		c.set(c.modalInput, b.X+20, b.Y+52, b.Width-40, 34)
		c.set(c.modalArea, 0, 0, 0, 0)
		hideLogin()
	case ovSettings:
		c.set(c.modalInput, 0, 0, 0, 0)
		c.set(c.modalArea, 0, 0, 0, 0)
		hideLogin()
	case ovLogin:
		c.set(c.modalInput, 0, 0, 0, 0)
		c.set(c.modalArea, 0, 0, 0, 0)
		c.placeLogin(b)
	case ovThread:
		c.set(c.modalInput, b.X+20, b.Y+b.Height-60, b.Width-150, 34)
		c.set(c.modalArea, 0, 0, 0, 0)
		hideLogin()
	case ovCompose:
		c.set(c.modalInput, 0, 0, 0, 0)
		c.set(c.modalArea, b.X+20, b.Y+56, b.Width-40, b.Height-140)
		hideLogin()
	default:
		c.set(c.modalInput, 0, 0, 0, 0)
		c.set(c.modalArea, 0, 0, 0, 0)
		hideLogin()
	}
}

func (c *Controller) openOverlay(kind int, title string) {
	if !c.publishing {
		c.ovSeq++
	}
	c.pickerOpen = false
	c.ovKind, c.ovTitle = kind, title
	c.ovPage = 0
	c.ovRows = c.rowsFor(kind)
	if kind != ovCompose {
		c.modalInput.SetValue(c.ovInput)
	}
	c.place(c.width, c.height)
	c.tree.MarkDirty(c.tree.Root())
}

func (c *Controller) closeOverlay() {
	if !c.publishing {
		c.ovSeq++
	}
	if c.ovKind == ovThread {
		c.modalInput.SetPlaceholder("输入…")
		c.modalInput.SetValue("")
	}
	c.ovKind = ovNone
	c.ovRows = nil
	c.ovPage = 0
	c.viewerTex = render.InvalidTexture
	c.place(c.width, c.height)
	c.tree.MarkDirty(c.tree.Root())
}

func (c *Controller) overlayCloseRect() uimath.Rect {
	b := c.overlayBounds(c.width, c.height)
	return uimath.NewRect(b.X+b.Width-42, b.Y+10, 28, 28)
}

func (c *Controller) overlayRowRect(b uimath.Rect, i int) uimath.Rect {
	switch c.ovKind {
	case ovMenu:
		return uimath.NewRect(b.X+8, b.Y+8+float32(i)*menuItemH, b.Width-16, menuItemH)
	case ovSettings:
		return uimath.NewRect(b.X+12, b.Y+216+float32(i)*42, b.Width-24, 40)
	}
	return uimath.NewRect(b.X+16, b.Y+rowTop+float32(i)*rowH, b.Width-32, rowH-4)
}

func (c *Controller) overlayButtonRect(b uimath.Rect, i int) uimath.Rect {
	y := b.Y + b.Height - 60
	if c.ovKind == ovSettings {
		y = b.Y + b.Height - 142
	}
	return uimath.NewRect(b.X+b.Width-20-float32(2-i)*96, y, 86, 34)
}

func (c *Controller) drawOverlay(p *painter, full uimath.Rect) {
	if c.ovKind == ovNone || full.IsEmpty() {
		return
	}
	b := c.overlayBounds(c.width, c.height)
	// Telegram's modals blur the chat behind them, then lay a dark scrim on
	// top. DrawBlur samples the framebuffer that has been painted so far.
	p.buf.DrawBlur(render.BlurCmd{
		Bounds: uimath.NewRect(0, 0, c.width, c.height),
		Radius: 18,
		Tint:   light.scrim,
	}, zBack, 1)
	if c.ovKind == ovMainMenu {
		c.drawMainMenu(p, b)
		return
	}
	p.rect(b, light.modal, 14, zFill)
	p.border(b, light.line, 1, 14, zFill)
	if c.ovKind != ovMenu {
		p.text(p.truncate(c.ovTitle, 16, b.Width-80), b.X+20, b.Y+16, 16, b.Width-80, light.text, zText)
	}
	close := c.overlayCloseRect()
	p.rect(close, light.hover, 8, zFill)
	p.text("×", close.X+9, close.Y+4, 16, 0, light.secondary, zText)

	switch c.ovKind {
	case ovLogin:
		c.drawLogin(p, b)
		return
	case ovVerify:
		c.drawVerification(p, b)
		return
	case ovThread:
		c.drawThread(p, b)
		return
	case ovDirectory:
		c.drawDirectoryFilter(p, b)
		return
	case ovSpaceGraph:
		c.drawSpaceGraph(p, b)
		return
	case ovViewer:
		c.drawViewer(p, b)
		return
	case ovCompose:
		c.drawComposeOverlay(p, b)
		return
	case ovSettings:
		c.drawSettingsPanel(p, b)
		return
	case ovInfo:
		c.drawInfoPanel(p, b)
		return
	case ovMenu:
		for i, row := range c.ovRows {
			r := c.overlayRowRect(b, i)
			p.rect(r, light.hover, 6, zFill)
			p.text(p.truncate(row.Label, 13, r.Width-16), r.X+10, r.Y+8, 13, r.Width-16, light.text, zText)
		}
		return
	}
	for i, row := range c.visibleOverlayRows() {
		r := c.overlayRowRect(b, i)
		if r.Y+r.Height > b.Y+b.Height-16 {
			break
		}
		p.rect(r, light.hover, 8, zFill)
		p.text(p.truncate(row.Label, 13, r.Width-20), r.X+12, r.Y+7, 13, r.Width-20, light.text, zText)
		if row.Sub != "" {
			p.text(p.truncate(row.Sub, 10, r.Width-20), r.X+12, r.Y+27, 10, r.Width-20, light.muted, zText)
		}
	}
	if len(c.ovRows) == 0 {
		p.text("没有结果", b.X+24, b.Y+rowTop, 13, b.Width-48, light.muted, zText)
	}
	hint := ""
	switch c.ovKind {
	case ovSearch:
		hint = "本地模式实时过滤；服务端模式点「搜索服务端历史」后点击结果跳转"
	case ovRooms:
		hint = "输入框用于房间名 / 房间 ID / 用户 ID / 关键词"
	case ovSettings:
		hint = "点击开关立即生效；需要重启的项目会标注"
	}
	if c.overlayPages() > 1 {
		hint = "第 " + itoa(c.ovPage+1) + "/" + itoa(c.overlayPages()) + " 页"
		for i, label := range []string{"‹ 上一页", "下一页 ›"} {
			r := c.overlayButtonRect(b, i)
			enabled := (i == 0 && c.ovPage > 0) || (i == 1 && c.ovPage < c.overlayPages()-1)
			bg, fg := light.hover, light.muted
			if enabled {
				bg, fg = light.accent, light.accentText
			}
			p.rect(r, bg, 8, zFill)
			p.text(label, r.X+8, r.Y+8, 11, r.Width-16, fg, zText)
		}
	}
	if hint != "" {
		w := b.Width - 40
		if c.overlayPages() > 1 {
			w = b.Width - 240
		}
		p.text(p.truncate(hint, 10, w), b.X+20, b.Y+b.Height-30, 10, w, light.muted, zText)
	}
}

func (c *Controller) overlayPages() int {
	if c.ovKind == ovMenu || c.ovKind == ovCompose || c.ovKind == ovViewer ||
		c.ovKind == ovThread || c.ovKind == ovDirectory || c.ovKind == ovSpaceGraph ||
		c.ovKind == ovMainMenu || c.ovKind == ovInfo {
		return 1
	}
	per := overlayRowsPerPage
	if c.ovKind == ovSettings {
		per = settingsRowsPerPage
	}
	return (len(c.ovRows) + per - 1) / per
}

// visibleOverlayRows is the current page of a generic result sheet.
func (c *Controller) visibleOverlayRows() []overlayRow {
	if c.ovKind == ovMenu {
		return c.ovRows
	}
	per := overlayRowsPerPage
	if c.ovKind == ovSettings {
		per = settingsRowsPerPage
	}
	start := c.ovPage * per
	if start >= len(c.ovRows) {
		return nil
	}
	end := start + per
	if end > len(c.ovRows) {
		end = len(c.ovRows)
	}
	return c.ovRows[start:end]
}

func (c *Controller) turnOverlayPage(delta int) {
	next := c.ovPage + delta
	if next < 0 || next >= c.overlayPages() {
		return
	}
	c.ovPage = next
	if c.tree != nil {
		c.tree.MarkDirty(c.tree.Root())
	}
}

func (c *Controller) drawComposeOverlay(p *painter, b uimath.Rect) {
	p.text("Enter 换行 · 点击「发送」提交消息", b.X+20, b.Y+b.Height-92, 10, b.Width-40, light.muted, zText)
	for i, label := range []string{"取消", "发送"} {
		r := c.overlayButtonRect(b, i)
		bg := light.hover
		fg := light.text
		if i == 1 {
			bg, fg = light.accent, light.accentText
		}
		p.rect(r, bg, 8, zFill)
		p.text(label, r.X+26, r.Y+8, 13, 0, fg, zText)
	}
}

func (c *Controller) drawViewer(p *painter, b uimath.Rect) {
	area := uimath.NewRect(b.X+20, b.Y+56, b.Width-40, b.Height-120)
	p.rect(area, light.viewer, 8, zFill)
	if c.viewerTex == render.InvalidTexture {
		if tex := c.textureFor(c.viewerMsg.Attachment, true, p); tex != render.InvalidTexture {
			c.viewerTex = tex
		}
	}
	if c.viewerTex != render.InvalidTexture {
		p.buf.DrawImage(render.ImageCmd{
			Tint:    uimath.ColorWhite,
			Texture: c.viewerTex,
			SrcRect: uimath.NewRect(0, 0, 1, 1),
			DstRect: area,
		}, zFill, 1)
	} else {
		p.text("正在加载图片…", area.X+20, area.Y+20, 13, area.Width-40, light.muted, zText)
	}
	name := ""
	if c.viewerMsg.Attachment != nil {
		name = c.viewerMsg.Attachment.Filename
	}
	p.text(p.truncate(strings.TrimSpace(name), 12, b.Width-140), b.X+20, b.Y+b.Height-48, 12, b.Width-140, light.text, zText)
	save := c.overlayButtonRect(b, 1)
	p.rect(save, light.accent, 8, zFill)
	p.text("保存", save.X+26, save.Y+8, 13, 0, light.accentText, zText)
}

func (c *Controller) clickOverlay(x, y float32) {
	if c.ovKind == ovNone {
		return
	}
	b := c.overlayBounds(c.width, c.height)
	if c.ovKind == ovMainMenu {
		if !inRect(x, y, b) {
			c.closeOverlay()
		} else {
			c.clickMainMenu(x, y, b)
		}
		return
	}
	close := c.overlayCloseRect()
	if inRect(x, y, close) && c.ovKind != ovLogin {
		c.closeOverlay()
		return
	}
	if c.ovKind == ovLogin {
		if c.clickLogin(x, y, b) {
			return
		}
	}
	if c.ovKind == ovVerify {
		if c.clickVerification(x, y, b) {
			return
		}
	}
	if c.ovKind == ovCompose {
		for i := range []string{"取消", "发送"} {
			if inRect(x, y, c.overlayButtonRect(b, i)) {
				if i == 0 {
					c.closeOverlay()
				} else {
					c.sendMultiline()
				}
				return
			}
		}
	}
	if c.ovKind == ovViewer && inRect(x, y, c.overlayButtonRect(b, 1)) {
		c.downloadAttachment(c.viewerMsg)
		return
	}
	if c.ovKind == ovInfo && c.clickInfoPanel(x, y, b) {
		return
	}
	if c.ovKind == ovThread && c.clickThread(x, y, b) {
		return
	}
	if c.ovKind == ovDirectory && c.clickDirectoryFilter(x, y, b) {
		return
	}
	if c.ovKind == ovSpaceGraph && c.clickSpaceGraph(x, y, b) {
		return
	}
	if c.overlayPages() > 1 {
		for i := 0; i < 2; i++ {
			if inRect(x, y, c.overlayButtonRect(b, i)) {
				c.turnOverlayPage(i*2 - 1) // 0 -> -1, 1 -> +1
				return
			}
		}
	}
	for i, row := range c.visibleOverlayRows() {
		if inRect(x, y, c.overlayRowRect(b, i)) {
			c.activateRow(row)
			return
		}
	}
	// Clicking the dim outside the panel closes it, like a native sheet.
	if !inRect(x, y, b) {
		c.closeOverlay()
	}
}

func inRect(x, y float32, r uimath.Rect) bool {
	return x >= r.X && x <= r.X+r.Width && y >= r.Y && y <= r.Y+r.Height
}
