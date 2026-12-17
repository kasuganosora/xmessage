package panel

import "strings"

// Crypto device / verification UI. Actions are dispatched to the session's
// crypto facade so the panel never touches Olm state directly.
func (c *Controller) cryptoRows() []overlayRow {
	rows := []overlayRow{}
	st := c.store.Snapshot()
	enc := 0
	for _, r := range st.Rooms {
		if r.Encrypted {
			enc++
		}
	}
	rows = append(rows, overlayRow{
		Key: "crypto:status", Label: "端到端加密已启用",
		Sub: itoa(enc) + " 个加密房间 · " + st.UserID,
	})
	if c.session != nil {
		for _, line := range c.session.CryptoDevices() {
			deviceID := ""
			if fields := strings.Fields(line); len(fields) > 0 {
				deviceID = fields[0]
			}
			rows = append(rows, overlayRow{
				Key: "crypto:verifydevice|" + deviceID, Label: line,
				Sub: "点击用自签名密钥验证此设备",
			})
		}
	}
	rows = append(rows,
		overlayRow{Key: "crypto:verification", Label: "交互式验证 (SAS / emoji)", Sub: "与对方设备核对 emoji 并标记可信"},
		overlayRow{Key: "crypto:export", Label: "导出恢复密钥", Sub: "显示为一次性文本，请自行妥善保存"},
		overlayRow{Key: "crypto:import", Label: "导入恢复密钥", Sub: "在输入框里粘贴恢复密钥"},
		overlayRow{Key: "crypto:backup", Label: "从密钥备份恢复历史消息", Sub: "下载并导入线上 Megolm 会话密钥"},
		overlayRow{Key: "crypto:backupwrite", Label: "启用并上传密钥备份", Sub: "创建/复用备份版本，上传未备份的会话密钥"},
		overlayRow{Key: "crypto:verify", Label: "生成本设备交叉签名", Sub: "首次使用时发布交叉签名密钥"},
		overlayRow{Key: "crypto:exportseeds", Label: "导出密钥种子", Sub: "base64 文本，可离线备份"},
		overlayRow{Key: "crypto:importseeds", Label: "导入密钥种子", Sub: "在输入框里粘贴种子文本"},
	)
	return rows
}

func (c *Controller) cryptoAction(key string) {
	if c.session == nil {
		c.showToast("加密功能需要连接 homeserver")
		return
	}
	value := strings.TrimSpace(c.modalInput.Value())
	run := func(fn func() (string, error)) {
		epoch := c.ovEpoch()
		go func() {
			out, err := fn()
			if err != nil {
				c.toastAsync("操作失败：" + err.Error())
				return
			}
			if out != "" {
				c.setOverlayRowsAsync(epoch, []overlayRow{{Key: "crypto:result", Label: out}})
				copyToClipboard(out)
				c.toastAsync("结果已复制")
			} else {
				c.toastAsync("已完成")
			}
		}()
	}
	switch key {
	case "verification":
		c.openOverlay(ovVerify, "交互式验证")
	case "export":
		run(func() (string, error) { return c.session.ExportRecoveryKey(c.ctx) })
	case "import":
		if value == "" {
			c.showToast("先粘贴恢复密钥")
			return
		}
		run(func() (string, error) { return "", c.session.ImportRecoveryKey(c.ctx, value) })
	case "backup":
		run(func() (string, error) { return c.session.RestoreKeyBackup(c.ctx) })
	case "backupwrite":
		run(func() (string, error) { return c.session.EnableKeyBackup(c.ctx) })
	case "verify":
		run(func() (string, error) { return c.session.SetupCrossSigning(c.ctx) })
	case "exportseeds":
		run(func() (string, error) { return c.session.ExportSeeds(c.ctx) })
	case "importseeds":
		if value == "" {
			c.showToast("先粘贴密钥种子")
			return
		}
		run(func() (string, error) { return "", c.session.ImportSeeds(c.ctx, value) })
	default:
		if strings.HasPrefix(key, "verifydevice|") {
			id := strings.TrimPrefix(key, "verifydevice|")
			if id == "" {
				return
			}
			run(func() (string, error) { return "", c.session.VerifyCryptoDevice(c.ctx, id) })
			return
		}
		c.showToast("该设备项仅用于展示")
	}
}
