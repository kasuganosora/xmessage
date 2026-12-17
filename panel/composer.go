package panel

import uimath "github.com/kasuganosora/ui/math"

// Telegram Desktop's composer is a single rounded field with a paperclip on
// the left and emoji / mic (or a blue send button when text is present) on
// the right. The native Input draws the rounded field; this surface draws
// the surrounding bar and the icons, and ghost Buttons supply hit targets.

const composerIconW = 36

func (c *Controller) composerInputRect() (float32, float32) {
	f := c.frame
	x := f.leftW + 52
	w := f.chatW - 52 - 2*composerIconW - 16
	if w < 120 {
		w = 120
	}
	return x, w
}

// composerIconRect: 0 = paperclip (left of the field), 2 = emoji,
// 3 = mic / send. Index 1 is unused so the right pair can be spaced.
func (c *Controller) composerIconRect(i int) uimath.Rect {
	f := c.frame
	y := f.chatTop + f.chatH + 9
	h := f.composerH - 18
	switch i {
	case 0:
		return uimath.NewRect(f.leftW+10, y, composerIconW, h)
	case 2:
		return uimath.NewRect(f.leftW+f.chatW-2*composerIconW-12, y, composerIconW, h)
	default:
		return uimath.NewRect(f.leftW+f.chatW-composerIconW-8, y, composerIconW, h)
	}
}

func (c *Controller) drawComposerBar(p *painter, b uimath.Rect) {
	p.rect(b, light.composer, 0, zBack)
	// A subtle top hairline separates the composer from the transcript.
	p.rect(uimath.NewRect(b.X, b.Y, b.Width, 1), light.line, 0, zFill)
	clip := c.composerIconRect(0)
	drawComposerIcon(p, "clip", clip.X+composerIconW/2-12, clip.Y+(clip.Height-24)/2, light.secondary, light.input)
	emoji := c.composerIconRect(2)
	drawComposerIcon(p, "emoji", emoji.X+composerIconW/2-12, emoji.Y+(emoji.Height-24)/2, light.secondary, light.input)
	action := c.composerIconRect(3)
	if c.compose != nil && c.compose.Value() != "" {
		drawComposerIcon(p, "send", action.X+composerIconW/2-12, action.Y+(action.Height-24)/2, light.accent, light.composer)
	} else {
		drawComposerIcon(p, "mic", action.X+composerIconW/2-12, action.Y+(action.Height-24)/2, light.secondary, light.input)
	}
}

// drawComposerIcon draws 24x24 stroked glyphs through the ui library's path
// command. The send action keeps its filled accent disc with a white plane.
func drawComposerIcon(p *painter, kind string, x, y float32, fg, bg uimath.Color) {
	_ = bg
	if kind == "send" {
		p.rect(uimath.NewRect(x, y, 24, 24), fg, 12, zFill)
		drawLinearIcon(p, "send", x+4, y+4, 16, light.accentText)
		return
	}
	drawLinearIcon(p, kind, x, y, 24, fg)
}
