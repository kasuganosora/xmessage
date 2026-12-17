package panel

import (
	"strings"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/widget"

	"matrix-client/matrix"
)

// LoginRequest is the credential form. Password is only used to obtain a
// token and is never handed to the settings/store layer or written to disk.
type LoginRequest struct {
	Server   string
	User     string
	Password string
	Token    string
}

// LoginAccount is one saved account offered by the "已保存账号" tab.
type LoginAccount struct {
	Key   string
	Label string
	Sub   string
}

const (
	loginModePassword = iota
	loginModeToken
	loginModeAccounts
)

// SetLoginHandler wires the host-side credential bootstrap. The returned
// string is shown as a short success line (usually the user ID).
func (c *Controller) SetLoginHandler(fn func(LoginRequest) (string, error)) { c.loginHandler = fn }
func (c *Controller) SetLoginFlows(fn func(string) ([]string, error))       { c.flowsHandler = fn }
func (c *Controller) SetSavedAccounts(fn func() []LoginAccount)             { c.accountsHandler = fn }
func (c *Controller) SetAccountSwitcher(fn func(string) error)              { c.switchHandler = fn }

// loginState reads the form status/busy pair under the same lock the async
// credential bootstrap writes with.
func (c *Controller) loginState() (string, bool) {
	c.loginMu.RLock()
	defer c.loginMu.RUnlock()
	return c.loginStatus, c.loginBusy
}

// setLoginState only touches the guarded fields, so async callbacks can use it
// directly. The caller is responsible for a UI-thread markDirty/postUI.
func (c *Controller) setLoginState(status string, busy bool) {
	c.loginMu.Lock()
	c.loginStatus, c.loginBusy = status, busy
	c.loginMu.Unlock()
}

// NotifyHistoryWarning surfaces a local-history decryption failure without
// confusing it with a login failure: the session is valid, only the cached
// transcript could not be read.
func (c *Controller) NotifyHistoryWarning(msg string) {
	c.setLoginState(msg, false)
	c.showToast(msg)
}

// switchLoginAccount reuses the host's relaunch path so switching identity
// starts with a fresh store, crypto state and window.
func (c *Controller) switchLoginAccount(key string) {
	if c.switchHandler == nil {
		c.setLoginState("此环境不支持切换账号", false)
		c.markDirty()
		return
	}
	if err := c.switchHandler(key); err != nil {
		c.setLoginState("切换失败："+err.Error(), false)
		c.markDirty()
	}
}

func (c *Controller) SetLoginServer(v string) { c.loginServer.SetValue(v) }

// OpenLogin shows the first-run (or token-expired) login screen. Credentials
// are cleared on the UI thread here (and in AttachSession), never from the
// async login goroutine.
func (c *Controller) OpenLogin(status string) {
	c.setLoginState(status, false)
	c.loginPass.SetValue("")
	c.loginToken.SetValue("")
	c.loginMode = loginModePassword
	c.openOverlay(ovLogin, "登录 Matrix")
	c.refreshLoginRows()
}

func (c *Controller) refreshLoginRows() {
	if c.loginMode != loginModeAccounts {
		c.setOverlayRows(nil)
		return
	}
	rows := []overlayRow{}
	if c.accountsHandler != nil {
		for _, a := range c.accountsHandler() {
			rows = append(rows, overlayRow{Key: "loginacct:" + a.Key, Label: a.Label, Sub: a.Sub})
		}
	}
	c.setOverlayRows(rows)
}

// AttachSession is called by the host after a successful in-app login.
func (c *Controller) AttachSession(s *matrix.Session) {
	c.loginPass.SetValue("")
	c.loginToken.SetValue("")
	c.session = s
	c.demo = false
	c.closeOverlay()
	c.refresh()
	if c.tree != nil {
		c.tree.MarkDirty(c.tree.Root())
	}
}

// EnableDemo loads the offline sample conversations without a restart.
func (c *Controller) EnableDemo() {
	matrix.LoadDemo(c.store, "@me:example.org")
	c.session = nil
	c.demo = true
	c.closeOverlay()
	c.refresh()
	if c.tree != nil {
		c.tree.MarkDirty(c.tree.Root())
	}
}

// ApplySettings is the single entry point for persisted app settings.
func (c *Controller) ApplySettings(s Settings) {
	c.settings = s.normalize()
	setPalette(c.settings.Theme)
	applyTheme(c.cfg)
	c.cfg.SetTextScale(c.settings.TextScale)
	if c.compose != nil {
		c.compose.SetFillColor(light.composer)
	}
	if c.tree != nil {
		c.tree.MarkDirty(c.tree.Root())
	}
}

func (c *Controller) loginFieldRect(b uimath.Rect, i int) uimath.Rect {
	return uimath.NewRect(b.X+28, b.Y+126+float32(i)*68, b.Width-56, 34)
}

func (c *Controller) loginTabRect(b uimath.Rect, i int) uimath.Rect {
	w := (b.Width - 56) / 3
	return uimath.NewRect(b.X+28+float32(i)*w, b.Y+58, w-4, 30)
}

func (c *Controller) loginInputs() []*widget.Input {
	return []*widget.Input{c.loginServer, c.loginUser, c.loginPass, c.loginToken}
}

// placeLogin positions the four dedicated inputs. Only the fields for the
// active tab are visible; hiding is done by assigning an empty rect.
func (c *Controller) placeLogin(b uimath.Rect) {
	for _, inp := range c.loginInputs() {
		c.set(inp, 0, 0, 0, 0)
	}
	if c.loginMode == loginModeAccounts {
		return
	}
	c.set(c.loginServer, c.loginFieldRect(b, 0).X, c.loginFieldRect(b, 0).Y,
		c.loginFieldRect(b, 0).Width, c.loginFieldRect(b, 0).Height)
	if c.loginMode == loginModePassword {
		u := c.loginFieldRect(b, 1)
		p := c.loginFieldRect(b, 2)
		c.set(c.loginUser, u.X, u.Y, u.Width, u.Height)
		c.set(c.loginPass, p.X, p.Y, p.Width, p.Height)
		return
	}
	t := c.loginFieldRect(b, 2)
	c.set(c.loginToken, t.X, t.Y, t.Width, t.Height)
}

func (c *Controller) probeLoginFlows() {
	if c.flowsHandler == nil {
		return
	}
	server := strings.TrimSpace(c.loginServer.Value())
	if server == "" {
		return
	}
	c.setLoginState("正在探测登录方式…", false)
	c.markDirty()
	go func() {
		flows, err := c.flowsHandler(server)
		if err != nil {
			c.setLoginState("无法连接服务器："+err.Error(), false)
			c.postUI(c.markDirty)
			return
		}
		status := "登录方式：" + strings.Join(flows, "、")
		for _, f := range flows {
			if f == "m.login.sso" {
				status += "（SSO 请在浏览器完成后切到 Token）"
			}
		}
		c.setLoginState(status, false)
		c.postUI(c.markDirty)
	}()
}

func (c *Controller) loginRequest() LoginRequest {
	return LoginRequest{
		Server:   strings.TrimSpace(c.loginServer.Value()),
		User:     strings.TrimSpace(c.loginUser.Value()),
		Password: c.loginPass.Value(),
		Token:    strings.TrimSpace(c.loginToken.Value()),
	}
}

// loginRequestValid is pure so the form rules can be unit tested.
func loginRequestValid(req LoginRequest, mode int) string {
	if req.Server == "" {
		return "先填写 homeserver 地址"
	}
	if mode == loginModePassword {
		if req.User == "" {
			return "先填写用户 ID"
		}
		if req.Password == "" {
			return "先填写密码"
		}
	} else if req.Token == "" {
		return "先填写 access token"
	}
	return ""
}

func (c *Controller) submitLogin() {
	_, busy := c.loginState()
	if busy || c.loginHandler == nil {
		return
	}
	if c.loginMode == loginModeAccounts {
		return
	}
	req := c.loginRequest()
	if msg := loginRequestValid(req, c.loginMode); msg != "" {
		c.setLoginState(msg, false)
		c.markDirty()
		return
	}
	c.setLoginState("正在登录…", true)
	c.markDirty()
	go func() {
		who, err := c.loginHandler(req)
		if err != nil {
			c.setLoginState("登录失败："+err.Error(), false)
			c.postUI(c.markDirty)
			return
		}
		c.setLoginState("", false)
		c.postUI(func() {
			c.closeOverlay()
			c.showToast("已登录 " + who)
			c.refresh()
		})
	}()
}

func (c *Controller) clickLogin(x, y float32, b uimath.Rect) bool {
	if c.ovKind != ovLogin {
		return false
	}
	for i := range []string{"密码登录", "Token", "已保存账号"} {
		if inRect(x, y, c.loginTabRect(b, i)) {
			c.loginMode = i
			c.setLoginState("", false)
			c.refreshLoginRows()
			c.place(c.width, c.height)
			c.tree.MarkDirty(c.tree.Root())
			return true
		}
	}
	if c.loginMode == loginModeAccounts {
		if c.overlayPages() > 1 {
			for i := 0; i < 2; i++ {
				if inRect(x, y, c.overlayButtonRect(b, i)) {
					c.turnOverlayPage(i*2 - 1)
					return true
				}
			}
		}
		for i, row := range c.visibleOverlayRows() {
			if inRect(x, y, c.overlayRowRect(b, i)) {
				c.activateRow(row)
				return true
			}
		}
		return true // the whole accounts body is inert outside rows
	}
	for i, label := range []string{"离线演示", "登录"} {
		if !inRect(x, y, c.overlayButtonRect(b, i)) {
			continue
		}
		switch label {
		case "离线演示":
			c.EnableDemo()
		default:
			c.submitLogin()
		}
		return true
	}
	// Server field doubles as the flows-probe affordance when clicked.
	if inRect(x, y, c.loginFieldRect(b, 0)) {
		c.probeLoginFlows()
	}
	return true
}

func (c *Controller) drawLogin(p *painter, b uimath.Rect) {
	status, busy := c.loginState()
	tabs := []string{"密码登录", "Token", "已保存账号"}
	for i, label := range tabs {
		r := c.loginTabRect(b, i)
		bg, fg := light.hover, light.secondary
		if i == c.loginMode {
			bg, fg = light.accent, light.accentText
		}
		p.rect(r, bg, 8, zFill)
		p.text(label, r.X+8, r.Y+7, 12, r.Width-16, fg, zText)
	}
	if c.loginMode == loginModeAccounts {
		for i, row := range c.visibleOverlayRows() {
			r := c.overlayRowRect(b, i)
			p.rect(r, light.hover, 8, zFill)
			p.text(p.truncate(row.Label, 13, r.Width-20), r.X+12, r.Y+7, 13, r.Width-20, light.text, zText)
			if row.Sub != "" {
				p.text(p.truncate(row.Sub, 10, r.Width-20), r.X+12, r.Y+27, 10, r.Width-20, light.muted, zText)
			}
		}
		if len(c.ovRows) == 0 {
			p.text("还没有保存的账号", b.X+28, b.Y+rowTop, 13, b.Width-56, light.muted, zText)
		}
	} else {
		labels := []string{"Homeserver", "用户 ID", "密码"}
		if c.loginMode == loginModeToken {
			labels = []string{"Homeserver", "访问令牌", ""}
		}
		for i, label := range labels {
			if label == "" {
				continue
			}
			r := c.loginFieldRect(b, i)
			p.text(label, r.X, r.Y-22, 11, r.Width, light.secondary, zText)
		}
		if c.loginMode == loginModeToken {
			p.text("SSO 服务器请在浏览器完成认证后把 token 粘贴到这里",
				b.X+28, c.loginFieldRect(b, 1).Y, 10, b.Width-56, light.muted, zText)
		}
	}
	if status != "" {
		for i, line := range p.wrap(status, 11, b.Width-56) {
			if i > 2 {
				break
			}
			p.text(line, b.X+28, b.Y+330+float32(i)*18, 11, b.Width-56, light.accent, zText)
		}
	}
	for i, label := range []string{"离线演示", "登录"} {
		r := c.overlayButtonRect(b, i)
		bg, fg := light.hover, light.text
		if i == 1 {
			bg, fg = light.accent, light.accentText
		}
		if i == 1 && busy {
			label, bg, fg = "登录中", light.hover, light.muted
		}
		p.rect(r, bg, 8, zFill)
		p.text(label, r.X+18, r.Y+8, 13, r.Width-20, fg, zText)
	}
}
