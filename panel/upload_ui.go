package panel

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	uimath "github.com/kasuganosora/ui/math"
)

// Attachment upload state. One upload at a time: starting a second cancels
// the first, whose optimistic row is then marked failed by the Session.

func (c *Controller) beginUpload(path string) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(c.ctx)
	c.uploadMu.Lock()
	if c.uploadCancel != nil {
		c.uploadCancel()
	}
	c.uploadCancel = cancel
	c.uploadName = filepath.Base(path)
	c.uploadSent, c.uploadTotal = 0, 0
	c.uploadMu.Unlock()
	return ctx, cancel
}

func (c *Controller) updateUpload(sent, total int64) {
	c.uploadMu.Lock()
	c.uploadSent, c.uploadTotal = sent, total
	c.uploadMu.Unlock()
	if c.tree != nil {
		c.tree.MarkDirty(c.tree.Root())
	}
}

func (c *Controller) finishUpload(cancel context.CancelFunc) {
	c.uploadMu.Lock()
	if c.uploadCancel != nil {
		c.uploadCancel = nil
		c.uploadName, c.uploadSent, c.uploadTotal = "", 0, 0
	}
	c.uploadMu.Unlock()
	cancel()
	if c.tree != nil {
		c.tree.MarkDirty(c.tree.Root())
	}
}

func (c *Controller) cancelUpload() {
	c.uploadMu.Lock()
	cancel := c.uploadCancel
	c.uploadMu.Unlock()
	if cancel == nil {
		c.showToast("当前没有正在上传的附件")
		return
	}
	cancel()
	c.showToast("已取消上传")
}

func (c *Controller) uploadActive() bool {
	c.uploadMu.Lock()
	defer c.uploadMu.Unlock()
	return c.uploadCancel != nil
}

func (c *Controller) uploadSnapshot() (string, int64, int64) {
	c.uploadMu.Lock()
	defer c.uploadMu.Unlock()
	return c.uploadName, c.uploadSent, c.uploadTotal
}

func (c *Controller) drawUploadProgress(p *painter, b uimath.Rect) {
	name, sent, total := c.uploadSnapshot()
	if name == "" {
		return
	}
	pct := float32(0)
	if total > 0 {
		pct = float32(sent) / float32(total)
	}
	if pct > 1 {
		pct = 1
	}
	bar := uimath.NewRect(b.X+16, b.Y+b.Height-84, b.Width-32, 26)
	p.rect(bar, light.hover, 8, zFill)
	if pct > 0 {
		p.rect(uimath.NewRect(bar.X, bar.Y, bar.Width*pct, bar.Height), light.accent, 8, zFill)
	}
	label := "上传 " + p.truncate(name, 10, bar.Width*0.6)
	if total > 0 {
		label += " · " + itoa(int(pct*100)) + "%"
	}
	p.text(label, bar.X+10, bar.Y+6, 10, bar.Width-20, light.text, zText)
}

// clipboardPath reads a file path from the OS clipboard. Drag-and-drop is
// not plumbed through the ui library's backend, so pasting a path (or a
// file:// URL) into the app is the supported "drop a file in" gesture.
func clipboardPath() (string, error) {
	var cmd *exec.Cmd
	switch {
	case fileExists("/usr/bin/pbpaste"):
		cmd = exec.Command("/usr/bin/pbpaste")
	case fileExists("/usr/bin/xclip"):
		cmd = exec.Command("/usr/bin/xclip", "-selection", "clipboard", "-o")
	default:
		return "", errNoClipboard
	}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return normalizeFilePath(string(out)), nil
}

type clipboardError string

func (e clipboardError) Error() string { return string(e) }

const errNoClipboard clipboardError = "当前平台没有可用的剪贴板命令"

func normalizeFilePath(raw string) string {
	s := strings.Trim(strings.TrimSpace(raw), "\"'")
	if strings.HasPrefix(s, "file://") {
		s = strings.TrimPrefix(s, "file://")
	}
	s = strings.ReplaceAll(s, "\\ ", " ")
	return s
}

// sendPath sends a pasted or typed filesystem path as an attachment.
func (c *Controller) sendPath(path string) {
	path = normalizeFilePath(path)
	if path == "" {
		var err error
		path, err = clipboardPath()
		if err != nil || path == "" {
			c.showToast("剪贴板里没有文件路径")
			return
		}
	}
	if _, err := os.Stat(path); err != nil {
		c.showToast("路径不存在：" + filepath.Base(path))
		return
	}
	c.sendAttachment(path)
}
