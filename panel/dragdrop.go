package panel

import "os"

// OS-level file drops are delivered on the platform's event thread, so the
// only thing this file does is normalize the paths and hop onto the UI task
// queue. The platform-specific bridge is in drop_darwin.go / drop_other.go.

// maxDroppedFiles bounds a single Finder selection so dropping a whole folder
// cannot start an unbounded chain of uploads.
const maxDroppedFiles = 8

// InstallDropTarget registers the host window as a file drop destination.
// It is a no-op on platforms without a bridge; failure is reported to the
// caller (main), which falls back to the file picker / clipboard path.
func (c *Controller) InstallDropTarget() error {
	return installWindowDropTarget(c.HandleDroppedFiles)
}

// normalizeDroppedPaths keeps only readable, distinct regular files. Finder
// sends absolute paths; file:// URLs and quoted paths are also accepted so
// other platforms can feed the same handler.
func normalizeDroppedPaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		p := normalizeFilePath(raw)
		if p == "" || seen[p] {
			continue
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || !st.Mode().IsRegular() {
			continue
		}
		seen[p] = true
		out = append(out, p)
		if len(out) >= maxDroppedFiles {
			break
		}
	}
	return out
}

// HandleDroppedFiles is safe to call from a non-Go / platform callback thread.
func (c *Controller) HandleDroppedFiles(paths []string) {
	files := normalizeDroppedPaths(paths)
	if len(files) == 0 {
		return
	}
	c.postUI(func() { c.enqueueDropFiles(files) })
}

func (c *Controller) enqueueDropFiles(files []string) {
	c.dropMu.Lock()
	c.dropQueue = append(c.dropQueue, files...)
	c.dropMu.Unlock()
	c.showToast("拖入 " + itoa(len(files)) + " 个文件，开始上传")
	c.pumpDropFiles()
}

// pumpDropFiles keeps the upload slots filled without exceeding the
// concurrency cap. Uploads are independent jobs now, so a finished one frees
// a slot instead of cancelling its neighbours.
func (c *Controller) pumpDropFiles() {
	for {
		c.dropMu.Lock()
		if len(c.dropQueue) == 0 || c.dropBusy >= maxConcurrentUploads {
			c.dropMu.Unlock()
			return
		}
		next := c.dropQueue[0]
		c.dropQueue = c.dropQueue[1:]
		c.dropBusy++
		c.dropMu.Unlock()
		c.reserveDropUpload()
		if !c.sendPath(next) {
			c.uploadMu.Lock()
			c.nextDropJob = false
			c.uploadMu.Unlock()
			c.dropDone()
		}
	}
}

func (c *Controller) dropDone() {
	c.dropMu.Lock()
	wasBusy := c.dropBusy > 0
	if wasBusy {
		c.dropBusy--
	}
	c.dropMu.Unlock()
	if wasBusy {
		c.postUI(c.pumpDropFiles)
	}
}

// DropHint is shown when a drop target cannot be installed.
func DropHint() string {
	return "窗口拖放不可用，可用文件选择器或粘贴路径发送附件"
}
