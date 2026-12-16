package panel

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"matrix-client/matrix"
)

// Audio/video bytes are fetched through the same (possibly encrypted)
// attachment path as a normal download. The system player is one consumer of
// the resulting temp file; the in-app player in player_ui.go is the other.

func playableAttachment(a *matrix.Attachment) bool {
	return a != nil && (a.Kind == "m.video" || a.Kind == "m.audio") && a.URI != ""
}

func openFile(path string) {
	var cmd *exec.Cmd
	switch {
	case fileExists("/usr/bin/open"):
		cmd = exec.Command("/usr/bin/open", path)
	case fileExists("/usr/bin/xdg-open"):
		cmd = exec.Command("/usr/bin/xdg-open", path)
	default:
		return
	}
	_ = cmd.Start()
}

// preparePlaybackFile writes the decrypted attachment to a per-session temp
// directory. It runs on a worker goroutine; callers must hop back to the UI
// thread before touching the controller.
func (c *Controller) preparePlaybackFile(m matrix.Message) (string, string, error) {
	data, _, err := c.session.FetchAttachment(c.ctx, m, false)
	if err != nil {
		return "", "", err
	}
	name := filepath.Base(m.Attachment.Filename)
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "media" + extensionFor(m.Attachment.MimeType)
	}
	dir, err := os.MkdirTemp("", "matrix-client-play-")
	if err != nil {
		return "", "", err
	}
	path := filepath.Join(dir, strings.ReplaceAll(name, string(filepath.Separator), "_"))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", "", err
	}
	return path, name, nil
}

func (c *Controller) playAttachment(m matrix.Message) {
	if c.session == nil || !playableAttachment(m.Attachment) {
		c.showToast("该消息没有可播放的音视频")
		return
	}
	c.showToast("正在准备播放…")
	go func() {
		path, name, err := c.preparePlaybackFile(m)
		msg := "已交给系统播放器：" + name
		if err != nil {
			msg = "下载失败：" + err.Error()
			c.postUI(func() { c.showToast(msg) })
			return
		}
		openFile(path)
		c.postUI(func() { c.showToast(msg) })
	}()
}

func extensionFor(mimeType string) string {
	switch {
	case strings.HasPrefix(mimeType, "video/mp4"):
		return ".mp4"
	case strings.HasPrefix(mimeType, "audio/mpeg"):
		return ".mp3"
	case strings.HasPrefix(mimeType, "audio/ogg"):
		return ".ogg"
	case strings.HasPrefix(mimeType, "video/webm"):
		return ".webm"
	default:
		return ""
	}
}
