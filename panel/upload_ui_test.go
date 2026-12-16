package panel

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

func TestNormalizeFilePath(t *testing.T) {
	cases := map[string]string{
		`  "/tmp/my file.txt" `: "/tmp/my file.txt",
		"file:///tmp/a.png":     "/tmp/a.png",
		`/tmp/my\ file.txt`:     "/tmp/my file.txt",
	}
	for in, want := range cases {
		if got := normalizeFilePath(in); got != want {
			t.Fatalf("normalize %q = %q, want %q", in, got, want)
		}
	}
}

func TestUploadStateLifecycle(t *testing.T) {
	c := formController(t)
	if c.uploadActive() {
		t.Fatal("upload should start inactive")
	}
	ctx, cancel := c.beginUpload("/tmp/photo.png")
	c.updateUpload(50, 100)
	name, sent, total := c.uploadSnapshot()
	if name != "photo.png" || sent != 50 || total != 100 || !c.uploadActive() {
		t.Fatalf("state = %q %d/%d", name, sent, total)
	}
	p := &painter{cfg: c.cfg, buf: &render.CommandBuffer{}}
	c.drawUploadProgress(p, c.overlayBounds(c.width, c.height))
	c.cancelUpload()
	if ctx.Err() == nil {
		t.Fatal("cancelUpload did not cancel the context")
	}
	c.finishUpload(cancel)
	if c.uploadActive() {
		t.Fatal("upload state not cleared")
	}
}

func TestUploadContextMenuAndPathRow(t *testing.T) {
	c := formController(t)
	ctx, cancel := c.beginUpload("/tmp/a.png")
	defer c.finishUpload(cancel)
	_ = ctx
	c.openContextMenu(matrix.Message{ID: "local:1", Pending: true,
		Attachment: &matrix.Attachment{Kind: "m.image"}}, 100, 100)
	found := false
	for _, row := range c.ovRows {
		if row.Key == "msg:cancelupload" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no cancel row: %+v", c.ovRows)
	}
	found = false
	for _, row := range c.rowsFor(ovRooms) {
		if row.Key == "room:sendpath" {
			found = true
		}
	}
	if !found {
		t.Fatal("room tools have no paste/drop path entry")
	}
}

func TestSendPathRejectsMissingFile(t *testing.T) {
	c := formController(t)
	missing := filepath.Join(t.TempDir(), "missing.bin")
	c.sendPath(missing)
	if c.toastText() == "" {
		t.Fatal("missing path must surface a toast")
	}
	if _, err := os.Stat(missing); err == nil {
		t.Fatal("test fixture should not exist")
	}
	var _ context.Context
}
