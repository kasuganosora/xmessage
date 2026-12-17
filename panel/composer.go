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

// drawComposerIcon draws 24x24 glyphs from primitives, so the icons do not
// depend on an emoji-capable font or an icon atlas.
func drawComposerIcon(p *painter, kind string, x, y float32, fg, bg uimath.Color) {
	switch kind {
	case "clip":
		p.rect(uimath.NewRect(x+7, y+2, 10, 18), fg, 5, zFill)
		p.rect(uimath.NewRect(x+9, y+4, 6, 14), bg, 3, zFill)
		p.rect(uimath.NewRect(x+3, y+14, 18, 3), fg, 1.5, zFill)
		p.rect(uimath.NewRect(x+3, y+19, 8, 3), fg, 1.5, zFill)
	case "emoji":
		p.rect(uimath.NewRect(x+1, y+1, 22, 22), fg, 11, zFill)
		p.rect(uimath.NewRect(x+4, y+4, 16, 16), bg, 8, zFill)
		p.rect(uimath.NewRect(x+8, y+9, 3, 3), fg, 1.5, zFill)
		p.rect(uimath.NewRect(x+14, y+9, 3, 3), fg, 1.5, zFill)
		p.rect(uimath.NewRect(x+8, y+15, 9, 2), fg, 1, zFill)
	case "mic":
		p.rect(uimath.NewRect(x+9, y+2, 7, 13), fg, 3.5, zFill)
		p.rect(uimath.NewRect(x+5, y+12, 15, 8), fg, 7, zFill)
		p.rect(uimath.NewRect(x+11, y+20, 3, 3), fg, 1.5, zFill)
	case "send":
		p.rect(uimath.NewRect(x, y, 24, 24), fg, 12, zFill)
		// White paper-plane chevron, built from two short bars.
		p.rect(uimath.NewRect(x+7, y+11, 11, 2.5), light.accentText, 1, zFill)
		p.rect(uimath.NewRect(x+13, y+7, 2.5, 10), light.accentText, 1, zFill)
	}
}
