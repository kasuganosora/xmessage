package panel

import (
	"sort"
	"strings"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

const (
	msgFontSize     = 13.5
	bubbleRadius    = 12
	maxBubbleW      = 440
	dateChipH       = 26
	mediaCardH      = 56
	mediaCardW      = 230
	mediaImageW     = 280
	mediaImageH     = 180
	thumbSize       = 48
	inlineImageW    = 148
	inlineImageH    = 88
	maxInlineImages = 3
)

type convBlock struct {
	msg          *matrix.Message
	date         string
	h            float32
	system       bool
	showAuthor   bool
	lines        []string
	runs         [][]styledRun
	bubbleW      float32
	bubbleH      float32
	media        bool
	mediaH       float32
	quote        []string
	reactions    []string
	inline       []matrix.Attachment // mxc:// images from formatted_body
	threadN      int
	threadUnread int
}

// inlineImageDocs collects the mxc:// images referenced by an <img> in a
// formatted_body, in document order, so the bubble can show real thumbnails
// instead of only the [图片: …] placeholder.
func inlineImageDocs(doc richDoc) []matrix.Attachment {
	positions := make([]int, 0, len(doc.URLs))
	for pos := range doc.URLs {
		positions = append(positions, pos)
	}
	sort.Ints(positions)
	seen := map[string]bool{}
	out := make([]matrix.Attachment, 0, maxInlineImages)
	for _, pos := range positions {
		uri := doc.URLs[pos]
		if !strings.HasPrefix(uri, "mxc://") || seen[uri] {
			continue
		}
		seen[uri] = true
		out = append(out, matrix.Attachment{Kind: "m.image", URI: uri})
		if len(out) == maxInlineImages {
			break
		}
	}
	return out
}

// inlineImageRects is the single geometry source for drawing and hit-testing.
func inlineImageRects(p *painter, b *convBlock, bx, by float32) []uimath.Rect {
	quoteH := float32(0)
	if len(b.quote) > 0 {
		quoteH = float32(len(b.quote))*p.lineHeight(10) + 8
	}
	y := by + 7 + quoteH + float32(len(b.lines))*p.lineHeight(msgFontSize)
	if b.media {
		y += b.mediaH
	}
	out := make([]uimath.Rect, 0, len(b.inline))
	for range b.inline {
		out = append(out, uimath.NewRect(bx+11, y, inlineImageW, inlineImageH))
		y += inlineImageH + 6
	}
	return out
}

// conversationBlocks is the single source of truth for message geometry:
// Draw and the scroll bound both use it, so a wrapped line can never change
// the visible content without changing the scrollbar range.
func (c *Controller) conversationBlocks(p *painter, width float32) ([]convBlock, float32) {
	msgs := c.messages[c.selected]
	avail := width * 0.68
	if avail > maxBubbleW {
		avail = maxBubbleW
	}
	if avail < 160 {
		avail = 160
	}
	textW := avail - 22
	var out []convBlock
	var total float32
	lastDay, lastSender := "", ""
	var lastTS int64
	for i := range msgs {
		m := &msgs[i]
		if day := matrix.DayKey(m.TS); day != "" && day != lastDay {
			lastDay = day
			out = append(out, convBlock{date: dateLabel(m.TS), h: dateChipH + 18})
			total += dateChipH + 18
		}
		b := convBlock{msg: m}
		switch m.Kind {
		case "m.room.member", "m.room.name", "m.room.topic":
			b.system = true
			b.lines = p.wrap(m.Body, 11, width-80)
			b.bubbleH = float32(len(b.lines))*p.lineHeight(11) + 10
			b.h = b.bubbleH + 8
		default:
			doc := richDocFor(*m)
			b.lines, b.runs = wrapStyled(p, doc, msgFontSize, textW)
			b.inline = inlineImageDocs(doc)
			if m.ReplyTo != "" {
				for i := range msgs {
					if msgs[i].ID == m.ReplyTo {
						label := "↳ " + msgs[i].SenderName + "：" + richPlain(msgs[i])
						b.quote = p.wrap(label, 10, textW)
						break
					}
				}
			}
			b.reactions = m.ReactionKeys()
			b.threadN = m.ThreadCount
			b.threadUnread = m.ThreadUnread
			widest := float32(0)
			for _, line := range b.lines {
				if w := p.measure(line, msgFontSize); w > widest {
					widest = w
				}
			}
			// Keep the width calculation in lockstep with drawBubble:
			// the double-check is vector geometry with a 17px reserve,
			// while pending / failed states append a glyph to the clock.
			clock := clockTime(m.TS)
			if m.Pinned {
				clock = "置顶 · " + clock
			}
			if m.Edited {
				clock = "已编辑 · " + clock
			}
			showChecks := m.Mine && !m.Pending && !m.Failed
			if m.Pending {
				clock += "  ⋯"
			} else if m.Failed {
				clock += "  !"
			}
			for _, line := range b.quote {
				if w := p.measure(line, 10); w > widest {
					widest = w
				}
			}
			metaW := p.measure(clock, 10) + 8
			if showChecks {
				metaW += 17
			}
			if len(m.ReadBy) > 0 {
				metaW += p.measure("已读 "+itoa(len(m.ReadBy)), 10) + 16
			}
			if metaW > widest {
				widest = metaW
			}
			b.bubbleW = widest + 22
			if b.bubbleW < 64 {
				b.bubbleW = 64
			}
			if m.Attachment != nil {
				b.media = true
				if isImageAttachment(m.Attachment) {
					b.mediaH = mediaImageH + 6
					if b.bubbleW < mediaImageW {
						b.bubbleW = mediaImageW
					}
				} else {
					b.mediaH = mediaCardH + 6
					if b.bubbleW < mediaCardW {
						b.bubbleW = mediaCardW
					}
				}
			}
			b.bubbleH = float32(len(b.lines))*p.lineHeight(msgFontSize) + 12 + 15
			if b.threadN > 0 {
				b.bubbleH += 22
			}
			if len(b.quote) > 0 {
				b.bubbleH += float32(len(b.quote))*p.lineHeight(10) + 8
			}
			if b.media {
				b.bubbleH += b.mediaH
			}
			if len(b.inline) > 0 {
				if b.bubbleW < inlineImageW+22 {
					b.bubbleW = inlineImageW + 22
				}
				b.bubbleH += float32(len(b.inline)) * (inlineImageH + 6)
			}
			if len(b.reactions) > 0 {
				b.h += 22
			}
			gap := float32(10)
			if m.Sender == lastSender && m.TS-lastTS < 5*60*1000 && m.TS >= lastTS {
				gap = 3
			} else if !m.Mine && !c.isDirect() {
				// The sender name sits inside the bubble, like Telegram's
				// group messages, so the bubble grows instead of the gap.
				b.showAuthor = true
				b.bubbleH += 16
			}
			b.h += b.bubbleH + gap
		}
		lastSender, lastTS = m.Sender, m.TS
		out = append(out, b)
		total += b.h
	}
	return out, total
}

func (c *Controller) isDirect() bool {
	r, ok := c.SelectedRoom()
	return ok && r.Direct
}

func (c *Controller) conversationViewport() (float32, float32) {
	return c.frame.headerH, c.frame.chatH - c.frame.headerH
}

func (c *Controller) maxChatScroll() float32 {
	_, total := c.conversationBlocks(&painter{cfg: c.cfg}, c.frame.chatW)
	_, h := c.conversationViewport()
	return clampMax(total-h, 0)
}

func (c *Controller) drawChat(p *painter, b uimath.Rect) {
	p.rect(b, light.chat, 0, zBack)
	c.drawChatHeader(p, b)
	viewTop := c.frame.headerH
	viewH := b.Height - viewTop
	if viewH <= 0 {
		return
	}
	p.clip(uimath.NewRect(b.X, b.Y+viewTop, b.Width, viewH))
	blocks, total := c.conversationBlocks(p, b.Width)
	y := b.Y + viewTop + viewH - total + c.chatOff
	for i := range blocks {
		blk := &blocks[i]
		if y+blk.h < b.Y+viewTop || y > b.Y+viewTop+viewH {
			y += blk.h
			continue
		}
		switch {
		case blk.date != "":
			c.drawDateChip(p, blk.date, b.X, y, b.Width)
		case blk.system:
			c.drawSystem(p, blk, b.X, y, b.Width)
		default:
			c.drawBubble(p, blk, b.X, y, b.Width)
		}
		y += blk.h
	}
	p.unclip()
	c.drawUploadProgress(p, b)
	c.drawPlayerBar(p, b)
	if toast := c.toastText(); toast != "" {
		w := p.measure(toast, 12) + 28
		if w > b.Width-40 {
			w = b.Width - 40
		}
		p.rect(uimath.NewRect(b.X+(b.Width-w)/2, b.Y+viewTop+viewH-52, w, 30),
			light.toast, 8, zFill)
		p.text(toast, b.X+(b.Width-w)/2+14, b.Y+viewTop+viewH-45, 12, w-28, light.accentText, zText)
	}
}

// headerButtonRect: 0 = search, 1 = info / side panel, 2 = more.
// The rightmost button keeps the same edge as the old single info button.
func (c *Controller) headerButtonRect(i int) uimath.Rect {
	f := c.frame
	const w, gap float32 = 36, 8
	x := f.leftW + f.chatW - 16 - 3*w - 2*gap + float32(i)*(w+gap)
	return uimath.NewRect(x, (f.headerH-30)/2, w, 30)
}

func (c *Controller) drawChatHeader(p *painter, b uimath.Rect) {
	h := c.frame.headerH
	p.rect(uimath.NewRect(b.X, b.Y, b.Width, h), light.page, 0, zFill)
	p.rect(uimath.NewRect(b.X, b.Y+h-1, b.Width, 1), light.line, 0, zFill)
	r, ok := c.SelectedRoom()
	if !ok {
		p.text("选择一段会话", b.X+20, b.Y+20, 15, b.Width-40, light.secondary, zText)
		return
	}
	// Telegram's title bar has no avatar: name and presence/member count
	// are stacked at the left edge of the conversation pane.
	tx := b.X + 20
	p.text(p.truncate(r.Name, 15, b.Width-160), tx, b.Y+12, 15, b.Width-160, light.text, zText)
	p.text(c.roomSubtitle(r), tx, b.Y+33, 11, b.Width-160, light.secondary, zText)
	for i, kind := range []string{"search", "panel", "more"} {
		btn := c.headerButtonRect(i)
		// Telegram's title bar icons sit directly on the window background;
		// a pill behind each one would read as three extra buttons.
		drawHeaderIcon(p, kind, btn.X+10, btn.Y+7, light.secondary, light.page)
	}
}

func drawHeaderIcon(p *painter, kind string, x, y float32, fg, bg uimath.Color) {
	_ = bg
	drawLinearIcon(p, kind, x-1, y-1, 18, fg)
}

func (c *Controller) roomSubtitle(r matrix.Room) string {
	if len(r.Typing) > 0 {
		return r.Typing[0] + " 正在输入…"
	}
	if r.Direct {
		c.presenceMu.RLock()
		p := c.presence[r.ID]
		c.presenceMu.RUnlock()
		if p != "" {
			return presenceLabel(p)
		}
		return "私聊"
	}
	if r.Members > 0 {
		return itoa(r.Members) + " 位成员"
	}
	return "群聊"
}

func (c *Controller) drawDateChip(p *painter, label string, x, y, width float32) {
	w := p.measure(label, 11) + 24
	chip := uimath.NewRect(x+(width-w)/2, y+6, w, dateChipH-6)
	p.rect(chip, light.dateChip, 10, zFill)
	p.text(label, chip.X+12, chip.Y+3, 11, 0, light.accentText, zText)
}

func (c *Controller) drawSystem(p *painter, b *convBlock, x, y, width float32) {
	w := float32(0)
	for _, line := range b.lines {
		if v := p.measure(line, 11); v > w {
			w = v
		}
	}
	w += 22
	if w > width-40 {
		w = width - 40
	}
	p.rect(uimath.NewRect(x+(width-w)/2, y+4, w, b.bubbleH),
		light.systemChip, 9, zFill)
	lh := p.lineHeight(11)
	for i, line := range b.lines {
		p.text(line, x+(width-w)/2+11, y+9+float32(i)*lh, 11, w-22, light.secondary, zText)
	}
}

func (c *Controller) drawBubble(p *painter, b *convBlock, x, y, width float32) {
	m := b.msg
	bg, meta := light.bubbleIn, light.muted
	bx := x + 16
	if m.Mine {
		bg, meta = light.bubbleOut, light.link
		bx = x + width - 16 - b.bubbleW
	}
	by := y
	authorH := float32(0)
	if b.showAuthor {
		authorH = 16
	}
	p.rect(uimath.NewRect(bx, by, b.bubbleW, b.bubbleH), bg, bubbleRadius, zFill)
	if b.showAuthor {
		name := m.SenderName
		if name == "" {
			name = matrix.SenderLabel(m.Sender, nil)
		}
		p.text(name, bx+11, by+6, 11, b.bubbleW-22, avatarColor(m.Sender), zText)
	}
	contentY := by + authorH
	// Telegram's bubble tail is a real triangle at the bottom corner. The
	// library's CmdTriangles makes it sharp without a rounded-rect hack.
	baseY := by + b.bubbleH
	if !m.Mine {
		p.triangle(uimath.NewVec2(bx+2, baseY-11),
			uimath.NewVec2(bx-8, baseY+7),
			uimath.NewVec2(bx+12, baseY+5), bg, zFill)
	} else {
		p.triangle(uimath.NewVec2(bx+b.bubbleW-12, baseY-5),
			uimath.NewVec2(bx+b.bubbleW+9, baseY+7),
			uimath.NewVec2(bx+b.bubbleW-2, baseY-11), bg, zFill)
	}
	lh := p.lineHeight(msgFontSize)
	quoteH := float32(0)
	if len(b.quote) > 0 {
		quoteH = float32(len(b.quote))*p.lineHeight(10) + 8
		quoteBG := light.quoteIn
		if m.Mine {
			quoteBG = light.quoteOut
		}
		p.rect(uimath.NewRect(bx+8, contentY+6, b.bubbleW-16, quoteH-4), quoteBG, 6, zFill)
		for i, line := range b.quote {
			p.text(line, bx+13, contentY+8+float32(i)*p.lineHeight(10), 10, b.bubbleW-26,
				quoteBGText(m.Mine), zText)
		}
	}
	for i := range b.lines {
		lx := bx + 11
		ly := contentY + 7 + quoteH + float32(i)*lh
		runs := b.runs[i]
		if len(runs) == 0 {
			runs = []styledRun{{Text: b.lines[i]}}
			for _, seg := range linkSegments(b.lines[i]) {
				if seg.URL != "" {
					runs = richRunsFromLinks(b.lines[i])
					break
				}
			}
		}
		for _, seg := range runs {
			w := p.measure(seg.Text, msgFontSize)
			if seg.Style == styleCode || seg.Style == styleCodeBlock {
				bg := light.line
				if seg.Style == styleCodeBlock {
					bg = light.codeBlockBg
				}
				p.rect(uimath.NewRect(lx-2, ly-1, w+4, lh), bg, 4, zFill)
			}
			p.text(seg.Text, lx, ly, msgFontSize, w, styleColor(seg.Style, m.Mine), zText)
			lx += w
		}
	}
	metaTop := by + b.bubbleH - 18
	if b.media {
		c.drawMediaCard(p, m.Attachment, bx+11, contentY+7+quoteH+float32(len(b.lines))*lh,
			b.bubbleW-22, b.mediaH-6, metaTop)
	}
	for i, r := range inlineImageRects(p, b, bx, contentY) {
		p.rect(r, light.mediaCard, 8, zFill)
		a := b.inline[i]
		if tex := c.thumbnailTexture(p, &a); tex != render.InvalidTexture {
			p.buf.DrawImage(render.ImageCmd{
				Tint:    uimath.ColorWhite,
				Texture: tex,
				DstRect: uimath.NewRect(r.X+2, r.Y+2, r.Width-4, r.Height-4),
				SrcRect: uimath.NewRect(0, 0, 1, 1),
				Corners: uimath.CornersAll(7),
			}, zText, 1)
		} else {
			p.text("[图片]", r.X+12, r.Y+inlineImageH/2-8, 11, 0, light.secondary, zText)
		}
	}
	if len(b.reactions) > 0 {
		rx := bx + 8
		for _, key := range b.reactions {
			label := key + " " + itoa(m.Reactions[key])
			w := p.measure(label, 10) + 16
			p.rect(uimath.NewRect(rx, by+b.bubbleH+2, w, 18), light.page, 9, zFill)
			p.rect(uimath.NewRect(rx, by+b.bubbleH+2, w, 18), light.line, 9, zFill)
			p.text(label, rx+8, by+b.bubbleH+5, 10, w-16, light.accent, zText)
			rx += w + 4
		}
	}
	if b.threadN > 0 || b.threadUnread > 0 {
		chip := uimath.NewRect(bx+8, by+b.bubbleH-40, b.bubbleW-16, 18)
		p.rect(chip, light.line, 6, zFill)
		label := "↳ " + itoa(b.threadN) + " 条回复"
		if b.threadUnread > 0 {
			label += " · " + itoa(b.threadUnread) + " 条未读"
		}
		p.text(label+" · 点击查看话题", chip.X+8, chip.Y+3,
			10, chip.Width-16, light.accent, zText)
	}
	if len(m.ReadBy) > 0 {
		p.text("已读 "+itoa(len(m.ReadBy)), bx+11, metaTop, 10, b.bubbleW-22, meta, zText)
	}
	clock := clockTime(m.TS)
	if m.Pinned {
		clock = "置顶 · " + clock
	}
	if m.Edited {
		clock = "已编辑 · " + clock
	}
	showChecks := m.Mine && !m.Pending && !m.Failed
	if m.Pending {
		clock += "  ⋯"
	} else if m.Failed {
		clock += "  !"
	}
	checkW := float32(0)
	if showChecks {
		checkW = 17
	}
	cw := p.measure(clock, 10)
	p.text(clock, bx+b.bubbleW-11-checkW-cw, metaTop, 10, 0, meta, zText)
	if showChecks {
		// Vector double-check, like Telegram's read receipt.
		cx := bx + b.bubbleW - 11 - 14
		for k := 0; k < 2; k++ {
			ox := cx + float32(k)*6
			p.polyline([]uimath.Vec2{
				{X: ox, Y: metaTop + 4},
				{X: ox + 3, Y: metaTop + 7},
				{X: ox + 9, Y: metaTop},
			}, 1.6, light.link, zText)
		}
	}
	if m.Failed {
		p.rect(uimath.NewRect(bx-12, by+b.bubbleH-20, 8, 8), light.badge, 4, zFill)
	}
}

// clickChat receives window-space coordinates (see surface.onMouse). Header
// hit regions come from headerButtonRect, the same source drawing uses.
func (c *Controller) clickChat(x, y float32) {
	if c.hitPlayer(x, y, c.chatRect()) {
		return
	}
	for i := 0; i < 3; i++ {
		if !inRect(x, y, c.headerButtonRect(i)) {
			continue
		}
		switch i {
		case 0:
			c.ovInput = ""
			c.openOverlay(ovSearch, "搜索消息")
		case 1:
			c.detailOn = !c.detailOn
			c.tree.MarkDirty(c.tree.Root())
		case 2:
			c.openOverlay(ovInfo, "")
		}
		return
	}
	if uri := c.hitInlineImage(x, y); uri != "" {
		c.openViewer(matrix.Message{Attachment: &matrix.Attachment{Kind: "m.image", URI: uri}})
		return
	}
	if link := c.hitLink(x, y); link != "" {
		if strings.HasPrefix(link, "mxc://") {
			c.openViewer(matrix.Message{Attachment: &matrix.Attachment{
				Kind: "m.image", URI: link,
			}})
		} else {
			openURL(link)
		}
		return
	}
	if root, ok := c.hitThreadChip(x, y); ok {
		c.openThreadRoom(c.selected, root)
		return
	}
	if m := c.hitBubble(x, y); m != nil && m.Attachment != nil {
		if isImageAttachment(m.Attachment) {
			c.openViewer(*m)
		} else {
			c.downloadAttachment(*m)
		}
	}
}

// hitInlineImage returns the mxc URI of an inline thumbnail under (x, y).
func (c *Controller) hitInlineImage(x, y float32) string {
	viewTop, viewH := c.conversationViewport()
	if y < viewTop || y > viewTop+viewH {
		return ""
	}
	p := &painter{cfg: c.cfg}
	blocks, total := c.conversationBlocks(p, c.frame.chatW)
	cy := viewTop + viewH - total + c.chatOff
	for i := range blocks {
		blk := &blocks[i]
		if cy+blk.h < viewTop || cy > viewTop+viewH {
			cy += blk.h
			continue
		}
		if blk.msg != nil && len(blk.inline) > 0 {
			by := cy
			if blk.showAuthor {
				by += 16 // sender name lives inside the bubble now
			}
			bx := c.frame.leftW + 16
			if blk.msg.Mine {
				bx = c.frame.leftW + c.frame.chatW - 16 - blk.bubbleW
			}
			for j, r := range inlineImageRects(p, blk, bx, by) {
				if x >= r.X && x <= r.X+r.Width && y >= r.Y && y <= r.Y+r.Height {
					return blk.inline[j].URI
				}
			}
		}
		cy += blk.h
	}
	return ""
}

// bubbleCount is a small observability hook used by layout tests.
func (c *Controller) bubbleCount() int {
	blocks, _ := c.conversationBlocks(&painter{cfg: c.cfg}, c.frame.chatW)
	n := 0
	for _, b := range blocks {
		if b.msg != nil && !b.system {
			n++
		}
	}
	return n
}

func quoteBGText(mine bool) uimath.Color {
	if mine {
		return light.bubbleOutText
	}
	return light.secondary
}

func presenceLabel(state string) string {
	switch state {
	case "online":
		return "在线"
	case "offline":
		return "离线"
	case "unavailable":
		return "离开"
	default:
		return state
	}
}
