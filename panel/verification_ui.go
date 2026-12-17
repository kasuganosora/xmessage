package panel

import (
	"strings"

	uimath "github.com/kasuganosora/ui/math"

	"matrix-client/matrix"
)

// Interactive SAS verification sheet. Emojis and decimals come from the
// verification helper through Session.VerificationState; this file only
// draws them and dispatches the four user decisions.

func (c *Controller) openVerificationFor(userID string) {
	c.ovInput = userID
	c.openOverlay(ovVerify, "交互式验证")
}

func (c *Controller) verifyTarget() string {
	if v := strings.TrimSpace(c.modalInput.Value()); v != "" {
		return v
	}
	if c.session != nil {
		return c.session.DMPeer(c.selected)
	}
	return ""
}

func (c *Controller) verifyButtons() (string, string) {
	switch c.verify.Stage {
	case matrix.VerifyRequested:
		return "拒绝", "接受请求"
	case matrix.VerifyReady:
		return "取消", "开始 emoji 比对"
	case matrix.VerifyEmoji:
		return "不一致", "一致，确认"
	case matrix.VerifyDone, matrix.VerifyCancelled:
		return "关闭", "重新开始"
	default:
		return "取消验证", "发起验证"
	}
}

func (c *Controller) verifyStageText() string {
	s := c.verify
	switch s.Stage {
	case matrix.VerifyRequested:
		return "收到设备验证请求" // incoming or just sent
	case matrix.VerifyReady:
		return "双方已就绪，选择开始 SAS 比对"
	case matrix.VerifyEmoji:
		return "请与对方核对以下 emoji / 数字"
	case matrix.VerifyDone:
		return "验证完成，设备已标记为可信"
	case matrix.VerifyCancelled:
		return "验证已取消：" + s.Reason
	default:
		return "向某用户的所有其它设备发起交互式验证"
	}
}

func (c *Controller) drawVerification(p *painter, b uimath.Rect) {
	s := c.verify
	p.text(p.truncate(c.verifyStageText(), 12, b.Width-40), b.X+20, b.Y+100, 12, b.Width-40, light.text, zText)
	if s.Peer != "" {
		sub := s.Peer
		if s.PeerDevice != "" {
			sub += " · " + s.PeerDevice
		}
		p.text(p.truncate(sub, 10, b.Width-40), b.X+20, b.Y+122, 10, b.Width-40, light.muted, zText)
	}
	if s.Stage == matrix.VerifyEmoji {
		for i, e := range s.Emojis {
			if i >= 7 {
				break
			}
			col, row := i/4, i%4
			r := uimath.NewRect(b.X+24+float32(col)*210, b.Y+160+float32(row)*46, 200, 40)
			p.rect(r, light.hover, 8, zFill)
			name := ""
			if i < len(s.EmojiNames) {
				name = s.EmojiNames[i]
			}
			p.text(string(e)+" "+p.truncate(name, 11, r.Width-40), r.X+10, r.Y+11, 11, r.Width-16, light.text, zText)
		}
		if len(s.Decimals) > 0 {
			parts := make([]string, 0, len(s.Decimals))
			for _, d := range s.Decimals {
				parts = append(parts, itoa(d))
			}
			p.text("数字："+strings.Join(parts, " "), b.X+24, b.Y+360, 11, b.Width-48, light.secondary, zText)
		}
	} else if s.Stage == "" {
		target := c.verifyTarget()
		hint := "在私聊中点开会默认用对方 ID；也可在上方输入框指定"
		if target != "" {
			hint = "目标用户：" + target
		}
		p.text(p.truncate(hint, 10, b.Width-40), b.X+20, b.Y+170, 10, b.Width-40, light.muted, zText)
		p.text("验证通过后会用交叉签名标记对方设备为可信。", b.X+20, b.Y+192, 10, b.Width-40, light.muted, zText)
	}
	left, right := c.verifyButtons()
	for i, label := range []string{left, right} {
		r := c.overlayButtonRect(b, i)
		bg, fg := light.hover, light.text
		if i == 1 {
			bg, fg = light.accent, light.accentText
		}
		p.rect(r, bg, 8, zFill)
		p.text(label, r.X+8, r.Y+8, 12, r.Width-16, fg, zText)
	}
}

func (c *Controller) clickVerification(x, y float32, b uimath.Rect) bool {
	if c.ovKind != ovVerify {
		return false
	}
	for i := 0; i < 2; i++ {
		if inRect(x, y, c.overlayButtonRect(b, i)) {
			c.verifyButton(i)
			return true
		}
	}
	return true
}

func (c *Controller) verifyButton(i int) {
	if c.session == nil {
		c.showToast("交互式验证需要连接 homeserver")
		return
	}
	run := func(fn func() error, ok string) {
		go func() {
			if err := fn(); err != nil {
				c.toastAsync("验证失败：" + err.Error())
			} else if ok != "" {
				c.toastAsync(ok)
			}
		}()
	}
	stage := c.verify.Stage
	if i == 0 {
		switch stage {
		case matrix.VerifyEmoji:
			run(func() error { return c.session.CancelVerification(c.ctx) }, "已取消验证")
		case matrix.VerifyDone, matrix.VerifyCancelled:
			c.session.DismissVerification(c.ctx)
			c.closeOverlay()
		case "":
			c.closeOverlay()
		default:
			run(func() error { return c.session.CancelVerification(c.ctx) }, "已取消验证")
		}
		return
	}
	switch stage {
	case matrix.VerifyRequested:
		run(func() error { return c.session.AcceptVerification(c.ctx) }, "已接受验证请求")
	case matrix.VerifyReady:
		run(func() error { return c.session.BeginSAS(c.ctx) }, "")
	case matrix.VerifyEmoji:
		run(func() error { return c.session.ConfirmSAS(c.ctx) }, "验证完成")
	case matrix.VerifyDone, matrix.VerifyCancelled:
		c.session.DismissVerification(c.ctx)
		c.showToast("已关闭，点击发起验证可重新开始")
	default:
		target := c.verifyTarget()
		if target == "" {
			c.showToast("先填写用户 ID 或选中一个私聊")
			return
		}
		run(func() error { return c.session.StartVerification(c.ctx, target) }, "验证请求已发送")
	}
}
