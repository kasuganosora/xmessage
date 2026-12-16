package panel

import (
	"strings"

	"matrix-client/matrix"
)

// Second wave of UI actions. Everything here is routed through the shared
// overlay list sheet, so results, paging and dismissal behave the same way
// for members, invitations, pins, edit history and the room directory.

func (c *Controller) openList(title string, rows []overlayRow) {
	c.ovInput = ""
	c.openOverlay(ovList, title)
	c.setOverlayRows(rows)
}

func (c *Controller) extraAction(key string) {
	switch {
	case strings.HasPrefix(key, "gov:"):
		c.governanceAction(strings.TrimPrefix(key, "gov:"))
	case strings.HasPrefix(key, "set:"):
		c.extraSettingsAction(key)
	case strings.HasPrefix(key, "loginacct:"):
		c.switchLoginAccount(strings.TrimPrefix(key, "loginacct:"))
	case strings.HasPrefix(key, "verify:"):
		c.openVerificationFor(strings.TrimPrefix(key, "verify:"))
	case strings.HasPrefix(key, "push:"):
		c.pushRuleAction(strings.TrimPrefix(key, "push:"))
	case key == "tool:settings":
		c.openOverlay(ovSettings, "设置")
	case strings.HasPrefix(key, "page:public|"):
		server, since := parseDirectoryPage(strings.TrimPrefix(key, "page:public|"))
		c.showPublicRooms("", since, server)
	case strings.HasPrefix(key, "user:"):
		c.openUserProfile(strings.TrimPrefix(key, "user:"))
	case strings.HasPrefix(key, "dm:"):
		c.startDM(strings.TrimPrefix(key, "dm:"))
	case strings.HasPrefix(key, "invite:"):
		parts := strings.SplitN(strings.TrimPrefix(key, "invite:"), "|", 2)
		if len(parts) == 2 {
			c.handleInvite(parts[0], parts[1])
		}
	case strings.HasPrefix(key, "list:"):
		rest := strings.TrimPrefix(key, "list:")
		// A copied body may contain the separator, so keep the remainder.
		if strings.HasPrefix(rest, "copy|") {
			c.listAction("copy", strings.TrimPrefix(rest, "copy|"), "")
			return
		}
		parts := strings.SplitN(rest, "|", 3)
		if len(parts) < 2 {
			return
		}
		third := ""
		if len(parts) == 3 {
			third = parts[2]
		}
		c.listAction(parts[0], parts[1], third)
	}
}

// listAction handles the small set of row actions that need no extra input.
// The third field is an optional event ID for pin/unpin rows.
func (c *Controller) listAction(op, value, eventID string) {
	room := c.selected
	switch op {
	case "copy":
		copyToClipboard(value)
		c.showToast("已复制")
	case "kick":
		c.runAsync(func() error { return c.session.KickUser(c.ctx, room, value, "") }, "已移出成员")
	case "ban":
		c.runAsync(func() error { return c.session.BanUser(c.ctx, room, value, "") }, "已封禁成员")
	case "unban":
		c.runAsync(func() error { return c.session.UnbanUser(c.ctx, room, value) }, "已解除封禁")
	case "unpin":
		c.runAsync(func() error {
			_, err := c.session.TogglePin(c.ctx, value, eventID)
			return err
		}, "已取消置顶")
	case "topic":
		c.runAsync(func() error { return c.session.SetRoomTopic(c.ctx, room, value) }, "主题已更新")
	case "name":
		c.runAsync(func() error { return c.session.SetDisplayName(c.ctx, value) }, "显示名已更新")
	case "presence":
		c.runAsync(func() error { return c.session.SetPresence(c.ctx, value, "") }, "在线状态已更新")
	case "encrypt":
		c.runAsync(func() error { return c.session.EnableEncryption(c.ctx, room) }, "已开启端到端加密")
	}
}

func (c *Controller) runAsync(fn func() error, ok string) {
	if c.session == nil {
		c.showToast("未连接 homeserver")
		return
	}
	c.closeOverlay()
	go func() {
		if err := fn(); err != nil {
			c.showToast("操作失败：" + err.Error())
		} else {
			c.showToast(ok)
		}
	}()
}

func (c *Controller) extraRoomAction(action, value string) {
	if c.session == nil {
		c.showToast("未连接 homeserver")
		return
	}
	room := c.selected
	switch action {
	case "settings":
		c.openRoomSettings()
	case "knock":
		if value == "" {
			c.showToast("先填写房间 ID 或别名")
			return
		}
		c.runAsync(func() error {
			_, err := c.session.KnockRoom(c.ctx, value)
			return err
		}, "申请已提交")
	case "find":
		if strings.TrimSpace(value) == "" {
			c.showToast("先填写名字关键词")
			return
		}
		c.showUserDirectory(value)
	case "invites":
		c.showInvites()
	case "pinlist":
		c.showPinnedList(room)
	case "kick":
		if value == "" {
			c.showToast("先填写用户 ID")
			return
		}
		c.listAction("kick", value, "")
	case "ban":
		if value == "" {
			c.showToast("先填写用户 ID")
			return
		}
		c.listAction("ban", value, "")
	case "topic":
		if value == "" {
			c.showToast("先填写新主题")
			return
		}
		c.listAction("topic", value, "")
	case "profile":
		if value == "" {
			c.showToast("先填写新名字")
			return
		}
		c.listAction("name", value, "")
	case "presence":
		switch value {
		case "online", "offline", "unavailable":
			c.listAction("presence", value, "")
		default:
			c.showToast("只支持 online / offline / unavailable")
		}
	case "encryption":
		c.listAction("encrypt", "", "")
	}
}

func (c *Controller) extraMessageAction(action string, m matrix.Message) {
	room, id := c.selected, m.ID
	switch action {
	case "pin":
		c.runAsync(func() error {
			_, err := c.session.TogglePin(c.ctx, room, id)
			return err
		}, "置顶状态已更新")
	case "history":
		c.showEditHistory(room, id)
	case "readby":
		c.showReadBy(m)
	case "context":
		c.closeOverlay()
		c.jumpToMessage(room, id)
	case "report":
		c.runAsync(func() error {
			return c.session.ReportEvent(c.ctx, room, id, "通过客户端举报")
		}, "举报已提交")
	}
}

func (c *Controller) showInvites() {
	rows := []overlayRow{}
	for _, r := range c.rooms {
		if !r.Invited {
			continue
		}
		rows = append(rows,
			overlayRow{Key: "invite:accept|" + r.ID, Label: "接受邀请 · " + r.Name, Sub: r.ID},
			overlayRow{Key: "invite:reject|" + r.ID, Label: "拒绝邀请 · " + r.Name, Sub: "同时从服务器忘记该房间"})
	}
	if len(rows) == 0 {
		rows = []overlayRow{{Key: "hint", Label: "没有待处理的邀请"}}
	}
	c.openList("待处理邀请", rows)
}

func (c *Controller) handleInvite(op, roomID string) {
	if c.session == nil {
		return
	}
	c.closeOverlay()
	go func() {
		var err error
		if op == "accept" {
			_, err = c.session.AcceptInvite(c.ctx, roomID)
		} else {
			err = c.session.RejectInvite(c.ctx, roomID)
		}
		if err != nil {
			c.showToast("操作失败：" + err.Error())
			return
		}
		if op == "accept" {
			c.selected = roomID
		}
		c.refresh()
		c.showToast("邀请已" + map[bool]string{true: "接受", false: "拒绝"}[op == "accept"])
	}()
}

func (c *Controller) showMembersAsRows(action string) {
	room := c.selected
	go func() {
		members, err := c.session.Members(c.ctx, room)
		if err != nil {
			c.showToast("读取成员失败：" + err.Error())
			return
		}
		rows := make([]overlayRow, 0, len(members))
		for _, m := range members {
			label := m.DisplayName
			if label == "" {
				label = matrix.SenderLabel(m.UserID, nil)
			}
			rows = append(rows, overlayRow{Key: action + m.UserID, Label: label, Sub: m.UserID})
		}
		if len(rows) == 0 {
			rows = []overlayRow{{Key: "hint", Label: "没有成员"}}
		}
		c.openList("房间成员", rows)
	}()
}

func (c *Controller) showUserDirectory(term string) {
	go func() {
		users, err := c.session.SearchUsers(c.ctx, term, 20)
		if err != nil {
			c.showToast("查找失败：" + err.Error())
			return
		}
		rows := make([]overlayRow, 0, len(users))
		for _, u := range users {
			label := u.DisplayName
			if label == "" {
				label = matrix.SenderLabel(u.UserID, nil)
			}
			rows = append(rows, overlayRow{Key: "user:" + u.UserID, Label: label, Sub: u.UserID})
		}
		if len(rows) == 0 {
			rows = []overlayRow{{Key: "hint", Label: "没有匹配的用户"}}
		}
		c.openList("查找用户", rows)
	}()
}

func (c *Controller) openUserProfile(userID string) {
	if c.session == nil {
		return
	}
	c.openList("用户资料", []overlayRow{{Key: "hint", Label: "正在读取资料…"}})
	go func() {
		name, avatar, err := c.session.UserProfile(c.ctx, userID)
		if err != nil {
			c.showToast("读取资料失败：" + err.Error())
			return
		}
		presence, _ := c.session.Presence(c.ctx, userID)
		label := name
		if label == "" {
			label = matrix.SenderLabel(userID, nil)
		}
		sub := []string{userID}
		if presence != "" {
			sub = append(sub, presenceLabel(presence))
		}
		if avatar != "" {
			sub = append(sub, "有头像")
		}
		rows := []overlayRow{
			{Key: "dm:" + userID, Label: "发起私聊", Sub: "进入现有 DM 或新建私聊（写 m.direct）"},
			{Key: "list:copy|" + userID, Label: "复制用户 ID"},
			{Key: "verify:" + userID, Label: "交互式验证此用户", Sub: "SAS / emoji 比对设备密钥"},
		}
		if _, ok := c.SelectedRoom(); ok && !c.demo {
			rows = append(rows,
				overlayRow{Key: "list:kick|" + userID, Label: "移出当前房间"},
				overlayRow{Key: "list:ban|" + userID, Label: "封禁该用户"},
				overlayRow{Key: "list:unban|" + userID, Label: "解除封禁"},
				overlayRow{Key: "gov:poweruser|" + userID, Label: "设置该成员权限",
					Sub: "点选新的权限等级"})
		}
		c.ovTitle = label
		c.setOverlayRows(append([]overlayRow{{Key: "hint", Label: label, Sub: strings.Join(sub, " · ")}}, rows...))
	}()
}

func (c *Controller) startDM(userID string) {
	if c.session == nil {
		return
	}
	// m.direct is the persistent marker for 1:1 rooms. Reuse the existing
	// conversation instead of creating a new empty room on every click.
	for _, r := range c.store.Snapshot().Rooms {
		if !r.Direct {
			continue
		}
		if _, ok := r.DisplayName[userID]; ok {
			c.closeOverlay()
			c.selectRoom(r.ID)
			c.showToast("已切换到现有私聊")
			return
		}
	}
	c.closeOverlay()
	go func() {
		id, err := c.session.CreateRoom(c.ctx, "", "", true, []string{userID}, false)
		if err != nil {
			c.showToast("发起私聊失败：" + err.Error())
			return
		}
		c.selected = id
		c.refresh()
		c.showToast("私聊已创建")
	}()
}

func (c *Controller) showPinnedList(room string) {
	go func() {
		msgs, err := c.session.PinnedMessages(c.ctx, room)
		if err != nil {
			c.showToast("读取置顶失败：" + err.Error())
			return
		}
		rows := make([]overlayRow, 0, len(msgs)*2)
		for _, m := range msgs {
			label := m.SenderName + "：" + strings.ReplaceAll(m.Body, "\n", " ")
			rows = append(rows,
				overlayRow{Key: "goto:" + room + "|" + m.ID, Label: label, Sub: matrix.DayKey(m.TS) + " · " + clockTime(m.TS)},
				overlayRow{Key: "list:unpin|" + room + "|" + m.ID, Label: "取消置顶这条", Sub: m.ID})
		}
		if len(rows) == 0 {
			rows = []overlayRow{{Key: "hint", Label: "这个房间还没有置顶消息"}}
		}
		c.openList("置顶消息", rows)
	}()
}

// showReadBy lists the users whose m.read receipt points at one message.
// Each row opens the existing user profile sheet, so presence, DM and
// verification actions stay in one place.
func (c *Controller) showReadBy(m matrix.Message) {
	if len(m.ReadBy) == 0 {
		c.showToast("这条消息还没有其它人的已读回执")
		return
	}
	room, _ := c.SelectedRoom()
	names := room.DisplayName
	rows := make([]overlayRow, 0, len(m.ReadBy))
	for _, userID := range m.ReadBy {
		label := names[userID]
		if label == "" {
			label = matrix.SenderLabel(userID, nil)
		}
		rows = append(rows, overlayRow{
			Key: "user:" + userID, Label: label, Sub: userID + " · 点击查看资料",
		})
	}
	c.openList("已读成员 · "+itoa(len(rows)), rows)
}

func (c *Controller) showEditHistory(room, eventID string) {
	c.openList("编辑历史", []overlayRow{{Key: "hint", Label: "正在读取历史版本…"}})
	go func() {
		bodies, err := c.session.EditHistory(c.ctx, room, eventID)
		if err != nil {
			c.showToast("读取编辑历史失败：" + err.Error())
			return
		}
		rows := make([]overlayRow, 0, len(bodies))
		for i, body := range bodies {
			label := strings.ReplaceAll(body, "\n", " ")
			sub := "原始版本 · 点击复制"
			if i > 0 {
				sub = diffSummary(bodies[i-1], body) + " · 点击复制"
			}
			rows = append(rows, overlayRow{
				Key:   "list:copy|" + body,
				Label: "版本 " + itoa(i+1) + "：" + label,
				Sub:   sub,
			})
		}
		if len(rows) == 0 {
			rows = []overlayRow{{Key: "hint", Label: "没有可用的历史版本"}}
		}
		c.openList("编辑历史", rows)
	}()
}

// parseDirectoryInput accepts "server=example.org chat" so the public room
// directory can be filtered by both remote server and keyword from the same
// single-line input used by the rest of the sheets.
func parseDirectoryInput(input string) (server, search string) {
	fields := strings.Fields(input)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if strings.HasPrefix(f, "server=") {
			server = strings.TrimPrefix(f, "server=")
			continue
		}
		out = append(out, f)
	}
	return server, strings.Join(out, " ")
}

// parseDirectoryPage splits the paging token carried by a row key. A since
// token can contain almost any character, so the server is kept first with
// an explicit separator.
func parseDirectoryPage(key string) (server, since string) {
	if i := strings.IndexByte(key, '|'); i >= 0 {
		return key[:i], key[i+1:]
	}
	return "", key
}

func (c *Controller) showPublicRooms(search, since, server string) {
	go func() {
		page, err := c.session.PublicRoomsPaged(c.ctx, server, search, since, 20)
		if err != nil {
			c.showToast("读取目录失败：" + err.Error())
			return
		}
		rows := make([]overlayRow, 0, len(page.Chunk)+1)
		for _, r := range page.Chunk {
			label := r.Name
			if label == "" {
				label = r.ID
			}
			rows = append(rows, overlayRow{
				Key: "join:" + r.ID, Label: label,
				Sub: itoa(r.Members) + " 位成员 · " + r.ID,
			})
		}
		if page.Next != "" {
			rows = append(rows, overlayRow{
				Key:   "page:public|" + server + "|" + page.Next,
				Label: "下一页 ›", Sub: "继续浏览公开房间目录"})
		}
		if len(rows) == 0 {
			rows = []overlayRow{{Key: "hint", Label: "没有匹配的公开房间"}}
		}
		c.openList("公开房间目录", rows)
	}()
}

// jumpToMessage loads the context of a search or pin hit and remembers the
// anchor until the next refresh can place it in the middle of the viewport.
func (c *Controller) jumpToMessage(room, eventID string) {
	if c.session == nil || eventID == "" {
		return
	}
	go func() {
		anchor, err := c.session.JumpToEvent(c.ctx, room, eventID)
		if err != nil {
			c.showToast("载入附近消息失败：" + err.Error())
			return
		}
		c.anchorID = anchor
		c.refresh()
		c.tree.MarkDirty(c.tree.Root())
	}()
}
