package panel

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"matrix-client/matrix"
)

// Audio/video attachments are handed to the OS media player instead of
// trying to decode them in a custom surface. The bytes are fetched through
// the same (possibly encrypted) attachment path as a normal download.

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

func (c *Controller) playAttachment(m matrix.Message) {
	if c.session == nil || !playableAttachment(m.Attachment) {
		c.showToast("该消息没有可播放的音视频")
		return
	}
	c.showToast("正在准备播放…")
	go func() {
		data, _, err := c.session.FetchAttachment(c.ctx, m, false)
		if err != nil {
			c.showToast("下载失败：" + err.Error())
			return
		}
		name := filepath.Base(m.Attachment.Filename)
		if name == "" || name == "." || name == string(filepath.Separator) {
			name = "media" + extensionFor(m.Attachment.MimeType)
		}
		// A fresh temp directory keeps playback files out of Downloads and
		// gives the OS player a stable path for the whole session.
		dir, err := os.MkdirTemp("", "matrix-client-play-")
		if err != nil {
			c.showToast("创建临时目录失败：" + err.Error())
			return
		}
		path := filepath.Join(dir, strings.ReplaceAll(name, string(filepath.Separator), "_"))
		if err := os.WriteFile(path, data, 0o600); err != nil {
			c.showToast("写入播放文件失败：" + err.Error())
			return
		}
		openFile(path)
		c.showToast("已交给系统播放器：" + name)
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
