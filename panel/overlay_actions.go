package panel

import (
	"os"
	"os/exec"
	"strings"

	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

func (c *Controller) rowsFor(kind int) []overlayRow {
	switch kind {
	case ovSearch:
		return c.searchRows(c.ovInput)
	case ovRooms:
		return []overlayRow{
			{Key: "room:create", Label: "创建房间", Sub: "用输入框里的名字建一个私聊预设房间"},
			{Key: "room:createdm", Label: "发起私聊", Sub: "输入框里填 @user:server"},
			{Key: "room:createenc", Label: "创建加密房间", Sub: "启用端到端加密"},
			{Key: "room:join", Label: "加入房间", Sub: "输入框里填房间 ID 或别名"},
			{Key: "room:public", Label: "浏览公开房间", Sub: "输入框可填搜索关键词（可留空）"},
			{Key: "room:invite", Label: "邀请成员", Sub: "输入框里填 @user:server"},
			{Key: "room:members", Label: "查看成员", Sub: "用 /joined_members 拉精确成员列表"},
			{Key: "room:rename", Label: "修改房间名", Sub: "输入框里填新名字"},
			{Key: "room:leave", Label: "离开当前房间", Sub: "当前会话会被移除"},
		}
	case ovAccounts:
		return c.accountRows()
	case ovCrypto:
		return c.cryptoRows()
	}
	return nil
}

// onModalChange is wired to the shared overlay input.
func (c *Controller) onModalChange(v string) {
	c.ovInput = v
	switch c.ovKind {
	case ovSearch:
		c.ovRows = c.searchRows(v)
		c.tree.MarkDirty(c.tree.Root())
	case ovCompose:
		if c.session != nil {
			c.session.NotifyTyping(c.ctx, c.selected)
		}
	}
}

func (c *Controller) setOverlayRows(rows []overlayRow) {
	c.ovRows = rows
	c.tree.MarkDirty(c.tree.Root())
}

func (c *Controller) openContextMenu(m matrix.Message, x, y float32) {
	c.menuMsg, c.menuX, c.menuY = m, x, y
	rows := []overlayRow{
		{Key: "msg:reply", Label: "回复"},
		{Key: "msg:react", Label: "👍 回应"},
		{Key: "msg:copy", Label: "复制文本"},
	}
	if m.Attachment != nil {
		rows = append(rows, overlayRow{Key: "msg:open", Label: "打开 / 保存附件"})
	}
	if m.Mine && !m.Pending {
		rows = append(rows, overlayRow{Key: "msg:edit", Label: "编辑"}, overlayRow{Key: "msg:redact", Label: "撤回"})
	}
	c.openOverlay(ovMenu, "")
}

func (c *Controller) openViewer(m matrix.Message) {
	c.viewerMsg = m
	c.viewerTex = render.InvalidTexture
	c.openOverlay(ovViewer, "图片预览")
}

func (c *Controller) sendMultiline() {
	text := strings.TrimSpace(c.modalArea.Value())
	if text == "" {
		return
	}
	c.modalArea.SetValue("")
	c.closeOverlay()
	c.chatOff = 0
	if c.replyTo != nil {
		to := *c.replyTo
		c.replyTo = nil
		if c.session != nil && !c.demo {
			room := c.selected
			go func() {
				if _, err := c.session.SendReply(c.ctx, room, text, to); err != nil {
					c.showToast("回复失败：" + err.Error())
				}
			}()
			return
		}
	}
	if c.editID != "" {
		id, room := c.editID, c.selected
		c.editID = ""
		if c.session != nil && !c.demo {
			go func() {
				if err := c.session.EditEvent(c.ctx, room, id, text); err != nil {
					c.showToast("编辑失败：" + err.Error())
				}
			}()
			return
		}
	}
	if c.demo {
		c.store.AddLocal(c.selected, text, demoTxn())
		c.tree.MarkDirty(c.tree.Root())
		return
	}
	if c.session == nil {
		c.showToast("未连接 homeserver")
		return
	}
	room := c.selected
	go func() {
		if err := c.session.Send(c.ctx, room, text); err != nil {
			c.showToast("发送失败：" + err.Error())
		}
	}()
}

func (c *Controller) activateRow(row overlayRow) {
	key := row.Key
	switch {
	case strings.HasPrefix(key, "goto:"):
		parts := strings.SplitN(strings.TrimPrefix(key, "goto:"), "|", 2)
		if len(parts) == 2 {
			c.selected = parts[0]
			c.chatOff = 0
			c.closeOverlay()
			c.refresh()
		}
		return
	case strings.HasPrefix(key, "room:"):
		c.roomAction(strings.TrimPrefix(key, "room:"), c.modalInput.Value())
		return
	case strings.HasPrefix(key, "msg:"):
		c.messageAction(strings.TrimPrefix(key, "msg:"))
		return
	case strings.HasPrefix(key, "account:"):
		c.accountAction(strings.TrimPrefix(key, "account:"))
		return
	case strings.HasPrefix(key, "crypto:"):
		c.cryptoAction(strings.TrimPrefix(key, "crypto:"))
		return
	case strings.HasPrefix(key, "join:"):
		if c.session == nil {
			return
		}
		id := strings.TrimPrefix(key, "join:")
		go func() {
			if _, err := c.session.JoinRoom(c.ctx, id); err != nil {
				c.showToast("加入失败：" + err.Error())
			} else {
				c.showToast("已加入房间")
			}
		}()
		c.closeOverlay()
	}
}

func (c *Controller) roomAction(action, value string) {
	if c.session == nil && !c.demo {
		c.showToast("未连接 homeserver")
		return
	}
	room := c.selected
	trimmed := strings.TrimSpace(value)
	run := func(fn func() error, ok string) {
		go func() {
			if err := fn(); err != nil {
				c.showToast("操作失败：" + err.Error())
			} else {
				c.showToast(ok)
			}
		}()
	}
	switch action {
	case "create", "createdm", "createenc":
		name := trimmed
		invite := []string(nil)
		direct := action == "createdm"
		if direct {
			if trimmed == "" {
				c.showToast("先填写对方的用户 ID")
				return
			}
			invite = []string{trimmed}
			name = ""
		}
		enc := action == "createenc"
		go func() {
			id, err := c.session.CreateRoom(c.ctx, name, "", direct, invite, enc)
			if err != nil {
				c.showToast("创建失败：" + err.Error())
				return
			}
			c.selected = id
			c.showToast("房间已创建")
			c.closeOverlay()
			c.refresh()
		}()
	case "join":
		if trimmed == "" {
			c.showToast("先填写房间 ID 或别名")
			return
		}
		go func() {
			if _, err := c.session.JoinRoom(c.ctx, trimmed); err != nil {
				c.showToast("加入失败：" + err.Error())
			} else {
				c.showToast("已加入房间")
				c.closeOverlay()
			}
		}()
	case "public":
		go func() {
			rooms, err := c.session.PublicRooms(c.ctx, "", trimmed, 20)
			if err != nil {
				c.showToast("读取目录失败：" + err.Error())
				return
			}
			rows := make([]overlayRow, 0, len(rooms))
			for _, r := range rooms {
				label := r.Name
				if label == "" {
					label = r.ID
				}
				rows = append(rows, overlayRow{
					Key: "join:" + r.ID, Label: label,
					Sub: itoa(r.Members) + " 位成员 · " + r.ID,
				})
			}
			if len(rows) == 0 {
				rows = []overlayRow{{Key: "hint", Label: "没有匹配的公开房间"}}
			}
			c.setOverlayRows(rows)
		}()
	case "invite":
		if trimmed == "" {
			c.showToast("先填写用户 ID")
			return
		}
		run(func() error { return c.session.InviteUser(c.ctx, room, trimmed) }, "邀请已发送")
	case "members":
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
				rows = append(rows, overlayRow{Key: "hint", Label: label, Sub: m.UserID})
			}
			c.setOverlayRows(rows)
		}()
	case "rename":
		if trimmed == "" {
			c.showToast("先填写新房间名")
			return
		}
		run(func() error { return c.session.RenameRoom(c.ctx, room, trimmed) }, "房间名已更新")
	case "leave":
		run(func() error { return c.session.LeaveRoom(c.ctx, room) }, "已离开房间")
		c.closeOverlay()
	}
	c.closeOverlay()
}

func (c *Controller) messageAction(action string) {
	m := c.menuMsg
	c.closeOverlay()
	switch action {
	case "reply":
		c.replyTo = &m
		c.editID = ""
		c.modalArea.SetValue("")
		c.openOverlay(ovCompose, "回复消息")
	case "edit":
		c.editID, c.replyTo = m.ID, nil
		c.modalArea.SetValue(m.Body)
		c.openOverlay(ovCompose, "编辑消息")
	case "redact":
		if c.session == nil {
			return
		}
		room, id := c.selected, m.ID
		go func() {
			if err := c.session.RedactEvent(c.ctx, room, id); err != nil {
				c.showToast("撤回失败：" + err.Error())
			}
		}()
	case "react":
		if c.session == nil {
			return
		}
		room, id := c.selected, m.ID
		go func() {
			if err := c.session.ReactEvent(c.ctx, room, id, "👍"); err != nil {
				c.showToast("回应失败：" + err.Error())
			}
		}()
	case "copy":
		copyToClipboard(m.Body)
		c.showToast("已复制")
	case "open":
		if m.Attachment != nil && isImageAttachment(m.Attachment) {
			c.openViewer(m)
		} else {
			c.downloadAttachment(m)
		}
	}
}

func copyToClipboard(text string) {
	if text == "" {
		return
	}
	var cmd *exec.Cmd
	switch {
	case fileExists("/usr/bin/pbcopy"):
		cmd = exec.Command("/usr/bin/pbcopy")
	case fileExists("/usr/bin/xclip"):
		cmd = exec.Command("/usr/bin/xclip", "-selection", "clipboard")
	default:
		return
	}
	cmd.Stdin = strings.NewReader(text)
	_ = cmd.Run()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// notifyDesktop shows a system notification when the app is not focused-enough
// to show an in-app toast. Unsupported platforms fall back to the toast.
func notifyDesktop(title, body string) {
	if !fileExists("/usr/bin/osascript") {
		return
	}
	safe := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", " ").Replace
	script := "display notification \"" + safe(body) + "\" with title \"" + safe(title) + "\""
	cmd := exec.Command("/usr/bin/osascript", "-e", script)
	_ = cmd.Run()
}
