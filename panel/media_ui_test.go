package panel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kasuganosora/ui/render"
	"github.com/kasuganosora/ui/widget"
	"matrix-client/matrix"
)

func TestDiskFileSourceStaysInsideRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden"), []byte("h"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	src := diskFileSource{root: dir}
	entries, err := src.List("/")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || !entries[0].Dir || entries[1].Name != "a.txt" {
		t.Fatalf("unexpected listing: %+v", entries)
	}
	if _, err := src.local("/../etc/passwd"); err == nil {
		t.Error("parent traversal must be rejected")
	}
	if _, err := src.local("//etc/passwd"); err == nil {
		t.Error("absolute-looking virtual path must not escape the root")
	}
	path, err := src.local("/a.txt")
	if err != nil || path != filepath.Join(dir, "a.txt") {
		t.Errorf("local = %q / %v", path, err)
	}
}

func TestDownloadTargetDoesNotClobber(t *testing.T) {
	isolateUserDirs(t)
	first, err := downloadTarget("pic.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(first, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := downloadTarget("pic.png")
	if err != nil {
		t.Fatal(err)
	}
	if second == first || !strings.HasSuffix(second, "pic-1.png") {
		t.Errorf("second target = %q, first = %q", second, first)
	}
}

func TestAttachmentBubbleGeometryAndHit(t *testing.T) {
	e := newHeadlessEnv(1280, 800)
	root, ctl, _ := e.build(t)
	e.frame(root, ctl)
	room := ctl.selected
	att := &matrix.Attachment{
		Kind: "m.image", URI: "mxc://example.org/abc",
		Filename: "photo.png", MimeType: "image/png", Size: 2048,
	}
	ctl.messages[room] = []matrix.Message{
		{ID: "$1", RoomID: room, Sender: "@a:example.org", Body: "看这张图", TS: 1700000000000, Kind: "m.text"},
		{ID: "$2", RoomID: room, Sender: "@a:example.org", Body: "[图片] photo.png",
			TS: 1700000001000, Kind: "m.image", Attachment: att},
	}
	ctl.chatOff = 0
	blocks, total := ctl.conversationBlocks(&painter{cfg: ctl.cfg}, ctl.frame.chatW)
	viewTop, viewH := ctl.conversationViewport()
	y := viewTop + viewH - total
	var media *convBlock
	for i := range blocks {
		if blocks[i].media {
			media = &blocks[i]
			break
		}
		y += blocks[i].h
	}
	if media == nil {
		t.Fatal("no media block in the transcript")
	}
	plain := blocks[0]
	if media.bubbleH <= plain.bubbleH || media.bubbleW < mediaCardW {
		t.Fatalf("media bubble did not reserve space: %+v vs %+v", media, plain)
	}
	// Incoming bubbles start 16px into the chat pane.
	x := ctl.frame.leftW + 16 + media.bubbleW/2
	hit := ctl.hitBubble(x, y+media.bubbleH/2)
	if hit == nil || hit.Attachment == nil || hit.ID != "$2" {
		t.Fatalf("hitBubble = %+v, want the image message", hit)
	}
	if ctl.hitBubble(x, y-1000) != nil {
		t.Error("a point outside the transcript should not hit anything")
	}
}

// This path never reaches the GPU backend, so it needs no off-screen window:
// creating another NSWindow from a test goroutine trips AppKit's main-thread
// assertion under the race detector.
func TestUndecodableThumbnailIsNotRefetched(t *testing.T) {
	ctl := &Controller{
		cfg:          &widget.Config{},
		settings:     DefaultSettings(),
		thumbBytes:   map[string][]byte{},
		thumbLoading: map[string]bool{},
		thumbFailed:  map[string]bool{},
		thumbs:       map[string]render.TextureHandle{},
	}
	att := &matrix.Attachment{Kind: "m.image", URI: "mxc://example.org/abc", MimeType: "image/png"}
	uri := thumbURI(att)
	ctl.thumbBytes[uri] = []byte("not-an-image")
	ctl.thumbLoading[uri] = true
	p := &painter{cfg: ctl.cfg}
	if tex := ctl.thumbnailTexture(p, att); tex != render.InvalidTexture {
		t.Fatal("undecodable bytes should not create a texture")
	}
	if !ctl.thumbFailed[uri] {
		t.Fatal("decode failure was not remembered")
	}
	if tex := ctl.thumbnailTexture(p, att); tex != render.InvalidTexture || ctl.thumbLoading[uri] {
		t.Error("a failed thumbnail must not start another download")
	}
}

func TestVisualAttachmentPicker(t *testing.T) {
	e := newVisualEnv(t, 1280, 800)
	defer e.close()
	root, ctl, _ := e.build(t)
	// A fixture directory keeps the checked-in screenshot free of the
	// machine's real home-directory names.
	fixture := t.TempDir()
	for _, name := range []string{"photos", "docs"} {
		if err := os.Mkdir(filepath.Join(fixture, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(fixture, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctl.fileSrc = diskFileSource{root: fixture}
	ctl.picker.SetSource(ctl.fileSrc)
	e.frame(root, ctl)
	ctl.togglePicker()
	for i := 0; i < 3; i++ {
		e.frame(root, ctl)
	}
	_, img := e.screenshot(t, "telegram_picker")
	scale := int(e.win.DPIScale())
	if scale < 1 {
		scale = 1
	}
	if !ctl.pickerOpen {
		t.Fatal("picker did not open")
	}
	f := pickerFrameBounds(float32(e.width), float32(e.height))
	if ratio := paintedRatio(img, scale, light.modal, int(f.X)+20, int(f.Y)+60,
		int(f.X+f.Width)-20, int(f.Y+f.Height)-20); ratio < 0.03 {
		t.Errorf("file picker looks empty: %.3f", ratio)
	}
	if len(ctl.picker.Entries()) == 0 && ctl.picker.Error() != "" {
		t.Errorf("file picker failed to list: %s", ctl.picker.Error())
	}
	ctl.togglePicker()
	e.frame(root, ctl)
	if ctl.pickerOpen || !ctl.picker.Bounds().IsEmpty() {
		t.Error("picker was not hidden after closing")
	}
}

func TestHumanSize(t *testing.T) {
	for n, want := range map[int64]string{
		0: "未知大小", 512: "512 B", 2048: "2.0 KB", 2 * 1024 * 1024: "2.0 MB",
	} {
		if got := humanSize(n); got != want {
			t.Errorf("humanSize(%d) = %q, want %q", n, got, want)
		}
	}
}
