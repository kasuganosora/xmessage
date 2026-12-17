package panel

import (
	"strings"

	"matrix-client/matrix"
)

// The search sheet has two modes. Local mode indexes decrypted, already
// loaded messages (works in encrypted rooms). Server mode calls POST /search
// for the full room history (plaintext only). Server searches are explicit:
// a network round-trip on every keystroke would be both slow and rate-limited.

type serverSearchState struct {
	enabled  bool
	allRooms bool
	term     string
	hits     []matrix.SearchHit
	next     string
	count    int
	busy     bool
	note     string
}

func (c *Controller) searchRows(query string) []overlayRow {
	if c.session == nil {
		return []overlayRow{{Key: "hint", Label: "演示模式没有可搜索的历史"}}
	}
	if !c.srvSearch.enabled {
		return c.localSearchRows(query)
	}
	return c.serverSearchRows(query)
}

func (c *Controller) localSearchRows(query string) []overlayRow {
	hits := c.session.SearchMessages(query)
	rows := make([]overlayRow, 0, len(hits)+1)
	rows = append(rows, overlayRow{
		Key: "search:mode", Label: "模式：本地已加载消息",
		Sub: "点击切换到服务端全文检索（可搜全部历史）",
	})
	for _, m := range hits {
		label := m.SenderName + "：" + strings.ReplaceAll(m.Body, "\n", " ")
		rows = append(rows, overlayRow{
			Key: "goto:" + m.RoomID + "|" + m.ID, Label: label,
			Sub: matrix.DayKey(m.TS) + " · " + clockTime(m.TS),
		})
	}
	return rows
}

func (c *Controller) serverSearchRows(query string) []overlayRow {
	scope := "当前房间"
	if c.srvSearch.allRooms {
		scope = "全部已加入房间"
	}
	term := strings.TrimSpace(query)
	rows := []overlayRow{
		{Key: "search:mode", Label: "模式：服务端全文检索", Sub: "点击切回本地已加载消息"},
		{Key: "search:scope", Label: "范围：" + scope, Sub: "点击切换范围（加密房间不参与服务端检索）"},
		{Key: "search:run", Label: "搜索服务端历史",
			Sub: "关键词 " + nonEmpty(term, "（空）") + " · 按时间排序 · 每页 20 条"},
	}
	if c.srvSearch.busy {
		return append(rows, overlayRow{Key: "hint", Label: "正在检索服务端历史…"})
	}
	if c.srvSearch.note != "" {
		rows = append(rows, overlayRow{Key: "hint", Label: c.srvSearch.note})
	}
	if c.srvSearch.term != "" && c.srvSearch.term != term {
		rows = append(rows, overlayRow{
			Key: "hint", Label: "关键词已改变，重新点「搜索服务端历史」"})
		return rows
	}
	for _, h := range c.srvSearch.hits {
		if h.EventID == "" || h.RoomID == "" {
			continue // no /context anchor: never show a dead jump row
		}
		body := strings.ReplaceAll(h.Body, "\n", " ")
		label := nonEmpty(h.Sender, "未知发送者") + "：" + body
		sub := h.RoomID + " · " + matrix.DayKey(h.TS) + " " + clockTime(h.TS)
		if h.Highlight != "" {
			sub = "命中 " + h.Highlight + " · " + sub
		}
		rows = append(rows, overlayRow{
			Key:   "goto:" + h.RoomID + "|" + h.EventID,
			Label: label, Sub: sub,
		})
	}
	if c.srvSearch.next != "" {
		rows = append(rows, overlayRow{
			Key: "search:page", Label: "下一页 ›",
			Sub: "服务端共 " + itoa(c.srvSearch.count) + " 条命中"})
	}
	if c.srvSearch.term != "" && len(c.srvSearch.hits) == 0 {
		rows = append(rows, overlayRow{Key: "hint", Label: "服务端没有匹配的明文消息"})
	}
	return rows
}

func (c *Controller) searchAction(op string) {
	switch op {
	case "mode":
		c.srvSearch.enabled = !c.srvSearch.enabled
		c.resetServerSearch()
	case "scope":
		c.srvSearch.allRooms = !c.srvSearch.allRooms
		c.resetServerSearch()
	case "run":
		c.runServerSearch("")
	case "page":
		if c.srvSearch.next != "" {
			c.runServerSearch(c.srvSearch.next)
		}
	}
	c.ovRows = c.searchRows(c.ovInput)
	c.ovPage = 0
	c.markDirty()
}

func (c *Controller) resetServerSearch() {
	c.srvSearch.term = ""
	c.srvSearch.hits = nil
	c.srvSearch.next = ""
	c.srvSearch.count = 0
	c.srvSearch.note = ""
}

func (c *Controller) runServerSearch(next string) {
	term := strings.TrimSpace(c.ovInput)
	if term == "" {
		c.showToast("先填写搜索关键词")
		return
	}
	if c.session == nil || c.srvSearch.busy {
		return
	}
	q := matrix.SearchQuery{Term: term, OrderBy: "recent", NextBatch: next}
	if !c.srvSearch.allRooms {
		q.RoomIDs = []string{c.selected}
	}
	c.srvSearch.busy = true
	c.srvSearch.note = ""
	c.ovRows = c.searchRows(c.ovInput)
	c.markDirty()
	go func() {
		res, err := c.session.SearchMessagesServer(c.ctx, q)
		c.postUI(func() {
			c.srvSearch.busy = false
			if err != nil {
				c.srvSearch.note = "服务端检索失败：" + err.Error()
			} else {
				c.srvSearch.term = term
				c.srvSearch.count = res.Count
				c.srvSearch.next = res.NextBatch
				if next != "" {
					c.srvSearch.hits = append(c.srvSearch.hits, res.Hits...)
				} else {
					c.srvSearch.hits = res.Hits
				}
			}
			c.ovRows = c.searchRows(c.ovInput)
			c.ovPage = 0
			c.markDirty()
		})
	}()
}
