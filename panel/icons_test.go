package panel

import (
	"testing"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render"
)

// Every icon in the reference design is a stroked vector glyph. Guard that
// the ui library's CmdTriangles path stroker is actually used, so a future
// change cannot fall back to stacked axis-aligned rectangles.
func TestLinearIconsUseRealPathGeometry(t *testing.T) {
	kinds := []string{
		"chats", "search", "rooms", "accounts", "settings", "panel", "more",
		"clip", "emoji", "mic", "send", "speakerOff", "crypto", "folder",
		"mute", "manage", "video", "moreTile", "photos", "file", "links",
		"members", "add", "pins", "moon", "chatsFilled",
	}
	for _, kind := range kinds {
		buf := &render.CommandBuffer{}
		p := &painter{buf: buf}
		drawLinearIcon(p, kind, 10, 20, 24, uimath.ColorWhite)
		var triangles, vertices, rects int
		for _, cmd := range buf.Commands() {
			if cmd.Type == render.CmdTriangles && cmd.Triangles != nil {
				triangles++
				vertices += len(cmd.Triangles.Vertices)
			}
			if cmd.Type == render.CmdRect {
				rects++
			}
			if cmd.ZOrder != 0 {
				t.Errorf("%s icon emitted z=%d; path strokes must not float above overlays", kind, cmd.ZOrder)
			}
		}
		// Dots and the selected rail bubble are legitimately filled shapes;
		// every other kind must be drawn with stroked path triangles.
		switch kind {
		case "more", "moreTile":
			if rects != 3 {
				t.Errorf("%s icon needs three dots, got %d rects", kind, rects)
			}
		case "chatsFilled":
			if triangles < 1 || vertices < 3 {
				t.Errorf("%s icon needs a real bubble tail triangle", kind)
			}
		default:
			if triangles < 2 || vertices < 12 {
				t.Errorf("%s icon used %d triangle commands / %d vertices; expected real stroked geometry",
					kind, triangles, vertices)
			}
		}
	}
}

// The composer's send button combines a filled disc with a white plane, and
// the whole frame must stay at the same z-order as the rest of the surface.
func TestComposerIconsKeepEmissionOrder(t *testing.T) {
	for _, kind := range []string{"clip", "emoji", "mic", "send"} {
		buf := &render.CommandBuffer{}
		p := &painter{buf: buf}
		drawComposerIcon(p, kind, 0, 0, light.accent, light.composer)
		if len(buf.Commands()) == 0 {
			t.Fatalf("%s composer icon emitted nothing", kind)
		}
		for _, cmd := range buf.Commands() {
			if cmd.ZOrder != 0 {
				t.Errorf("%s composer icon emitted z=%d", kind, cmd.ZOrder)
			}
		}
	}
}
