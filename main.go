// Matrix Client — a Telegram-style desktop Matrix client built with the GoUI
// widget set. The Matrix protocol lives in ./matrix, the three-pane layout in
// ./panel; this file only wires flags, credentials and the window together.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	ui "github.com/kasuganosora/ui"

	"matrix-client/matrix"
	"matrix-client/panel"
)

type savedSession struct {
	Server   string `json:"server"`
	UserID   string `json:"user_id"`
	Token    string `json:"access_token"`
	DeviceID string `json:"device_id,omitempty"`
}

func sessionPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "matrix-client", "session.json")
}

func loadSession(path string) (savedSession, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return savedSession{}, err
	}
	var s savedSession
	if err := json.Unmarshal(data, &s); err != nil {
		return savedSession{}, err
	}
	if s.Token == "" || s.Server == "" {
		return savedSession{}, fmt.Errorf("会话文件内容不完整")
	}
	return s, nil
}

func saveSession(path string, s savedSession) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0600)
}

func parseBackend(name string) (ui.BackendType, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "auto":
		return ui.BackendAuto, nil
	case "metal", "mtl":
		return ui.BackendMetal, nil
	case "vulkan", "vk":
		return ui.BackendVulkan, nil
	case "gl", "opengl":
		return ui.BackendOpenGL, nil
	default:
		return ui.BackendAuto, fmt.Errorf("未知渲染后端 %q（auto/metal/vulkan/gl）", name)
	}
}

// appRuntime owns everything that must be rebuilt when the user logs in from
// the GUI: client, session, sync goroutine, crypto and the saved account book.
type appRuntime struct {
	ctx            context.Context
	store          *matrix.Store
	ctl            *panel.Controller
	sessPath       string
	settings       panel.Settings
	noE2EE         bool
	session        *matrix.Session
	sessionCancel  context.CancelFunc
	historyWarning string
}

// install persists credentials, restores local state and starts /sync. It is
// shared by CLI startup and the in-app login form so the two paths cannot
// drift apart (crypto init, persister wiring, account book).
func (rt *appRuntime) install(client *matrix.Client, password string) (*matrix.Session, error) {
	if err := saveSession(rt.sessPath, savedSession{
		Server: client.Server, UserID: client.UserID,
		Token: client.Token, DeviceID: client.DeviceID,
	}); err != nil {
		return nil, fmt.Errorf("保存令牌失败: %w", err)
	}
	if password != "" {
		client.Password = password
	}
	if client.UserID != "" {
		book, err := matrix.LoadAccounts()
		if err != nil {
			book = matrix.AccountBook{}
		}
		book.Upsert(matrix.Account{
			UserID: client.UserID, Server: client.Server,
			DeviceID: client.DeviceID, File: rt.sessPath,
		})
		if err := book.Save(); err != nil {
			fmt.Fprintln(os.Stderr, "保存账号列表失败（本次仍可继续）：", err)
		}
	}
	rt.store.SetIdentity(client.UserID, client.Server)
	if p, err := matrix.NewPersister(client.UserID, client.DeviceID); err == nil {
		// The key must be installed before Load: an encrypted transcript
		// cannot be read with the plaintext path.
		if rt.settings.EncryptLocalHistory && client.Token != "" {
			p.SetEncryptionKey(client.Token)
		}
		rt.historyWarning = ""
		if ps, err := p.Load(); err == nil {
			if ps.UserID == client.UserID && ps.Server == client.Server {
				rt.store.Restore(ps)
				rt.store.SetIdentity(client.UserID, client.Server)
			}
		} else if !os.IsNotExist(err) {
			// A decryption failure must not silently look like an empty
			// transcript: tell the user how to recover instead.
			rt.historyWarning = "本地历史读取失败：" + err.Error() +
				"（可在设置中调整「本地历史加密」后重启，或删除该设备的历史文件）"
		}
		rt.store.SetPersister(p)
	}
	if rt.sessionCancel != nil {
		rt.sessionCancel()
	}
	sctx, cancel := context.WithCancel(rt.ctx)
	rt.sessionCancel = cancel
	session := matrix.NewSession(client, rt.store)
	if rt.settings.E2EE && !rt.noE2EE && client.DeviceID != "" {
		statePath, err := matrix.CryptoStorePath(client.UserID, client.DeviceID)
		if err == nil {
			cr, err := matrix.NewCrypto(rt.ctx, client, rt.store, client.DeviceID, statePath)
			if err != nil {
				// Start in plaintext rather than crashing: unknown rooms
				// will show an undecryptable placeholder.
				fmt.Fprintln(os.Stderr, "端到端加密初始化失败：", err)
			} else {
				session.AttachCrypto(cr)
			}
		}
	}
	rt.session = session
	go session.Run(sctx)
	if rt.ctl != nil {
		rt.ctl.AttachSession(session)
	}
	return session, nil
}

func (rt *appRuntime) login(req panel.LoginRequest) (string, error) {
	client, err := matrix.NewClient(req.Server, nil)
	if err != nil {
		return "", err
	}
	if req.Token != "" {
		client.Token = req.Token
		if _, err := client.Whoami(rt.ctx); err != nil {
			return "", fmt.Errorf("令牌校验失败: %w", err)
		}
	} else {
		if err := client.Login(rt.ctx, req.User, req.Password); err != nil {
			return "", err
		}
	}
	if _, err := rt.install(client, req.Password); err != nil {
		return "", err
	}
	return client.UserID, nil
}

func (rt *appRuntime) loginFlows(server string) ([]string, error) {
	client, err := matrix.NewClient(server, nil)
	if err != nil {
		return nil, err
	}
	return client.LoginFlows(rt.ctx)
}

func (rt *appRuntime) savedAccounts() []panel.LoginAccount {
	book, err := matrix.LoadAccounts()
	if err != nil {
		return nil
	}
	out := make([]panel.LoginAccount, 0, len(book.Accounts))
	for _, a := range book.Accounts {
		label := a.UserID
		if book.Active == a.UserID+"|"+a.DeviceID {
			label = "● " + label
		}
		out = append(out, panel.LoginAccount{
			Key: a.UserID + "|" + a.DeviceID, Label: label,
			Sub: a.Server + " · " + a.DeviceID,
		})
	}
	return out
}

func (rt *appRuntime) switchAccount(key string) error {
	cmd := exec.Command(os.Args[0], "-account", key)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	os.Exit(0)
	return nil
}

func main() {
	homeserver := flag.String("homeserver", "", "Matrix homeserver 地址，如 https://example.org")
	user := flag.String("user", "", "Matrix 用户 ID，如 @me:example.org")
	password := flag.String("password", "", "密码（仅用于换取 token，不写入磁盘）")
	token := flag.String("token", "", "访问令牌（优先于 -password）")
	sessionFlag := flag.String("session", "", "保存访问令牌的文件（0600）")
	demo := flag.Bool("demo", false, "离线演示模式：用内置示例会话展示布局")
	backend := flag.String("backend", "auto", "渲染后端（auto/metal/vulkan/gl）")
	sdf := flag.Bool("sdf", false, "字形使用 SDF 距离场图集（默认灰度覆盖率）")
	width := flag.Int("width", 1280, "窗口宽度")
	height := flag.Int("height", 800, "窗口高度")
	logout := flag.Bool("logout", false, "删除已保存的访问令牌后退出")
	noE2EE := flag.Bool("no-e2ee", false, "关闭端到端加密（故障排查用）")
	accountKey := flag.String("account", "", "使用已保存的账号（user_id|device_id）")
	listAccounts := flag.Bool("list-accounts", false, "列出已保存的账号后退出")
	flag.Parse()

	if *listAccounts {
		book, err := matrix.LoadAccounts()
		if err != nil {
			fmt.Println("还没有保存的账号")
			return
		}
		for _, a := range book.Accounts {
			mark := "  "
			if book.Active == a.UserID+"|"+a.DeviceID {
				mark = "* "
			}
			fmt.Printf("%s%s|%s  %s\n", mark, a.UserID, a.DeviceID, a.Server)
		}
		return
	}
	sessPath := *sessionFlag
	if sessPath == "" {
		sessPath = sessionPath()
		if *accountKey != "" {
			book, err := matrix.LoadAccounts()
			if err != nil {
				fmt.Fprintln(os.Stderr, "读取账号列表失败：", err)
				os.Exit(1)
			}
			if a, ok := book.Find(*accountKey); ok && a.File != "" {
				sessPath = a.File
			} else {
				fmt.Fprintln(os.Stderr, "找不到账号：", *accountKey)
				os.Exit(2)
			}
		}
	}

	if *logout {
		if saved, err := loadSession(sessPath); err == nil {
			if c, cerr := matrix.NewClient(saved.Server, nil); cerr == nil {
				c.Token, c.UserID, c.DeviceID = saved.Token, saved.UserID, saved.DeviceID
				// Invalidating the server-side token matters: deleting the
				// local file alone leaves a live device on the account.
				if lerr := c.Logout(context.Background()); lerr != nil {
					fmt.Fprintln(os.Stderr, "服务端登出失败（本地令牌仍会删除）：", lerr)
				}
			}
			if p, perr := matrix.NewPersister(saved.UserID, saved.DeviceID); perr == nil {
				_ = p.Remove()
			}
		}
		if err := os.Remove(sessPath); err != nil && !os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, "删除会话失败：", err)
			os.Exit(1)
		}
		fmt.Println("已登出并删除本地会话与历史")
		return
	}

	bt, err := parseBackend(*backend)
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(2)
	}

	settings := panel.LoadSettings()
	if err := panel.SettingsLoadError(); err != nil {
		fmt.Fprintln(os.Stderr, "设置读取警告：", err)
	}
	settings.Backend = *backend // informational only; -backend is authoritative
	useSDF := *sdf || settings.FontSDF

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := matrix.NewStore()
	rt := &appRuntime{
		ctx: ctx, store: store, sessPath: sessPath,
		settings: settings, noE2EE: *noE2EE,
	}

	saved, savedErr := loadSession(sessPath)
	hasCredentials := *homeserver != "" || *token != "" || *password != "" || *user != "" || savedErr == nil
	demoMode := *demo
	showLogin := !demoMode && !hasCredentials
	loginStatus := ""

	if demoMode {
		matrix.LoadDemo(store, "@me:example.org")
	} else if hasCredentials {
		server := *homeserver
		if server == "" {
			server = saved.Server
		}
		client, err := matrix.NewClient(server, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "错误：", err)
			os.Exit(2)
		}
		pass := ""
		fail := ""
		switch {
		case *token != "":
			client.Token = *token
			if _, err := client.Whoami(ctx); err != nil {
				fail = "令牌校验失败：" + err.Error()
			}
		case *password != "":
			if *user == "" {
				fmt.Fprintln(os.Stderr, "错误：-password 需要同时提供 -user")
				os.Exit(2)
			}
			if err := client.Login(ctx, *user, *password); err != nil {
				fail = "登录失败：" + err.Error()
			}
			pass = *password
		case savedErr == nil:
			client.Token = saved.Token
			client.UserID = saved.UserID
			if _, err := client.Whoami(ctx); err != nil {
				fail = "已保存的令牌失效，请重新登录：" + err.Error()
			}
		case *user != "" && *password == "":
			// Some homeservers only offer SSO. We cannot host the browser
			// callback, so report it instead of failing with an opaque 401.
			flows, ferr := client.LoginFlows(ctx)
			if ferr == nil {
				for _, f := range flows {
					if f == "m.login.sso" {
						fail = "该服务器要求 SSO 登录，请在浏览器完成认证后把 access token 填到 Token 页"
					}
				}
			}
			if fail == "" {
				fmt.Fprintln(os.Stderr, "错误：-user 需要同时提供 -password 或 -token")
				os.Exit(2)
			}
		default:
			fmt.Fprintln(os.Stderr, "错误：需要 -token、-password 或已保存的会话；也可用 -demo 离线演示")
			os.Exit(2)
		}
		if fail != "" {
			// A stale token should lead to the login form, not kill the app.
			loginStatus = fail
			showLogin = true
		} else {
			if _, err := rt.install(client, pass); err != nil {
				fmt.Fprintln(os.Stderr, "初始化会话失败：", err)
				loginStatus = err.Error()
				showLogin = true
			}
		}
	}

	if ui.NewFontEngine() == nil {
		fmt.Fprintln(os.Stderr, "提示：未检测到 FreeType，已切换到纯 Go 字体引擎")
	}
	app, err := ui.NewApp(ui.AppOptions{
		Title: "Matrix", Width: *width, Height: *height, Backend: bt, FontSDF: useSDF,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "界面初始化失败：", err)
		os.Exit(1)
	}
	defer app.Destroy()

	ctl := panel.New(app, store, rt.session, demoMode, ctx)
	rt.ctl = ctl
	ctl.ApplySettings(settings)
	ctl.SetIndexHandler(store.SetSearchIndex)
	store.SetSearchIndex(settings.SearchIndex)
	ctl.SetLoginHandler(rt.login)
	ctl.SetLoginFlows(rt.loginFlows)
	ctl.SetSavedAccounts(rt.savedAccounts)
	ctl.SetAccountSwitcher(rt.switchAccount)
	app.SetOnLayout(ctl.Layout)
	if err := ctl.InstallDropTarget(); err != nil {
		fmt.Fprintln(os.Stderr, "窗口拖放未启用：", err, "（"+panel.DropHint()+"）")
	}
	if rt.historyWarning != "" {
		ctl.NotifyHistoryWarning(rt.historyWarning)
	}
	if showLogin {
		defaultServer := *homeserver
		if defaultServer == "" && savedErr == nil {
			defaultServer = saved.Server
		}
		ctl.SetLoginServer(defaultServer)
		ctl.OpenLogin(loginStatus)
	}
	switch {
	case demoMode:
		fmt.Println("Matrix 客户端（演示模式）：内置示例会话，输入框可直接发消息")
	case showLogin:
		fmt.Println("Matrix 客户端：等待登录")
	default:
		fmt.Println("Matrix 客户端已连接：", store.Snapshot().Server)
	}
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "运行出错：", err)
		os.Exit(1)
	}
}
