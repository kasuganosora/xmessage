package panel

import "strings"

// Space hierarchy batch management. The existing "添加子房间 / 设置父空间"
// rows take one ID at a time; this sheet accepts a comma-separated list and
// can also remove existing links (empty m.space.* content per spec).

func parseRoomIDs(input string) []string {
	fields := strings.FieldsFunc(input, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == ';' || r == '\t'
	})
	out := make([]string, 0, len(fields))
	seen := make(map[string]bool, len(fields))
	for _, f := range fields {
		if !strings.HasPrefix(f, "!") || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

// viaServers derives the routing servers for an m.space.child / parent from
// the room ID's domain part. Space state needs at least one via server.
func viaServers(roomID string) []string {
	i := strings.LastIndexByte(roomID, ':')
	if i < 0 || i == len(roomID)-1 {
		return nil
	}
	return []string{roomID[i+1:]}
}

func (c *Controller) showSpaceBatch() {
	r, ok := c.SelectedRoom()
	if !ok {
		return
	}
	rows := []overlayRow{
		{Key: "hint", Label: "空间层级 · " + r.Name,
			Sub: itoa(len(r.SpaceChildren)) + " 个子房间 · " + itoa(len(r.SpaceParents)) + " 个父空间"},
		{Key: "gov:spaceaddchild", Label: "批量添加子房间",
			Sub: "输入框填多个房间 ID，用逗号或空格分隔"},
		{Key: "gov:spaceaddparent", Label: "批量设置父空间",
			Sub: "输入框填多个空间 ID，用逗号或空格分隔"},
		{Key: "gov:spacegraph", Label: "拖拽式层级编辑",
			Sub: "从已加入房间拖到子房间 / 父空间区域"},
	}
	for _, id := range r.SpaceChildren {
		rows = append(rows, overlayRow{
			Key: "gov:spacedelchild|" + id, Label: "移除子房间 " + id, Sub: id})
	}
	for _, id := range r.SpaceParents {
		rows = append(rows, overlayRow{
			Key: "gov:spacedelparent|" + id, Label: "移除父空间 " + id, Sub: id})
	}
	rows = append(rows, overlayRow{Key: "gov:hierarchy", Label: "查看服务端层级"},
		overlayRow{Key: "gov:settings", Label: "‹ 返回房间设置"})
	c.openList("空间层级批量管理", rows)
}

func (c *Controller) spaceBatchAction(op, value, input string) bool {
	room := c.selected
	r, _ := c.SelectedRoom()
	children := append([]string(nil), r.SpaceChildren...)
	parents := append([]string(nil), r.SpaceParents...)
	switch op {
	case "spaceaddchild", "spaceaddparent":
		ids := parseRoomIDs(input)
		if len(ids) == 0 {
			c.showToast("先在输入框填房间 ID（! 开头，可逗号分隔）")
			return true
		}
		c.runGov(func() error {
			for _, id := range ids {
				var err error
				if op == "spaceaddchild" {
					err = c.session.SetSpaceChild(c.ctx, room, id, viaServers(id))
					if err == nil {
						children = appendUnique(children, id)
					}
				} else {
					err = c.session.SetSpaceParent(c.ctx, room, id, viaServers(id))
					if err == nil {
						parents = appendUnique(parents, id)
					}
				}
				if err != nil {
					return err
				}
			}
			c.store.SetRoomSpaceLinks(room, children, parents)
			return nil
		}, "空间层级已更新", "")
	case "spacedelchild", "spacedelparent":
		c.runGov(func() error {
			var err error
			if op == "spacedelchild" {
				// An empty m.space.child content removes the link.
				err = c.session.SetSpaceChild(c.ctx, room, value, nil)
				if err == nil {
					children = withoutString(children, value)
				}
			} else {
				err = c.session.SetSpaceParent(c.ctx, room, value, nil)
				if err == nil {
					parents = withoutString(parents, value)
				}
			}
			if err != nil {
				return err
			}
			c.store.SetRoomSpaceLinks(room, children, parents)
			return nil
		}, "空间层级已移除", "")
	default:
		return false
	}
	return true
}

func appendUnique(list []string, value string) []string {
	for _, v := range list {
		if v == value {
			return list
		}
	}
	return append(list, value)
}

func withoutString(list []string, value string) []string {
	out := make([]string, 0, len(list))
	for _, v := range list {
		if v != value {
			out = append(out, v)
		}
	}
	return out
}
