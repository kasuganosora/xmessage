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
	ctx, id, done := c.beginUpload("/tmp/photo.png")
	c.uploadProgress(id)(50, 100)
	c.bindUploadTxn(id, "txn-photo")
	views := c.uploadSnapshots()
	if len(views) != 1 || views[0].Name != "photo.png" || views[0].Sent != 50 ||
		views[0].Total != 100 || views[0].Txn != "txn-photo" || !c.uploadActive() {
		t.Fatalf("state = %+v", views)
	}
	p := &painter{cfg: c.cfg, buf: &render.CommandBuffer{}}
	c.drawUploadProgress(p, c.overlayBounds(c.width, c.height))
	if !c.cancelUploadTxn("txn-photo") {
		t.Fatal("cancelUploadTxn did not find the job")
	}
	if ctx.Err() == nil {
		t.Fatal("cancelUploadTxn did not cancel the context")
	}
	c.finishUpload(done) // idempotent
	if c.uploadActive() {
		t.Fatal("upload state not cleared")
	}
}

func TestConcurrentUploadsAreIndependent(t *testing.T) {
	c := formController(t)
	ctxA, idA, doneA := c.beginUpload("/tmp/a.png")
	_, idB, doneB := c.beginUpload("/tmp/b.png")
	c.uploadProgress(idA)(10, 100)
	c.uploadProgress(idB)(90, 100)
	c.bindUploadTxn(idA, "txn-a")
	c.bindUploadTxn(idB, "txn-b")
	if c.uploadCount() != 2 {
		t.Fatalf("uploads = %d, want 2", c.uploadCount())
	}
	c.cancelUploadTxn("txn-a")
	if ctxA.Err() == nil {
		t.Fatal("cancelling A did not cancel its context")
	}
	if c.uploadCount() != 1 {
		t.Fatalf("cancelling A removed %d jobs", 2-c.uploadCount())
	}
	views := c.uploadSnapshots()
	if len(views) != 1 || views[0].Sent != 90 || views[0].Txn != "txn-b" {
		t.Fatalf("B progress was clobbered: %+v", views)
	}
	p := &painter{cfg: c.cfg, buf: &render.CommandBuffer{}}
	c.drawUploadProgress(p, c.overlayBounds(c.width, c.height))
	c.finishUpload(doneA)
	c.finishUpload(doneB)
	if c.uploadActive() {
		t.Fatal("upload state not cleared")
	}
}

func TestUploadContextMenuAndPathRow(t *testing.T) {
	c := formController(t)
	ctx, _, done := c.beginUpload("/tmp/a.png")
	defer c.finishUpload(done)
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
