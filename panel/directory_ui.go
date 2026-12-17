package panel

import (
	"strings"

	uimath "github.com/kasuganosora/ui/math"

	"matrix-client/matrix"
)

// Dedicated public directory filter sheet. The old single-line input
// ("server=example.org keywords") is kept as a shortcut, but server, keyword,
// room type and page size now have their own controls and are sent together
// in one /publicRooms filter object.

const (
	dirFieldServer = iota
	dirFieldSearch
)

var directoryTypes = []struct {
	value string
	label string
}{
	{"", "全部类型"},
	{"m.space", "只看空间"},
	{"room", "只看普通房间"},
}

var directoryLimits = []int{10, 20, 50}

type directoryFilter struct {
	server   string
	search   string
	roomType string
	limit    int
	field    int
}

func defaultDirectoryFilter() directoryFilter {
	return directoryFilter{limit: 20, field: dirFieldSearch}
}

func (f directoryFilter) query(since string) matrix.DirectoryQuery {
	return matrix.DirectoryQuery{
		Server: f.server, Search: f.search, Since: since,
		Limit: f.limit, RoomType: f.roomType,
	}.Normalized()
}

func (f directoryFilter) typeLabel() string {
	for _, t := range directoryTypes {
		if t.value == f.roomType {
			return t.label
		}
	}
	return directoryTypes[0].label
}

func (f directoryFilter) limitIndex() int {
	for i, n := range directoryLimits {
		if n == f.limit {
			return i
		}
	}
	return 1
}

func (c *Controller) directoryFieldRect(b uimath.Rect, i int) uimath.Rect {
	return uimath.NewRect(b.X+20, b.Y+96+float32(i)*52, b.Width-40, 36)
}

func (c *Controller) directoryTypeRect(b uimath.Rect) uimath.Rect {
	return uimath.NewRect(b.X+20, b.Y+210, 250, 36)
}

func (c *Controller) directoryLimitRect(b uimath.Rect) uimath.Rect {
	return uimath.NewRect(b.X+290, b.Y+210, 250, 36)
}

func (c *Controller) directoryApplyRect(b uimath.Rect) uimath.Rect {
	return uimath.NewRect(b.X+20, b.Y+b.Height-60, 200, 36)
}

func (c *Controller) directoryResetRect(b uimath.Rect) uimath.Rect {
	return uimath.NewRect(b.X+240, b.Y+b.Height-60, 120, 36)
}

// placeDirectoryInput keeps the single shared Input widget on whichever
// field is being edited, so typing never has to be parsed out of a combined
// "server=... keyword" string.
func (c *Controller) placeDirectoryInput(b uimath.Rect) {
	r := c.directoryFieldRect(b, c.dirFilter.field)
	c.set(c.modalInput, r.X+130, r.Y+2, r.Width-150, 32)
}

func (c *Controller) showDirectoryFilter() {
	if c.dirFilter.limit == 0 {
		c.dirFilter = defaultDirectoryFilter()
	}
	c.ovInput = ""
	c.openOverlay(ovDirectory, "公开目录筛选")
	c.modalInput.SetValue(c.dirFilter.fieldValue())
	c.modalInput.SetPlaceholder("留空表示不过滤")
}

func (f directoryFilter) fieldValue() string {
	if f.field == dirFieldServer {
		return f.server
	}
	return f.search
}

func (c *Controller) commitDirectoryInput() {
	if c.ovKind != ovDirectory {
		return
	}
	value := strings.TrimSpace(c.modalInput.Value())
	if c.dirFilter.field == dirFieldServer {
		c.dirFilter.server = value
	} else {
		c.dirFilter.search = value
	}
}

func (c *Controller) selectDirectoryField(i int) {
	c.commitDirectoryInput()
	c.dirFilter.field = i
	c.modalInput.SetValue(c.dirFilter.fieldValue())
	c.place(c.width, c.height)
	c.markDirty()
}

func (c *Controller) drawDirectoryFilter(p *painter, b uimath.Rect) {
	for i, name := range []string{"服务器", "关键词"} {
		r := c.directoryFieldRect(b, i)
		bg := light.hover
		if c.dirFilter.field == i {
			bg = light.line
		}
		p.rect(r, bg, 8, zFill)
		p.text(name, r.X+12, r.Y+11, 12, 110, light.secondary, zText)
		if c.dirFilter.field != i {
			value := c.dirFilter.server
			if i == dirFieldSearch {
				value = c.dirFilter.search
			}
			if value == "" {
				value = "（未设置）"
			}
			p.text(p.truncate(value, 12, r.Width-150), r.X+142, r.Y+11,
				12, r.Width-160, light.text, zText)
		}
	}
	for _, item := range []struct {
		r     uimath.Rect
		label string
	}{
		{c.directoryTypeRect(b), "类型：" + c.dirFilter.typeLabel()},
		{c.directoryLimitRect(b), "每页 " + itoa(c.dirFilter.limit) + " 条"},
	} {
		p.rect(item.r, light.hover, 8, zFill)
		p.text(item.label, item.r.X+12, item.r.Y+11, 12, item.r.Width-24, light.accent, zText)
	}
	apply := c.directoryApplyRect(b)
	p.rect(apply, light.accent, 8, zFill)
	p.text("应用筛选并浏览", apply.X+14, apply.Y+9, 12, apply.Width-20, light.accentText, zText)
	reset := c.directoryResetRect(b)
	p.rect(reset, light.hover, 8, zFill)
	p.text("重置", reset.X+14, reset.Y+9, 12, reset.Width-20, light.secondary, zText)
	p.text("点击字段后输入；类型走 filter.room_types（普通房间为 null），翻页保留同一组筛选",
		b.X+20, b.Y+b.Height-22, 10, b.Width-40, light.muted, zText)
}

func (c *Controller) clickDirectoryFilter(x, y float32, b uimath.Rect) bool {
	if !inRect(x, y, b) {
		c.closeOverlay()
		return true
	}
	for i := 0; i < 2; i++ {
		if inRect(x, y, c.directoryFieldRect(b, i)) {
			c.selectDirectoryField(i)
			return true
		}
	}
	if inRect(x, y, c.directoryTypeRect(b)) {
		c.commitDirectoryInput()
		idx := 0
		for i, t := range directoryTypes {
			if t.value == c.dirFilter.roomType {
				idx = (i + 1) % len(directoryTypes)
				break
			}
		}
		c.dirFilter.roomType = directoryTypes[idx].value
		c.markDirty()
		return true
	}
	if inRect(x, y, c.directoryLimitRect(b)) {
		c.commitDirectoryInput()
		c.dirFilter.limit = directoryLimits[(c.dirFilter.limitIndex()+1)%len(directoryLimits)]
		c.markDirty()
		return true
	}
	if inRect(x, y, c.directoryResetRect(b)) {
		c.dirFilter = defaultDirectoryFilter()
		c.modalInput.SetValue("")
		c.place(c.width, c.height)
		c.markDirty()
		return true
	}
	if inRect(x, y, c.directoryApplyRect(b)) {
		c.commitDirectoryInput()
		c.showPublicRoomsFiltered("")
		return true
	}
	return true
}

// showPublicRoomsFiltered keeps the active filter for subsequent pages and
// hops back to the UI thread before touching the widget tree.
func (c *Controller) showPublicRoomsFiltered(since string) {
	if c.session == nil {
		c.showToast("未连接 homeserver")
		return
	}
	query := c.dirFilter.query(since)
	// Snapshot UI-owned state before the worker starts: dirFilter is mutated by
	// overlay clicks on the Layout thread, so reading it here would race.
	typeLabel := c.dirFilter.typeLabel()
	epoch := c.ovEpoch()
	go func() {
		page, err := c.session.PublicRoomsFiltered(c.ctx, query)
		if err != nil {
			c.postUI(func() { c.showToast("读取目录失败：" + err.Error()) })
			return
		}
		rows := make([]overlayRow, 0, len(page.Chunk)+2)
		rows = append(rows, overlayRow{
			Key: "dir:filter", Label: "⚙ 修改筛选",
			Sub: "服务器 " + nonEmpty(query.Server, "本服务器") + " · " +
				nonEmpty(query.Search, "全部关键词") + " · " + typeLabel +
				" · 每页 " + itoa(query.Limit) + " 条",
		})
		for _, r := range page.Chunk {
			label := r.Name
			if label == "" {
				label = r.ID
			}
			sub := itoa(r.Members) + " 位成员 · " + r.ID
			if r.RoomType == "m.space" {
				sub = "空间 · " + sub
			}
			rows = append(rows, overlayRow{Key: "join:" + r.ID, Label: label, Sub: sub})
		}
		if page.Next != "" {
			rows = append(rows, overlayRow{
				Key:   "page:public|" + query.Server + "|" + page.Next,
				Label: "下一页 ›", Sub: "按同一组筛选继续浏览"})
		}
		if len(rows) == 1 {
			rows = append(rows, overlayRow{Key: "hint", Label: "没有匹配的公开房间"})
		}
		c.publishUI(epoch, func() { c.openList("公开房间目录", rows) })
	}()
}
