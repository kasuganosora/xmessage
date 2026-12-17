package panel

import (
	"os"
	"os/exec"
	"strings"

	"matrix-client/matrix"
)

func (c *Controller) accountRows() []overlayRow {
	book, err := matrix.LoadAccounts()
	rows := []overlayRow{}
	if err == nil {
		for _, a := range book.Accounts {
			key := a.UserID + "|" + a.DeviceID
			label := a.UserID
			if book.Active == key {
				label = "● " + label
			}
			rows = append(rows, overlayRow{
				Key: "account:switch:" + key, Label: label,
				Sub: a.Server + " · " + a.DeviceID,
			})
		}
	}
	rows = append(rows,
		overlayRow{Key: "account:logout", Label: "登出当前账号", Sub: "撤销服务端令牌并删除本地会话与历史"},
		overlayRow{Key: "account:add", Label: "添加账号", Sub: "用 -homeserver / -user / -password 启动一次即可保存"})
	return rows
}

func (c *Controller) accountAction(key string) {
	switch {
	case strings.HasPrefix(key, "switch:"):
		id := strings.TrimPrefix(key, "switch:")
		cmd := exec.Command(os.Args[0], "-account", id)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Start(); err != nil {
			c.showToast("切换失败：" + err.Error())
			return
		}
		// Switching identity means a new store, crypto state and window; the
		// cleanest path is to relaunch with the selected account.
		os.Exit(0)
	case key == "logout":
		if c.session != nil {
			go func() {
				if err := c.session.Logout(c.ctx); err != nil {
					c.toastAsync("服务端登出失败：" + err.Error())
				}
			}()
		}
		if book, err := matrix.LoadAccounts(); err == nil {
			if a, ok := book.Find(book.Active); ok && a.File != "" {
				_ = os.Remove(a.File)
			}
		}
		c.showToast("已登出，可用 -logout 清理默认会话")
		c.closeOverlay()
	case key == "add":
		c.showToast("用 -homeserver / -user / -password 启动一次以保存新账号")
	}
}
