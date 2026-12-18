package panel

import (
	"testing"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render"
	"github.com/kasuganosora/ui/render/capture"
)

// TestVisualRoundedBackdropBlur renders a bounded, rounded BlurCmd through the
// real Metal backend. The scrim must be clipped by the SDF: the centre of the
// region darkens, while the square corner outside the radius keeps the
// original backdrop. A source-level marker test cannot prove the mask works.
func TestVisualRoundedBackdropBlur(t *testing.T) {
	e := newVisualEnv(t, 400, 300)
	defer e.close()
	bg := uimath.ColorHex("#4CC38A")
	const (
		x, y, w, h = float32(40), float32(40), float32(320), float32(220)
		radius     = float32(40)
	)
	e.plat.PollEvents()
	e.backend.BeginFrame()
	buf := render.NewCommandBuffer()
	buf.DrawRect(render.RectCmd{
		Bounds:    uimath.NewRect(0, 0, 400, 300),
		FillColor: bg,
	}, 0, 1)
	buf.DrawBlur(render.BlurCmd{
		Bounds:  uimath.NewRect(x, y, w, h),
		Radius:  12,
		Tint:    uimath.RGBA(0, 0, 0, 0.55),
		Corners: uimath.CornersAll(radius),
	}, 0, 1)
	e.backend.Submit(buf)
	e.backend.EndFrame()
	img, err := capture.Screenshot(e.backend)
	if err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	scale := int(e.win.DPIScale())
	if scale < 1 {
		scale = 1
	}
	brightness := func(px, py int) int {
		c := img.RGBAAt(px*scale, py*scale)
		return int(c.R) + int(c.G) + int(c.B)
	}
	outside := brightness(44, 44) // inside bounds, outside the 40px arc
	centre := brightness(200, 150)
	wantBG := int(bg.R*255) + int(bg.G*255) + int(bg.B*255)
	distance := func(a, b int) int {
		if a < b {
			return b - a
		}
		return a - b
	}
	if distance(outside, wantBG) > 30 {
		t.Errorf("rounded corner was scrimmed: corner brightness = %d, want backdrop %d", outside, wantBG)
	}
	if centre >= wantBG-60 {
		t.Errorf("blur centre looks unscrimmed: centre = %d, backdrop = %d", centre, wantBG)
	}
	// The straight edge between two corners must still be covered.
	if edge := brightness(200, 44); distance(edge, wantBG) < 30 {
		t.Errorf("straight top edge was clipped away by the rounded mask: %d", edge)
	}
	_, _ = e.screenshot(t, "telegram_rounded_blur")
}
