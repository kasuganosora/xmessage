package panel

import "strings"

// Settings sheet: every row is an immediate toggle. The label carries the
// current state so the shared paged list needs no custom switch widget.

func (c *Controller) appSettingsRows() []overlayRow {
	s := c.settings
	on := func(v bool) string {
		if v {
			return "✓ 开启 · 点击关闭"
		}
		return "○ 关闭 · 点击开启"
	}
	rows := []overlayRow{
		{Key: "set:theme", Label: "外观：" + themeLabel(s.Theme), Sub: "浅色 / 深色，立即生效"},
		{Key: "set:scale", Label: "字号：" + scaleLabel(s.TextScale), Sub: "点击在 标准/较大/最大/较小 间循环"},
		{Key: "set:notifications", Label: "桌面通知 " + on(s.Notifications), Sub: "新消息时发送系统通知"},
		{Key: "set:notify_preview", Label: "通知显示内容 " + on(s.NotifyPreview), Sub: "关闭后通知只显示会话名"},
		{Key: "set:send_typing", Label: "输入状态 " + on(s.SendTyping), Sub: "输入时向对方发送 typing 通知"},
		{Key: "set:auto_mark_read", Label: "自动标记已读 " + on(s.AutoMarkRead), Sub: "切换会话时清未读并上报已读位置"},
		{Key: "set:media_auto_download", Label: "自动下载缩略图 " + on(s.MediaAutoDownload), Sub: "关闭后只按需加载图片"},
		{Key: "set:search_index", Label: "本地搜索索引 " + on(s.SearchIndex), Sub: "为缓存消息建立全文索引"},
		{Key: "set:font_sdf", Label: "SDF 字形图集 " + on(s.FontSDF), Sub: "需重启生效；与启动参数 -sdf 二选一"},
		{Key: "set:e2ee", Label: "端到端加密 " + on(s.E2EE), Sub: "需重启生效；关闭后加密房间显示无法解密"},
		{Key: "set:encrypt_local_history", Label: "本地历史加密 " + on(s.EncryptLocalHistory), Sub: "用会话令牌派生密钥加密落盘历史，需重启"},
		{Key: "set:encrypt_settings", Label: "设置文件加密 " + on(s.EncryptSettings), Sub: "AES-GCM 加密 settings.json，密钥存同目录 settings.key（0600）"},
		{Key: "set:backend", Label: "渲染后端：" + s.Backend, Sub: "由启动参数 -backend 决定，此处仅供查看"},
		{Key: "set:pushrules", Label: "服务端通知规则", Sub: "查看 / 启用停用规则，添加关键词高亮"},
		{Key: "set:login", Label: "登录 / 切换账号", Sub: "打开登录界面，也可以进入离线演示"},
		{Key: "set:reset", Label: "恢复默认设置", Sub: "只重置偏好，不删除会话和历史"},
	}
	return rows
}

func themeLabel(theme string) string {
	if theme == "dark" {
		return "深色"
	}
	return "浅色"
}

func scaleLabel(scale float32) string {
	switch {
	case scale >= 1.2:
		return "最大"
	case scale >= 1.1:
		return "较大"
	case scale <= 0.9:
		return "较小"
	default:
		return "标准"
	}
}

func nextScale(scale float32) float32 {
	switch {
	case scale <= 0.95:
		return 1
	case scale < 1.05:
		return 1.1
	case scale < 1.15:
		return 1.2
	case scale < 1.3:
		return 0.9
	default:
		return 1
	}
}

// SetIndexHandler lets the host connect the "本地搜索索引" toggle to the
// store's derived index without the panel depending on store internals.
func (c *Controller) SetIndexHandler(fn func(bool)) { c.indexHandler = fn }

func (c *Controller) settingsAction(key string) {
	s := c.settings
	switch key {
	case "theme":
		if s.Theme == "dark" {
			s.Theme = "light"
		} else {
			s.Theme = "dark"
		}
	case "scale":
		s.TextScale = nextScale(s.TextScale)
	case "notifications":
		s.Notifications = !s.Notifications
	case "notify_preview":
		s.NotifyPreview = !s.NotifyPreview
	case "send_typing":
		s.SendTyping = !s.SendTyping
	case "auto_mark_read":
		s.AutoMarkRead = !s.AutoMarkRead
	case "media_auto_download":
		s.MediaAutoDownload = !s.MediaAutoDownload
	case "search_index":
		s.SearchIndex = !s.SearchIndex
	case "font_sdf":
		s.FontSDF = !s.FontSDF
	case "e2ee":
		s.E2EE = !s.E2EE
	case "encrypt_local_history":
		s.EncryptLocalHistory = !s.EncryptLocalHistory
	case "encrypt_settings":
		s.EncryptSettings = !s.EncryptSettings
	case "reset":
		s = DefaultSettings()
	case "pushrules":
		c.showPushRules()
		return
	case "login":
		c.OpenLogin("")
		return
	case "backend":
		c.showToast("渲染后端由启动参数 -backend 决定")
		return
	default:
		return
	}
	c.ApplySettings(s)
	if key == "search_index" || key == "reset" {
		if c.indexHandler != nil {
			c.indexHandler(s.SearchIndex)
		}
	}
	save := c.settingsSaver
	if save == nil {
		save = SaveSettings
	}
	if err := save(s); err != nil {
		c.showToast("保存设置失败：" + err.Error())
	}
	c.setOverlayRows(c.appSettingsRows())
}

// extraSettingsAction is routed from the generic row dispatcher.
func (c *Controller) extraSettingsAction(key string) {
	if strings.HasPrefix(key, "set:") {
		c.settingsAction(strings.TrimPrefix(key, "set:"))
	}
}
