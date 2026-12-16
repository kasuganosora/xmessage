package panel

import (
	"strings"

	uimath "github.com/kasuganosora/ui/math"

	"matrix-client/matrix"
)

// Thread pane. A thread is not a second transcript in the Store: /sync keeps
// thread replies in the room timeline (with ThreadRoot set), and /relations
// can add older replies the retained 2000 rows no longer cover. The sheet
// unions both views, keeps its own paging and sends m.thread replies with
// the inner m.in_reply_to pointing at the newest known event.

const threadRowsPerPage = 5
const threadRowH = 62.0

func (c *Controller) threadSendRect(b uimath.Rect) uimath.Rect {
	return uimath.NewRect(b.X+b.Width-120, b.Y+b.Height-60, 100, 34)
}

// threadSubscribeRect is the per-thread notification preference toggle.
func (c *Controller) threadSubscribeRect(b uimath.Rect) uimath.Rect {
	return uimath.NewRect(b.X+20, b.Y+b.Height-60, 140, 34)
}

func (c *Controller) threadPageRect(b uimath.Rect, i int) uimath.Rect {
	return uimath.NewRect(b.X+20+float32(i)*110, b.Y+444, 100, 28)
}

func (c *Controller) threadReplyRect(b uimath.Rect, i int) uimath.Rect {
	return uimath.NewRect(b.X+20, b.Y+126+float32(i)*threadRowH, b.Width-40, threadRowH-6)
}

func (c *Controller) threadSnapshot() []matrix.Message {
	c.threadMu.Lock()
	defer c.threadMu.Unlock()
	return append([]matrix.Message(nil), c.threadMsgs...)
}

func (c *Controller) setThreadMessages(ms []matrix.Message) {
	c.threadMu.Lock()
	c.threadMsgs = ms
	c.threadMu.Unlock()
	c.postUI(c.markDirty)
}

func (c *Controller) threadRootMessage() (matrix.Message, bool) {
	for _, m := range c.threadSnapshot() {
		if m.ID == c.threadRoot {
			return m, true
		}
	}
	for _, m := range c.messages[c.threadRoom] {
		if m.ID == c.threadRoot {
			return m, true
		}
	}
	return matrix.Message{ID: c.threadRoot}, false
}

func (c *Controller) threadReplies() []matrix.Message {
	out := make([]matrix.Message, 0, len(c.threadMsgs))
	for _, m := range c.threadSnapshot() {
		if m.ID != c.threadRoot && m.ThreadRoot == c.threadRoot {
			out = append(out, m)
		}
	}
	return out
}

func (c *Controller) threadPages() int {
	n := len(c.threadReplies())
	return (n + threadRowsPerPage - 1) / threadRowsPerPage
}

func (c *Controller) visibleThreadReplies() []matrix.Message {
	replies := c.threadReplies()
	start := c.threadPage * threadRowsPerPage
	if start >= len(replies) {
		return nil
	}
	end := start + threadRowsPerPage
	if end > len(replies) {
		end = len(replies)
	}
	return replies[start:end]
}

// hitThreadChip maps a click in the last 22px of a bubble back to the root
// event. It uses the same block geometry as drawing and hitBubble so the chip
// cannot drift from its painted position after wrapping or a resize.
func (c *Controller) hitThreadChip(x, y float32) (string, bool) {
	viewTop, viewH := c.conversationViewport()
	if y < viewTop || y > viewTop+viewH {
		return "", false
	}
	blocks, total := c.conversationBlocks(&painter{cfg: c.cfg}, c.frame.chatW)
	cy := viewTop + viewH - total + c.chatOff
	for i := range blocks {
		blk := &blocks[i]
		if cy+blk.h < viewTop || cy > viewTop+viewH {
			cy += blk.h
			continue
		}
		if blk.msg != nil && !blk.system && (blk.threadN > 0 || blk.threadUnread > 0) {
			chipTop := cy + blk.bubbleH - 40
			if y >= chipTop && y <= chipTop+18 {
				bx := c.frame.leftW + 16
				if blk.msg.Mine {
					bx = c.frame.leftW + c.frame.chatW - 16 - blk.bubbleW
				}
				if x >= bx+8 && x <= bx+blk.bubbleW-8 {
					return blk.msg.ID, true
				}
			}
		}
		cy += blk.h
	}
	return "", false
}

// openThread is the context-menu entry point; openThreadRoom is the shared
// implementation so a bubble chip and a menu row cannot diverge.
func (c *Controller) openThread(m matrix.Message) {
	c.openThreadRoom(c.selected, m.ID)
}

func (c *Controller) openThreadRoom(roomID, rootID string) {
	if rootID == "" || strings.HasPrefix(rootID, "local:") {
		c.showToast("该消息尚未同步到服务器，无法开启话题")
		return
	}
	c.threadRoom, c.threadRoot = roomID, rootID
	c.threadPage = 0
	c.ovInput = ""
	c.setThreadMessages(c.store.ThreadMessages(roomID, rootID))
	c.threadMu.Lock()
	c.threadSubscribed, c.threadAuto, c.threadSubKnown = false, false, false
	c.threadMu.Unlock()
	c.openOverlay(ovThread, "话题讨论")
	c.modalInput.SetValue("")
	c.modalInput.SetPlaceholder("回复话题…")
	if c.session == nil || c.demo {
		return
	}
	c.store.ClearThreadUnread(roomID, rootID)
	go func() {
		c.setThreadMessages(c.session.ThreadMessages(c.ctx, roomID, rootID))
		c.markThreadRead(roomID, rootID)
		subscribed, automatic, err := c.session.ThreadSubscription(c.ctx, roomID, rootID)
		c.postUI(func() {
			c.threadMu.Lock()
			c.threadSubKnown = err == nil
			c.threadSubscribed, c.threadAuto = subscribed, automatic
			c.threadMu.Unlock()
			c.markDirty()
			if err != nil {
				c.showToast("无法读取话题通知偏好：" + err.Error())
			}
		})
	}()
}

// markThreadRead posts an m.read receipt scoped to the thread root. Synapse
// requires the event ID to belong to that thread, so use the newest known
// reply (or the root when no replies exist).
func (c *Controller) markThreadRead(roomID, rootID string) {
	if c.session == nil {
		return
	}
	eventID := rootID
	for _, m := range c.threadSnapshot() {
		if m.ThreadRoot == rootID || m.ID == rootID {
			if m.TS > 0 {
				eventID = m.ID
			}
		}
	}
	if err := c.session.MarkThreadRead(c.ctx, roomID, rootID, eventID); err != nil {
		c.postUI(func() { c.showToast("话题已读回执失败：" + err.Error()) })
	}
}

func (c *Controller) toggleThreadSubscription() {
	if c.session == nil || c.demo {
		c.showToast("演示模式不能修改话题通知偏好")
		return
	}
	c.threadMu.Lock()
	subscribed := c.threadSubscribed
	auto := c.threadAuto
	c.threadMu.Unlock()
	room, root := c.threadRoom, c.threadRoot
	go func() {
		var err error
		if subscribed || auto {
			err = c.session.UnsubscribeThread(c.ctx, room, root)
		} else {
			err = c.session.SubscribeThread(c.ctx, room, root)
		}
		c.postUI(func() {
			if err != nil {
				c.showToast("修改话题通知偏好失败：" + err.Error())
				return
			}
			c.threadMu.Lock()
			c.threadSubscribed = !subscribed && !auto
			c.threadAuto = false
			c.threadSubKnown = true
			c.threadMu.Unlock()
			c.showToast("已更新话题通知偏好")
			c.markDirty()
		})
	}()
}

func (c *Controller) threadSubscriptionLabel() string {
	c.threadMu.Lock()
	defer c.threadMu.Unlock()
	switch {
	case c.threadAuto:
		return "✓ 自动订阅中"
	case c.threadSubscribed:
		return "✓ 已订阅通知"
	case !c.threadSubKnown:
		return "读取通知偏好…"
	default:
		return "○ 订阅话题通知"
	}
}

func (c *Controller) drawThread(p *painter, b uimath.Rect) {
	root, found := c.threadRootMessage()
	card := uimath.NewRect(b.X+20, b.Y+52, b.Width-40, 64)
	p.rect(card, light.hover, 8, zFill)
	if found {
		p.text(p.truncate(root.SenderName, 11, card.Width-20), card.X+12, card.Y+8,
			11, card.Width-20, light.accent, zText)
		body := strings.ReplaceAll(root.Body, "\n", " ")
		p.text(p.truncate(body, 12, card.Width-20), card.X+12, card.Y+28,
			12, card.Width-20, light.text, zText)
	} else {
		p.text("话题根消息不在本地缓存中", card.X+12, card.Y+22, 12, card.Width-20, light.muted, zText)
	}
	replies := c.threadReplies()
	if len(replies) == 0 {
		p.text("还没有回复；在下方输入框开启话题", b.X+24, b.Y+150, 12, b.Width-48, light.muted, zText)
	} else {
		p.text("共 "+itoa(len(replies))+" 条回复", b.X+20, b.Y+122, 10, b.Width-40, light.muted, zText)
	}
	if n := c.store.ThreadUnreadCount(c.threadRoom, c.threadRoot); n > 0 {
		p.text(itoa(n)+" 条未读（打开话题时已发已读回执）", b.X+20, b.Y+108,
			10, b.Width-40, light.accent, zText)
	}
	for i, m := range c.visibleThreadReplies() {
		r := c.threadReplyRect(b, i)
		p.rect(r, light.hover, 8, zFill)
		name := m.SenderName
		if name == "" {
			name = matrix.SenderLabel(m.Sender, nil)
		}
		p.text(p.truncate(name, 11, r.Width-90), r.X+10, r.Y+7, 11, r.Width-90, light.accent, zText)
		p.text(clockTime(m.TS), r.X+r.Width-70, r.Y+8, 10, 60, light.muted, zText)
		body := strings.ReplaceAll(m.Body, "\n", " ")
		p.text(p.truncate(body, 11, r.Width-20), r.X+10, r.Y+27, 11, r.Width-20, light.text, zText)
	}
	if pages := c.threadPages(); pages > 1 {
		for i, label := range []string{"‹ 上一页", "下一页 ›"} {
			r := c.threadPageRect(b, i)
			enabled := (i == 0 && c.threadPage > 0) || (i == 1 && c.threadPage < pages-1)
			bg, fg := light.hover, light.muted
			if enabled {
				bg, fg = light.accent, light.accentText
			}
			p.rect(r, bg, 6, zFill)
			p.text(label, r.X+12, r.Y+7, 10, r.Width-16, fg, zText)
		}
		p.text("第 "+itoa(c.threadPage+1)+"/"+itoa(pages)+" 页", b.X+250, b.Y+451,
			10, b.Width-280, light.muted, zText)
	}
	sub := c.threadSubscribeRect(b)
	p.rect(sub, light.hover, 8, zFill)
	p.text(c.threadSubscriptionLabel(), sub.X+10, sub.Y+9, 10, sub.Width-16, light.accent, zText)
	send := c.threadSendRect(b)
	p.rect(send, light.accent, 8, zFill)
	p.text("发送回复", send.X+14, send.Y+8, 12, send.Width-16, light.accentText, zText)
	p.text("回复会带上 m.thread 关联，不进入主时间线的排版", b.X+20, b.Y+b.Height-22,
		10, b.Width-160, light.muted, zText)
}

func (c *Controller) clickThread(x, y float32, b uimath.Rect) bool {
	if !inRect(x, y, b) {
		c.closeOverlay()
		return true
	}
	if inRect(x, y, c.threadSendRect(b)) {
		c.sendThreadReply()
		return true
	}
	if inRect(x, y, c.threadSubscribeRect(b)) {
		c.toggleThreadSubscription()
		return true
	}
	if c.threadPages() > 1 {
		for i := 0; i < 2; i++ {
			if !inRect(x, y, c.threadPageRect(b, i)) {
				continue
			}
			next := c.threadPage + i*2 - 1
			if next >= 0 && next < c.threadPages() {
				c.threadPage = next
				if c.tree != nil {
					c.tree.MarkDirty(c.tree.Root())
				}
			}
			return true
		}
	}
	return true
}

func (c *Controller) sendThreadReply() {
	text := strings.TrimSpace(c.modalInput.Value())
	if text == "" {
		c.showToast("先填写回复内容")
		return
	}
	if c.session == nil || c.demo {
		c.showToast("演示模式不能发送话题回复")
		return
	}
	c.modalInput.SetValue("")
	room, root := c.threadRoom, c.threadRoot
	go func() {
		if _, err := c.session.SendThreadReply(c.ctx, room, root, text); err != nil {
			c.postUI(func() { c.showToast("话题回复失败：" + err.Error()) })
			return
		}
		c.setThreadMessages(c.session.ThreadMessages(c.ctx, room, root))
		c.markThreadRead(room, root)
		c.postUI(func() { c.showToast("已发送话题回复") })
	}()
}

// refreshThread is called from refresh(): a live /sync can add a thread
// reply while the sheet is open, and the sheet must not show stale data.
func (c *Controller) refreshThread() {
	if c.ovKind != ovThread {
		return
	}
	// Merge rather than replace: the /relations fetch may have added older
	// replies that the retained timeline no longer holds.
	c.setThreadMessages(matrix.MergeThreadMessages(
		c.store.ThreadMessages(c.threadRoom, c.threadRoot), c.threadSnapshot()))
	if c.threadPage >= c.threadPages() {
		c.threadPage = 0
	}
}
