package panel

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	uimath "github.com/kasuganosora/ui/math"
)

// Attachment uploads run concurrently. Each job owns its context, progress
// counters and the optimistic row's transaction ID, so cancelling one cannot
// cancel the others and progress bars never show another file's bytes.

const (
	maxConcurrentUploads = 4
	maxVisibleUploadBars = 3
)

type uploadJob struct {
	id       string
	name     string
	txn      string
	sent     int64
	total    int64
	done     context.CancelFunc
	drop     bool // started by the window-drop queue
	finished bool
}

type uploadView struct {
	Name  string
	Txn   string
	Sent  int64
	Total int64
}

// beginUpload registers a job and returns its context, id and a done callback.
// The done callback is idempotent and is also what cancelUpload invokes, so a
// cancelled job is removed from the table exactly once.
func (c *Controller) beginUpload(path string) (context.Context, string, context.CancelFunc) {
	ctx, cancel := context.WithCancel(c.ctx)
	c.uploadMu.Lock()
	c.uploadSeq++
	id := "up-" + itoa(c.uploadSeq)
	job := &uploadJob{id: id, name: filepath.Base(path), drop: c.nextDropJob}
	c.nextDropJob = false
	c.uploads[id] = job
	c.uploadMu.Unlock()
	var done func()
	done = func() {
		c.uploadMu.Lock()
		job := c.uploads[id]
		if job == nil || job.finished {
			c.uploadMu.Unlock()
			return
		}
		job.finished = true
		delete(c.uploads, id)
		c.uploadMu.Unlock()
		cancel()
		c.postUI(c.markDirty)
		if job.drop {
			c.dropDone()
		}
	}
	c.uploadMu.Lock()
	if job := c.uploads[id]; job != nil {
		job.done = context.CancelFunc(done)
	}
	c.uploadMu.Unlock()
	c.postUI(c.markDirty)
	return ctx, id, context.CancelFunc(done)
}

// uploadProgress returns a per-job progress callback.
func (c *Controller) uploadProgress(id string) func(sent, total int64) {
	return func(sent, total int64) {
		c.uploadMu.Lock()
		job := c.uploads[id]
		if job != nil {
			job.sent, job.total = sent, total
		}
		c.uploadMu.Unlock()
		c.postUI(c.markDirty)
	}
}

// reserveDropUpload marks the next beginUpload call as coming from the drop
// queue; both run on the UI thread, so the hand-off needs no channel.
func (c *Controller) reserveDropUpload() {
	c.uploadMu.Lock()
	c.nextDropJob = true
	c.uploadMu.Unlock()
}

func (c *Controller) bindUploadTxn(id, txn string) {
	c.uploadMu.Lock()
	if job := c.uploads[id]; job != nil {
		job.txn = txn
	}
	c.uploadMu.Unlock()
}

// finishUpload kept as an explicit call for readability at call sites; the
// returned done callback already performs all cleanup.
func (c *Controller) finishUpload(done context.CancelFunc) {
	if done != nil {
		done()
	}
}

func (c *Controller) cancelUpload() {
	c.uploadMu.Lock()
	var done context.CancelFunc
	for _, job := range c.uploads {
		done = job.done
		break
	}
	c.uploadMu.Unlock()
	if done == nil {
		c.showToast("当前没有正在上传的附件")
		return
	}
	done()
	c.showToast("已取消 1 个上传任务")
}

// cancelUploadTxn cancels the job behind an optimistic message row.
func (c *Controller) cancelUploadTxn(txn string) bool {
	c.uploadMu.Lock()
	var done context.CancelFunc
	for _, job := range c.uploads {
		if job.txn != "" && job.txn == txn {
			done = job.done
			break
		}
	}
	c.uploadMu.Unlock()
	if done == nil {
		return false
	}
	done()
	return true
}

func (c *Controller) uploadActive() bool {
	c.uploadMu.Lock()
	defer c.uploadMu.Unlock()
	return len(c.uploads) > 0
}

func (c *Controller) uploadCount() int {
	c.uploadMu.Lock()
	defer c.uploadMu.Unlock()
	return len(c.uploads)
}

func (c *Controller) uploadSnapshots() []uploadView {
	c.uploadMu.Lock()
	defer c.uploadMu.Unlock()
	out := make([]uploadView, 0, len(c.uploads))
	for _, job := range c.uploads {
		out = append(out, uploadView{Name: job.name, Txn: job.txn, Sent: job.sent, Total: job.total})
	}
	return out
}

func (c *Controller) drawUploadProgress(p *painter, b uimath.Rect) {
	views := c.uploadSnapshots()
	if len(views) == 0 {
		return
	}
	shown := views
	if len(shown) > maxVisibleUploadBars {
		shown = shown[:maxVisibleUploadBars]
	}
	for i, v := range shown {
		pct := float32(0)
		if v.Total > 0 {
			pct = float32(v.Sent) / float32(v.Total)
		}
		if pct > 1 {
			pct = 1
		}
		bar := uimath.NewRect(b.X+16, b.Y+b.Height-84-float32(i)*28, b.Width-32, 26)
		p.rect(bar, light.hover, 8, zFill)
		if pct > 0 {
			p.rect(uimath.NewRect(bar.X, bar.Y, bar.Width*pct, bar.Height), light.accent, 8, zFill)
		}
		label := "上传 " + p.truncate(v.Name, 10, bar.Width*0.6)
		if v.Total > 0 {
			label += " · " + itoa(int(pct*100)) + "%"
		}
		p.text(label, bar.X+10, bar.Y+6, 10, bar.Width-20, light.text, zText)
	}
	if len(views) > maxVisibleUploadBars {
		p.text("还有 "+itoa(len(views)-maxVisibleUploadBars)+" 个上传任务",
			b.X+26, b.Y+b.Height-84-float32(len(shown))*28+4, 10, 0, light.secondary, zText)
	}
}

// clipboardPath reads a file path from the OS clipboard. Pasting a path (or a
// file:// URL) is the fallback gesture on platforms without a window drop
// bridge; macOS installs one in drop_darwin.go.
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

// sendPath sends a pasted, typed or dropped filesystem path as an attachment.
// It reports whether an upload actually started, which the drop queue uses to
// keep going when a file was rejected before the network call.
func (c *Controller) sendPath(path string) bool {
	path = normalizeFilePath(path)
	if path == "" {
		var err error
		path, err = clipboardPath()
		if err != nil || path == "" {
			c.showToast("剪贴板里没有文件路径")
			return false
		}
	}
	if _, err := os.Stat(path); err != nil {
		c.showToast("路径不存在：" + filepath.Base(path))
		return false
	}
	return c.sendAttachment(path)
}
