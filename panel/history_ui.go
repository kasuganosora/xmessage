package panel

import "sync"

// History pagination is triggered when the user scrolls to the oldest
// retained message. The background goroutine only sets an anchor; the actual
// scroll compensation is applied in refresh(), which runs on the UI thread
// and is the only place allowed to touch c.messages.
type historyState struct {
	sync.Mutex
	loading bool
	pending bool
	oldMax  float32
}

func (c *Controller) loadMoreHistory() {
	if c.session == nil || c.selected == "" {
		return
	}
	c.hist.Lock()
	if c.hist.loading {
		c.hist.Unlock()
		return
	}
	c.hist.loading = true
	c.hist.oldMax = c.maxChatScroll()
	c.hist.Unlock()
	room := c.selected
	go func() {
		n, err := c.session.LoadHistory(c.ctx, room)
		c.hist.Lock()
		c.hist.loading = false
		c.hist.pending = err == nil && n > 0
		c.hist.Unlock()
		if err != nil {
			c.showToast("加载历史失败：" + err.Error())
		}
		c.tree.MarkDirty(c.tree.Root())
	}()
}

// applyHistoryAnchor keeps the viewport on the same messages when older rows
// are prepended. Called from refresh on the UI thread.
func (c *Controller) applyHistoryAnchor() {
	c.hist.Lock()
	defer c.hist.Unlock()
	if !c.hist.pending {
		return
	}
	c.hist.pending = false
	newMax := c.maxChatScroll()
	c.chatOff = clamp(c.chatOff+(newMax-c.hist.oldMax), 0, newMax)
}

// applyAnchor centres a /context jump target in the viewport. The chat is
// bottom-anchored (chatOff=0 at the newest row), so the offset of a block is
// measured from the top of the whole transcript.
func (c *Controller) applyAnchor() {
	if c.anchorID == "" {
		return
	}
	blocks, total := c.conversationBlocks(&painter{cfg: c.cfg}, c.frame.chatW)
	_, viewH := c.conversationViewport()
	var pos float32
	found := false
	for _, b := range blocks {
		if b.msg != nil && b.msg.ID == c.anchorID {
			found = true
			break
		}
		pos += b.h
	}
	c.anchorID = ""
	if !found {
		return
	}
	c.chatOff = clamp(total-pos-viewH/2, 0, c.maxChatScroll())
}
