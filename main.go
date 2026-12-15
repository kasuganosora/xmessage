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

func main() {
	homeserver := flag.String("homeserver", "", "Matrix homeserver 地址，如 https://example.org")
	user := flag.String("user", "", "Matrix 用户 ID，如 @me:example.org")
	password := flag.String("password", "", "密码（仅用于换取 token，不写入磁盘）")
	token := flag.String("token", "", "访问令牌（优先于 -password）")
	sessionFile := flag.String("session", sessionPath(), "保存访问令牌的文件（0600）")
	demo := flag.Bool("demo", false, "离线演示模式：用内置示例会话展示布局")
	backend := flag.String("backend", "auto", "渲染后端（auto/metal/vulkan/gl）")
	sdf := flag.Bool("sdf", false, "字形使用 SDF 距离场图集（默认灰度覆盖率）")
	width := flag.Int("width", 1280, "窗口宽度")
	height := flag.Int("height", 800, "窗口高度")
	logout := flag.Bool("logout", false, "删除已保存的访问令牌后退出")
	noE2EE := flag.Bool("no-e2ee", false, "关闭端到端加密（故障排查用）")
	flag.Parse()

	if *logout {
		if err := os.Remove(*sessionFile); err != nil && !os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, "删除会话失败：", err)
			os.Exit(1)
		}
		fmt.Println("已删除本地访问令牌")
		return
	}

	bt, err := parseBackend(*backend)
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(2)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := matrix.NewStore()
	var session *matrix.Session
	// A previously saved token is a valid credential source: without this
	// check a second launch would silently fall back to the offline demo.
	saved, savedErr := loadSession(*sessionFile)
	hasCredentials := *homeserver != "" || *token != "" || *password != "" || *user != "" || savedErr == nil
	demoMode := *demo || !hasCredentials

	if demoMode {
		matrix.LoadDemo(store, "@me:example.org")
	} else {
		server := *homeserver
		if server == "" {
			server = saved.Server
		}
		client, err := matrix.NewClient(server, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "错误：", err)
			os.Exit(2)
		}
		switch {
		case *token != "":
			client.Token = *token
			if _, err := client.Whoami(ctx); err != nil {
				fmt.Fprintln(os.Stderr, "令牌校验失败：", err)
				os.Exit(1)
			}
		case *password != "":
			if *user == "" {
				fmt.Fprintln(os.Stderr, "错误：-password 需要同时提供 -user")
				os.Exit(2)
			}
			if err := client.Login(ctx, *user, *password); err != nil {
				fmt.Fprintln(os.Stderr, "登录失败：", err)
				os.Exit(1)
			}
			if err := saveSession(*sessionFile, savedSession{
				Server: client.Server, UserID: client.UserID,
				Token: client.Token, DeviceID: client.DeviceID,
			}); err != nil {
				fmt.Fprintln(os.Stderr, "保存令牌失败（本次仍可继续）：", err)
			}
		case savedErr == nil:
			client.Token = saved.Token
			client.UserID = saved.UserID
			if _, err := client.Whoami(ctx); err != nil {
				fmt.Fprintln(os.Stderr, "已保存的令牌失效（可用 -logout 清除）：", err)
				os.Exit(1)
			}
		default:
			fmt.Fprintln(os.Stderr, "错误：需要 -token、-password 或已保存的会话；也可用 -demo 离线演示")
			os.Exit(2)
		}
		store.SetIdentity(client.UserID, client.Server)
		session = matrix.NewSession(client, store)
		if !*noE2EE && client.DeviceID != "" {
			statePath, pathErr := matrix.CryptoStorePath(client.UserID, client.DeviceID)
			if pathErr == nil {
				cr, cryptoErr := matrix.NewCrypto(ctx, client, store, client.DeviceID, statePath)
				if cryptoErr != nil {
					// Start in plaintext rather than crashing: unknown rooms
					// will show an undecryptable placeholder.
					fmt.Fprintln(os.Stderr, "端到端加密初始化失败：", cryptoErr)
				} else {
					session.AttachCrypto(cr)
				}
			}
		}
		go session.Run(ctx)
	}

	if ui.NewFontEngine() == nil {
		fmt.Fprintln(os.Stderr, "提示：未检测到 FreeType，已切换到纯 Go 字体引擎")
	}
	app, err := ui.NewApp(ui.AppOptions{
		Title: "Matrix", Width: *width, Height: *height, Backend: bt, FontSDF: *sdf,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "界面初始化失败：", err)
		os.Exit(1)
	}
	defer app.Destroy()

	ctl := panel.New(app, store, session, demoMode, ctx)
	app.SetOnLayout(ctl.Layout)
	if demoMode {
		fmt.Println("Matrix 客户端（演示模式）：内置示例会话，输入框可直接发消息")
	} else {
		fmt.Println("Matrix 客户端已连接：", store.Snapshot().Server)
	}
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "运行出错：", err)
		os.Exit(1)
	}
}
