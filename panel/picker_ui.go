package panel

import (
	uimath "github.com/kasuganosora/ui/math"
)

const (
	pickerW = 460.0
	pickerH = 420.0
)

func pickerFrameBounds(w, h float32) uimath.Rect {
	return uimath.NewRect((w-pickerW)/2, (h-pickerH)/2, pickerW, pickerH)
}

func (c *Controller) placePicker(w, h float32) {
	if !c.pickerOpen {
		c.set(c.pickerBG, 0, 0, 0, 0)
		c.set(c.picker, 0, 0, 0, 0)
		return
	}
	f := pickerFrameBounds(w, h)
	c.set(c.pickerBG, f.X, f.Y, f.Width, f.Height)
	c.set(c.picker, f.X+20, f.Y+52, f.Width-40, f.Height-72)
}

func (c *Controller) togglePicker() {
	c.pickerOpen = !c.pickerOpen
	c.placePicker(c.width, c.height)
	c.tree.MarkDirty(c.tree.Root())
}

func (c *Controller) drawPickerFrame(p *painter, b uimath.Rect) {
	if b.IsEmpty() {
		return
	}
	p.rect(uimath.NewRect(0, 0, c.width, c.height), uimath.ColorHex("#1B2027"), 0, zBack)
	p.rect(b, light.page, 14, zFill)
	p.border(b, light.line, 1, 14, zFill)
	p.text("选择附件", b.X+20, b.Y+16, 15, b.Width-80, light.text, zText)
	p.text(c.picker.Path(), b.X+20, b.Y+38, 10, b.Width-80, light.muted, zText)
	close := c.pickerCloseRect()
	p.rect(close, light.hover, 8, zFill)
	p.text("×", close.X+11, close.Y+4, 16, 0, light.secondary, zText)
}

func (c *Controller) pickerCloseRect() uimath.Rect {
	b := pickerFrameBounds(c.width, c.height)
	return uimath.NewRect(b.X+b.Width-46, b.Y+12, 30, 30)
}

func (c *Controller) clickPickerFrame(x, y float32) {
	if !c.pickerOpen {
		return
	}
	r := c.pickerCloseRect()
	if x >= r.X && x <= r.X+r.Width && y >= r.Y && y <= r.Y+r.Height {
		c.togglePicker()
	}
}

func (c *Controller) pickFile(virtual string) {
	path, err := c.fileSrc.local(virtual)
	c.togglePicker()
	if err != nil {
		c.showToast("路径无效：" + err.Error())
		return
	}
	c.sendAttachment(path)
}

func (c *Controller) sendAttachment(path string) bool {
	if c.session == nil {
		c.showToast("演示模式不能发送文件")
		return false
	}
	room := c.selected
	if room == "" {
		c.showToast("先选择一段会话")
		return false
	}
	c.chatOff = 0
	c.showToast("正在发送附件…")
	ctx, id, done := c.beginUpload(path)
	go func() {
		defer c.finishUpload(done)
		err := c.session.SendAttachmentWithTxn(ctx, room, path,
			c.uploadProgress(id), func(txn string) { c.bindUploadTxn(id, txn) })
		msg := "附件已发送"
		if err != nil {
			msg = "发送失败：" + err.Error()
		}
		c.postUI(func() { c.showToast(msg) })
	}()
	return true
}
