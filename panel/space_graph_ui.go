package panel

import (
	"strings"

	uimath "github.com/kasuganosora/ui/math"
)

// Drag-and-drop space hierarchy editor. Candidates on the left are joined
// rooms/spaces from the local store; dropping one into "子房间" writes
// m.space.child on the selected room, dropping into "父空间" writes
// m.space.parent. Links already in a zone have a remove hit region that
// writes the spec's empty content to delete them. The generic row overlay
// can't express a drag gesture, so this sheet uses its own geometry and
// MouseDown/MouseMove/MouseUp handlers on the overlay surface.

const spaceGraphRowsPerPage = 6

const (
	spaceZoneChild = iota
	spaceZoneParent
)

type spaceNode struct {
	id      string
	name    string
	isSpace bool
}

type spaceDrag struct {
	node *spaceNode
	x, y float32
}

type spaceGraphState struct {
	room          string
	candidates    []spaceNode
	page          int
	drag          *spaceDrag
	pending       bool
	suppressClick bool
}

func (c *Controller) spaceCandidateRect(b uimath.Rect, i int) uimath.Rect {
	return uimath.NewRect(b.X+20, b.Y+92+float32(i)*52, 300, 46)
}

func (c *Controller) spaceZoneRect(b uimath.Rect, zone int) uimath.Rect {
	if zone == spaceZoneChild {
		return uimath.NewRect(b.X+340, b.Y+92, b.Width-360, 200)
	}
	return uimath.NewRect(b.X+340, b.Y+310, b.Width-360, 155)
}

func (c *Controller) spaceLinkRect(b uimath.Rect, zone, i int) uimath.Rect {
	z := c.spaceZoneRect(b, zone)
	return uimath.NewRect(z.X+10, z.Y+34+float32(i)*32, z.Width-20, 28)
}

func (c *Controller) spaceRemoveRect(b uimath.Rect, zone, i int) uimath.Rect {
	r := c.spaceLinkRect(b, zone, i)
	return uimath.NewRect(r.X+r.Width-28, r.Y+2, 24, 24)
}

func (c *Controller) spaceGraphPageRect(b uimath.Rect, i int) uimath.Rect {
	return uimath.NewRect(b.X+20+float32(i)*110, b.Y+b.Height-56, 100, 32)
}

func (c *Controller) spaceGraphBackRect(b uimath.Rect) uimath.Rect {
	return uimath.NewRect(b.X+b.Width-160, b.Y+b.Height-56, 140, 32)
}

func (c *Controller) spaceGraphPages() int {
	return (len(c.spaceGraph.candidates) + spaceGraphRowsPerPage - 1) / spaceGraphRowsPerPage
}

func (c *Controller) visibleSpaceNodes() []spaceNode {
	start := c.spaceGraph.page * spaceGraphRowsPerPage
	if start >= len(c.spaceGraph.candidates) {
		return nil
	}
	end := start + spaceGraphRowsPerPage
	if end > len(c.spaceGraph.candidates) {
		end = len(c.spaceGraph.candidates)
	}
	return c.spaceGraph.candidates[start:end]
}

func (c *Controller) spaceGraphLinks() (children, parents []string) {
	r, ok := c.SelectedRoom()
	if !ok {
		return nil, nil
	}
	return append([]string(nil), r.SpaceChildren...), append([]string(nil), r.SpaceParents...)
}

func (c *Controller) showSpaceGraph() {
	r, ok := c.SelectedRoom()
	if !ok {
		return
	}
	c.spaceGraph = spaceGraphState{room: c.selected}
	for _, room := range c.rooms {
		if room.ID == "" || room.ID == c.selected {
			continue
		}
		name := room.Name
		if name == "" {
			name = room.ID
		}
		c.spaceGraph.candidates = append(c.spaceGraph.candidates,
			spaceNode{id: room.ID, name: name, isSpace: room.IsSpace})
	}
	c.openOverlay(ovSpaceGraph, "空间层级 · "+r.Name)
}

func (c *Controller) hitSpaceCandidate(x, y float32, b uimath.Rect) (*spaceNode, bool) {
	for i := range c.visibleSpaceNodes() {
		if inRect(x, y, c.spaceCandidateRect(b, i)) {
			nodes := c.visibleSpaceNodes()
			return &nodes[i], true
		}
	}
	return nil, false
}

func (c *Controller) hitSpaceZone(x, y float32, b uimath.Rect) int {
	for zone := spaceZoneChild; zone <= spaceZoneParent; zone++ {
		if inRect(x, y, c.spaceZoneRect(b, zone)) {
			return zone
		}
	}
	return -1
}

func (c *Controller) spaceGraphMouseDown(x, y float32) {
	if c.ovKind != ovSpaceGraph {
		return
	}
	// A drag that ends off the overlay surface produces no synthetic click,
	// so its suppressClick flag would otherwise swallow the *next* real
	// click. Every new press starts a fresh gesture.
	c.spaceGraph.suppressClick = false
	if c.spaceGraph.pending {
		return
	}
	b := c.overlayBounds(c.width, c.height)
	if node, ok := c.hitSpaceCandidate(x, y, b); ok {
		copy := *node
		c.spaceGraph.drag = &spaceDrag{node: &copy, x: x, y: y}
		c.markDirty()
	}
}

func (c *Controller) spaceGraphMouseMove(x, y float32) {
	if c.ovKind != ovSpaceGraph || c.spaceGraph.drag == nil {
		return
	}
	c.spaceGraph.drag.x, c.spaceGraph.drag.y = x, y
	c.markDirty()
}

func (c *Controller) spaceGraphMouseUp(x, y float32) {
	if c.ovKind != ovSpaceGraph || c.spaceGraph.drag == nil {
		return
	}
	drag := c.spaceGraph.drag
	c.spaceGraph.drag = nil
	c.spaceGraph.suppressClick = true
	b := c.overlayBounds(c.width, c.height)
	if zone := c.hitSpaceZone(x, y, b); zone >= 0 {
		c.applySpaceDrop(zone, drag.node)
	}
	c.markDirty()
}

func (c *Controller) applySpaceDrop(zone int, node *spaceNode) {
	if node == nil || c.session == nil || c.demo {
		c.showToast("演示模式不能修改空间层级")
		return
	}
	room := c.spaceGraph.room
	if node.id == room || !strings.HasPrefix(node.id, "!") {
		c.showToast("不能把当前房间接到自己身上")
		return
	}
	if zone == spaceZoneParent && !node.isSpace {
		c.showToast("父空间必须是空间类型房间")
		return
	}
	children, parents := c.spaceGraphLinks()
	list := &children
	if zone == spaceZoneParent {
		list = &parents
	}
	for _, id := range *list {
		if id == node.id {
			c.showToast("该关联已存在")
			return
		}
	}
	c.spaceGraph.pending = true
	id := node.id
	go func() {
		var err error
		if zone == spaceZoneChild {
			err = c.session.SetSpaceChild(c.ctx, room, id, viaServers(id))
		} else {
			err = c.session.SetSpaceParent(c.ctx, room, id, viaServers(id))
		}
		c.postUI(func() {
			c.spaceGraph.pending = false
			if err != nil {
				c.showToast("修改空间层级失败：" + err.Error())
				return
			}
			curChildren, curParents := c.spaceGraphLinks()
			if zone == spaceZoneChild {
				curChildren = appendUnique(curChildren, id)
			} else {
				curParents = appendUnique(curParents, id)
			}
			c.store.SetRoomSpaceLinks(room, curChildren, curParents)
			c.refresh()
			c.showToast("空间层级已更新")
		})
	}()
}

func (c *Controller) removeSpaceLink(zone int, id string) {
	if c.session == nil || c.demo {
		c.showToast("演示模式不能修改空间层级")
		return
	}
	room := c.spaceGraph.room
	c.spaceGraph.pending = true
	go func() {
		var err error
		if zone == spaceZoneChild {
			err = c.session.SetSpaceChild(c.ctx, room, id, nil)
		} else {
			err = c.session.SetSpaceParent(c.ctx, room, id, nil)
		}
		c.postUI(func() {
			c.spaceGraph.pending = false
			if err != nil {
				c.showToast("移除空间关联失败：" + err.Error())
				return
			}
			curChildren, curParents := c.spaceGraphLinks()
			if zone == spaceZoneChild {
				curChildren = withoutString(curChildren, id)
			} else {
				curParents = withoutString(curParents, id)
			}
			c.store.SetRoomSpaceLinks(room, curChildren, curParents)
			c.refresh()
			c.showToast("空间关联已移除")
		})
	}()
}

func (c *Controller) drawSpaceGraph(p *painter, b uimath.Rect) {
	p.text("可拖拽的已加入房间", b.X+20, b.Y+64, 11, 300, light.muted, zText)
	for i, node := range c.visibleSpaceNodes() {
		r := c.spaceCandidateRect(b, i)
		p.rect(r, light.hover, 8, zFill)
		tag := "房间"
		if node.isSpace {
			tag = "空间"
		}
		p.text(p.truncate(node.name, 12, r.Width-70), r.X+10, r.Y+7, 12, r.Width-70, light.text, zText)
		p.text(tag+" · "+p.truncate(node.id, 9, 150), r.X+10, r.Y+26, 9, r.Width-20, light.muted, zText)
	}
	if len(c.visibleSpaceNodes()) == 0 {
		p.text("没有可用的已加入房间", b.X+24, b.Y+110, 11, 280, light.muted, zText)
	}
	children, parents := c.spaceGraphLinks()
	links := [][]string{children, parents}
	for zone := spaceZoneChild; zone <= spaceZoneParent; zone++ {
		z := c.spaceZoneRect(b, zone)
		label := "子房间 · 拖到这里"
		if zone == spaceZoneParent {
			label = "父空间 · 拖到这里"
		}
		p.rect(z, light.hover, 10, zFill)
		p.border(z, light.line, 1, 10, zFill)
		p.text(label+"（"+itoa(len(links[zone]))+"）", z.X+12, z.Y+10, 11, z.Width-24, light.accent, zText)
		maxLinks := 5
		if zone == spaceZoneParent {
			maxLinks = 3
		}
		for i, id := range links[zone] {
			if i >= maxLinks {
				p.text("…还有 "+itoa(len(links[zone])-maxLinks)+" 个", z.X+12,
					z.Y+34+float32(maxLinks)*32, 10, z.Width-24, light.muted, zText)
				break
			}
			r := c.spaceLinkRect(b, zone, i)
			p.rect(r, light.page, 6, zFill)
			p.text(p.truncate(id, 10, r.Width-44), r.X+8, r.Y+7, 10, r.Width-44, light.text, zText)
			rm := c.spaceRemoveRect(b, zone, i)
			p.rect(rm, light.hover, 6, zFill)
			p.text("×", rm.X+7, rm.Y+4, 11, 0, light.secondary, zText)
		}
	}
	for i, label := range []string{"‹ 上一页", "下一页 ›"} {
		r := c.spaceGraphPageRect(b, i)
		p.rect(r, light.hover, 6, zFill)
		p.text(label, r.X+10, r.Y+9, 11, r.Width-20, light.secondary, zText)
	}
	pages := c.spaceGraphPages()
	if pages == 0 {
		pages = 1
	}
	p.text("第 "+itoa(c.spaceGraph.page+1)+"/"+itoa(pages)+" 页", b.X+250,
		b.Y+b.Height-48, 10, 150, light.muted, zText)
	back := c.spaceGraphBackRect(b)
	p.rect(back, light.accent, 6, zFill)
	p.text("‹ 批量输入", back.X+12, back.Y+8, 11, back.Width-20, light.accentText, zText)
	if drag := c.spaceGraph.drag; drag != nil {
		ghost := uimath.NewRect(drag.x-70, drag.y-18, 200, 36)
		p.rect(ghost, light.accent, 8, zFill)
		p.text(p.truncate(drag.node.name, 12, ghost.Width-20), ghost.X+10,
			ghost.Y+10, 12, ghost.Width-20, light.accentText, zText)
	}
}

func (c *Controller) clickSpaceGraph(x, y float32, b uimath.Rect) bool {
	if c.spaceGraph.suppressClick {
		c.spaceGraph.suppressClick = false
		return true
	}
	if !inRect(x, y, b) {
		c.closeOverlay()
		return true
	}
	links := func() [][]string {
		children, parents := c.spaceGraphLinks()
		return [][]string{children, parents}
	}()
	for zone := spaceZoneChild; zone <= spaceZoneParent; zone++ {
		maxLinks := 5
		if zone == spaceZoneParent {
			maxLinks = 3
		}
		for i := range links[zone] {
			if i >= maxLinks {
				break
			}
			if inRect(x, y, c.spaceRemoveRect(b, zone, i)) {
				c.removeSpaceLink(zone, links[zone][i])
				return true
			}
		}
	}
	pages := c.spaceGraphPages()
	for i := 0; i < 2; i++ {
		if !inRect(x, y, c.spaceGraphPageRect(b, i)) {
			continue
		}
		next := c.spaceGraph.page + i*2 - 1
		if next >= 0 && next < pages {
			c.spaceGraph.page = next
		}
		c.markDirty()
		return true
	}
	if inRect(x, y, c.spaceGraphBackRect(b)) {
		c.showSpaceBatch()
		return true
	}
	return true
}
