package panel

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

// This test exercises the two paths the demo data never covers on a real
// render backend: an mxc:// room avatar (decode -> texture -> circular mask)
// and a sent m.image message (bubble thumbnail card + full-size viewer).

const (
	avatarURI = "mxc://example.org/team-avatar"
	photoURI  = "mxc://example.org/photo"
)

func fixturePNG(t *testing.T, w, h int, paint func(x, y int) color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, paint(x, y))
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// avatarFixture is a solid orange disc-ish square: the centre must show up
// as orange once the texture is drawn, and the corners must be clipped by
// CornersAll(size/2) back to the pane background.
func avatarFixture(t *testing.T) []byte {
	return fixturePNG(t, 96, 96, func(x, y int) color.RGBA {
		return color.RGBA{R: 0xFF, G: 0x9E, B: 0x4A, A: 0xFF}
	})
}

func photoFixture(t *testing.T) []byte {
	return fixturePNG(t, 240, 160, func(x, y int) color.RGBA {
		return color.RGBA{
			R: uint8(30 + x/2), G: uint8(90 + y/3), B: uint8(150 + x/5), A: 0xFF,
		}
	})
}

func mediaSyncFixture(self string) matrix.SyncResponse {
	var resp matrix.SyncResponse
	resp.NextBatch = "media-sync-1"
	resp.Rooms.Join = map[string]matrix.JoinedRoom{}
	var jr matrix.JoinedRoom
	sk := ""
	jr.State.Events = []matrix.Event{
		{Type: "m.room.name", StateKey: &sk, Content: map[string]any{"name": "素材共享"}},
		{Type: "m.room.avatar", StateKey: &sk, Content: map[string]any{"url": avatarURI}},
	}
	jr.Timeline.Events = []matrix.Event{
		{Type: "m.room.message", EventID: "$media-text", Sender: "@lin:example.org",
			OriginServerTS: visualNow.Add(-2 * time.Minute).UnixMilli(),
			Content:        map[string]any{"msgtype": "m.text", "body": "把刚拍的图发你了"},
		},
		{Type: "m.room.message", EventID: "$media-image", Sender: self,
			OriginServerTS: visualNow.Add(-1 * time.Minute).UnixMilli(),
			Content: map[string]any{
				"msgtype": "m.image", "body": "photo.png", "filename": "photo.png",
				"url":  photoURI,
				"info": map[string]any{"mimetype": "image/png", "w": 240, "h": 160, "size": 4096},
			},
		},
	}
	resp.Rooms.Join["!media:example.org"] = jr
	return resp
}

func pixelRGBA(img *image.RGBA, x, y int) color.RGBA {
	c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
	return color.RGBA{R: c.R, G: c.G, B: c.B, A: c.A}
}

func near(a, b color.RGBA, tol int) bool {
	d := func(x, y uint8) int {
		v := int(x) - int(y)
		if v < 0 {
			return -v
		}
		return v
	}
	return d(a.R, b.R)+d(a.G, b.G)+d(a.B, b.B) <= tol
}

func TestVisualMxcAvatarAndSentImage(t *testing.T) {
	e := newVisualEnv(t, 1280, 800)
	defer e.close()
	root, ctl, store := e.build(t)
	sync := mediaSyncFixture("@me:example.org")
	store.ApplySync(&sync)
	ctl.refresh()
	ctl.selectRoom("!media:example.org")
	// Preload the exact keys textureForURI looks up. No network is involved:
	// the frames below still go through image.Decode -> CreateTexture ->
	// UpdateTexture -> DrawImage with a real Metal backend.
	ctl.thumbBytes["avatar:"+avatarURI] = avatarFixture(t)
	ctl.thumbBytes[photoURI] = photoFixture(t)
	ctl.thumbBytes["full:"+photoURI] = photoFixture(t)
	for i := 0; i < 3; i++ {
		e.frame(root, ctl)
	}
	if ctl.thumbs["avatar:"+avatarURI] == render.InvalidTexture {
		t.Fatal("room avatar texture was never created")
	}
	if ctl.thumbs[photoURI] == render.InvalidTexture {
		t.Fatal("sent image thumbnail texture was never created")
	}
	_, img := e.screenshot(t, "telegram_avatar_image")
	scale := int(e.win.DPIScale())
	if scale < 1 {
		scale = 1
	}
	// The 96px detail-pane avatar is centred at (width-rightW/2, 28+48).
	cx := int((ctl.width - ctl.frame.rightW/2) * float32(scale))
	cy := int(76 * scale)
	got := pixelRGBA(img, cx, cy)
	want := color.RGBA{R: 0xFF, G: 0x9E, B: 0x4A, A: 0xFF}
	if !near(got, want, 24) {
		t.Errorf("detail avatar centre = %+v, want the decoded orange texture %+v", got, want)
	}
	// Outside the circle the alpha mask must reveal the pane background.
	corner := pixelRGBA(img, cx-46*scale, cy-46*scale)
	bg := color.RGBA{R: uint8(light.detail.R * 255), G: uint8(light.detail.G * 255),
		B: uint8(light.detail.B * 255), A: 255}
	if !near(corner, bg, 24) {
		t.Errorf("avatar corner = %+v, want masked background %+v", corner, bg)
	}
	// The removed per-row divider must not come back as a visible hairline.
	divider := pixelRGBA(img, 200*scale, 128*scale)
	listBG := color.RGBA{R: uint8(light.sidebar.R * 255), G: uint8(light.sidebar.G * 255),
		B: uint8(light.sidebar.B * 255), A: 255}
	if !near(divider, listBG, 16) {
		t.Errorf("room row divider is still visible: %+v, want %+v", divider, listBG)
	}
	// The bubble's media card must contain the photo, not a blank card.
	if ratio := paintedRatio(img, scale, light.chat,
		int(ctl.frame.leftW)+40, 400, int(ctl.frame.leftW+ctl.frame.chatW)-40, 700); ratio < 0.05 {
		t.Errorf("conversation with the sent image looks empty: %.3f", ratio)
	}

	// Clicking the sent image opens the full-size viewer on the same texture
	// pipeline (key "full:"+URI), so both halves of "发送图片的效果" are covered.
	msg := matrix.Message{}
	for _, m := range ctl.messages[ctl.selected] {
		if m.Attachment != nil && m.Attachment.URI == photoURI {
			msg = m
		}
	}
	if msg.ID == "" {
		t.Fatal("sent image message did not reach the transcript")
	}
	ctl.openViewer(msg)
	for i := 0; i < 3; i++ {
		e.frame(root, ctl)
	}
	b := ctl.overlayBounds(ctl.width, ctl.height)
	_, viewer := e.screenshot(t, "telegram_image_viewer")
	if ratio := paintedRatio(viewer, scale, light.viewer,
		int(b.X)+30, int(b.Y)+70, int(b.X+b.Width)-30, int(b.Y+b.Height)-80); ratio < 0.05 {
		t.Errorf("image viewer looks empty: %.3f", ratio)
	}
	if ctl.viewerTex == render.InvalidTexture {
		t.Error("full-size image texture was never created")
	}
}

// TestImageCommandsAlwaysSetTint is the source-level guard for the bug this
// visual test found: the Metal backend multiplies texture alpha by Tint.A, so
// an ImageCmd without an explicit white tint is invisible there (the GL
// backend silently substitutes white, which hid it for a long time).
func TestImageCommandsAlwaysSetTint(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	count := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			sel, ok := lit.Type.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "ImageCmd" {
				return true
			}
			count++
			for _, elt := range lit.Elts {
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					if id, ok := kv.Key.(*ast.Ident); ok && id.Name == "Tint" {
						return true
					}
				}
			}
			t.Errorf("%s: ImageCmd without Tint", fset.Position(lit.Pos()))
			return true
		})
	}
	if count == 0 {
		t.Fatal("no ImageCmd literals found")
	}
}
