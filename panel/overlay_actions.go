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
	case ovMenu:
		return c.menuRows
	case ovSearch:
		return c.searchRows(c.ovInput)
	case ovRooms:
		return []overlayRow{
			{Key: "room:create", Label: "创建房间", Sub: "用输入框里的名字建一个私聊预设房间"},
			{Key: "room:createdm", Label: "发起私聊", Sub: "输入框里填 @user:server"},
			{Key: "room:createenc", Label: "创建加密房间", Sub: "启用端到端加密"},
			{Key: "room:createpublic", Label: "创建公开群", Sub: "输入框填群名，公开加入并发布到目录"},
			{Key: "room:createspace", Label: "创建空间", Sub: "输入框填空间名，可收纳子房间"},
			{Key: "room:settings", Label: "房间设置", Sub: "权限、加入方式、别名、目录、升级等"},
			{Key: "room:join", Label: "加入房间", Sub: "输入框里填房间 ID 或别名"},
			{Key: "room:knock", Label: "申请加入房间", Sub: "输入框里填房间 ID 或别名（knock）"},
			{Key: "room:public", Label: "浏览公开房间目录", Sub: "输入框可填关键词，或 server=example.org 关键词"},
			{Key: "room:directory", Label: "公开目录筛选", Sub: "服务器 / 关键词 / 房间类型 / 每页条数独立设置"},
			{Key: "room:sendpath", Label: "粘贴文件路径发送", Sub: "输入框填本地路径或 file:// URL，留空则读剪贴板"},
			{Key: "room:invite", Label: "邀请成员", Sub: "输入框里填 @user:server"},
			{Key: "room:members", Label: "查看成员", Sub: "点击成员可查看资料、移出或封禁"},
			{Key: "room:rename", Label: "修改房间名", Sub: "输入框里填新名字"},
			{Key: "room:topic", Label: "修改房间主题", Sub: "输入框里填新主题"},
			{Key: "room:find", Label: "查找用户", Sub: "输入框里填名字关键词，走用户目录"},
			{Key: "room:invites", Label: "待处理邀请", Sub: "接受或拒绝别人发来的房间邀请"},
			{Key: "room:pinlist", Label: "置顶消息", Sub: "查看当前房间的置顶消息"},
			{Key: "room:kick", Label: "移出成员", Sub: "输入框里填 @user:server"},
			{Key: "room:ban", Label: "封禁成员", Sub: "输入框里填 @user:server"},
			{Key: "room:encryption", Label: "开启端到端加密", Sub: "不可撤销的房间状态变更"},
			{Key: "room:profile", Label: "修改我的显示名", Sub: "输入框里填新名字"},
			{Key: "room:presence", Label: "设置在线状态", Sub: "输入框里填 online / offline / unavailable"},
			{Key: "room:leave", Label: "离开当前房间", Sub: "当前会话会被移除"},
		}
	case ovAccounts:
		return c.accountRows()
	case ovCrypto:
		return c.cryptoRows()
	case ovSettings:
		return c.appSettingsRows()
	}
	return nil
}

// onModalChange is wired to the shared overlay input.
func (c *Controller) onModalChange(v string) {
	c.ovInput = v
	switch c.ovKind {
	case ovSearch:
		c.ovRows = c.searchRows(v)
		c.ovPage = 0
		c.tree.MarkDirty(c.tree.Root())
	case ovList:
		// Result sheets use the shared input for a fresh query; changing it
		// means the previous page index no longer applies.
		c.ovPage = 0
	case ovCompose:
		if c.session != nil {
			c.session.NotifyTyping(c.ctx, c.selected)
		}
	}
}

func (c *Controller) setOverlayRows(rows []overlayRow) {
	c.ovRows = rows
	c.ovPage = 0
	if c.tree != nil {
		c.tree.MarkDirty(c.tree.Root())
	}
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
		if playableAttachment(m.Attachment) {
			rows = append(rows,
				overlayRow{Key: "msg:embedplay", Label: "在应用内播放", Sub: "播放/暂停/停止、进度与波形"},
				overlayRow{Key: "msg:play", Label: "用系统播放器播放", Sub: "下载后交给系统音视频播放器"})
		}
		if m.Pending && c.uploadActive() {
			rows = append(rows, overlayRow{Key: "msg:cancelupload", Label: "取消上传", Sub: "停止当前附件的上传"})
		}
	}
	if m.Mine && !m.Pending {
		rows = append(rows, overlayRow{Key: "msg:edit", Label: "编辑"}, overlayRow{Key: "msg:redact", Label: "撤回"})
	}
	if m.ID != "" && !m.Pending && !strings.HasPrefix(m.ID, "local:") {
		pin := "置顶消息"
		if m.Pinned {
			pin = "取消置顶"
		}
		rows = append(rows, overlayRow{Key: "msg:pin", Label: pin})
		if m.Edited {
			rows = append(rows, overlayRow{Key: "msg:history", Label: "查看编辑历史"})
		}
		if len(m.ReadBy) > 0 {
			rows = append(rows, overlayRow{
				Key: "msg:readby", Label: "已读成员 · " + itoa(len(m.ReadBy)),
				Sub: "查看谁读到了这条消息"})
		}
		thread := "开启话题 / 回复话题"
		if m.ThreadCount > 0 {
			thread = "查看话题 · " + itoa(m.ThreadCount) + " 条回复"
		}
		rows = append(rows,
			overlayRow{Key: "msg:thread", Label: thread},
			overlayRow{Key: "msg:context", Label: "载入附近消息"},
			overlayRow{Key: "msg:report", Label: "举报消息"})
	}
	// rowsFor(ovMenu) reads this before openOverlay computes the menu height,
	// so the bounds and the drawn rows always come from the same slice.
	c.menuRows = rows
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
					c.toastAsync("回复失败：" + err.Error())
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
					c.toastAsync("编辑失败：" + err.Error())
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
			c.toastAsync("发送失败：" + err.Error())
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
			c.jumpToMessage(parts[0], parts[1])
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
				c.toastAsync("加入失败：" + err.Error())
			} else {
				c.toastAsync("已加入房间")
			}
		}()
		c.closeOverlay()
	default:
		c.extraAction(key)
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
				c.toastAsync("操作失败：" + err.Error())
			} else {
				c.toastAsync(ok)
			}
		}()
	}
	switch action {
	case "create", "createdm", "createenc", "createpublic", "createspace":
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
		if (action == "createpublic" || action == "createspace") && trimmed == "" {
			c.showToast("先填写名称")
			return
		}
		enc := action == "createenc"
		go func() {
			var id string
			var err error
			if action == "createpublic" || action == "createspace" {
				id, err = c.session.CreateRoomWithOptions(c.ctx, matrix.RoomCreateOptions{
					Name: name, Preset: "public_chat", Visibility: "public",
					Space: action == "createspace",
				})
			} else {
				id, err = c.session.CreateRoom(c.ctx, name, "", direct, invite, enc)
			}
			if err != nil {
				c.toastAsync("创建失败：" + err.Error())
				return
			}
			c.postUI(func() {
				c.selected = id
				c.closeOverlay()
				c.refresh()
			})
			c.toastAsync("房间已创建")
		}()
	case "join":
		if trimmed == "" {
			c.showToast("先填写房间 ID 或别名")
			return
		}
		go func() {
			if _, err := c.session.JoinRoom(c.ctx, trimmed); err != nil {
				c.toastAsync("加入失败：" + err.Error())
			} else {
				c.postUI(c.closeOverlay)
				c.toastAsync("已加入房间")
			}
		}()
	case "sendpath":
		c.sendPath(trimmed)
		c.closeOverlay()
	case "public":
		server, search := parseDirectoryInput(trimmed)
		c.dirFilter = directoryFilter{server: server, search: search, limit: 20, field: dirFieldSearch}
		c.showPublicRoomsFiltered("")
	case "directory":
		c.showDirectoryFilter()
	case "invite":
		if trimmed == "" {
			c.showToast("先填写用户 ID")
			return
		}
		run(func() error { return c.session.InviteUser(c.ctx, room, trimmed) }, "邀请已发送")
		c.closeOverlay()
	case "members":
		c.showMembersAsRows("user:")
	case "rename":
		if trimmed == "" {
			c.showToast("先填写新房间名")
			return
		}
		run(func() error { return c.session.RenameRoom(c.ctx, room, trimmed) }, "房间名已更新")
		c.closeOverlay()
	case "leave":
		run(func() error { return c.session.LeaveRoom(c.ctx, room) }, "已离开房间")
		c.closeOverlay()
	default:
		// Result sheets decide themselves whether to stay open.
		c.extraRoomAction(action, trimmed)
	}
}

func (c *Controller) messageAction(action string) {
	m := c.menuMsg
	c.closeOverlay()
	switch action {
	case "cancelupload":
		if m.TxnID == "" || !c.cancelUploadTxn(m.TxnID) {
			c.cancelUpload()
		}
	case "play":
		c.playAttachment(m)
	case "embedplay":
		c.openPlayer(m)
	case "thread":
		c.openThread(m)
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
				c.toastAsync("撤回失败：" + err.Error())
			}
		}()
	case "react":
		if c.session == nil {
			return
		}
		room, id := c.selected, m.ID
		go func() {
			if err := c.session.ReactEvent(c.ctx, room, id, "👍"); err != nil {
				c.toastAsync("回应失败：" + err.Error())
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
	default:
		c.extraMessageAction(action, m)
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
