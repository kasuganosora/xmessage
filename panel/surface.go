package panel

import (
	"github.com/kasuganosora/ui/core"
	"github.com/kasuganosora/ui/event"
	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render"
	"github.com/kasuganosora/ui/widget"
)

// surface is a custom widget built on the ui library's Base/Tree/Config.
// It draws Telegram-specific material (rounded avatars, bubbles, unread
// pills and date chips) through the same render.CommandBuffer and
// TextRenderer every built-in widget uses, so font metrics, clipping and
// z-order stay identical to the rest of the library.
type surface struct {
	widget.Base
	paint func(*painter, uimath.Rect)
}

func newSurface(tree *core.Tree, cfg *widget.Config, paint func(*painter, uimath.Rect)) *surface {
	s := &surface{Base: widget.NewBase(tree, core.TypeCustom, cfg), paint: paint}
	tree.SetFocusable(s.ElementID(), true)
	return s
}

func (s *surface) Draw(buf *render.CommandBuffer) {
	b := s.Bounds()
	if b.IsEmpty() || s.paint == nil {
		return
	}
	s.paint(&painter{buf: buf, cfg: s.Config()}, b)
}

// onMouse wires a handler with window-space coordinates; custom surfaces
// position their rows in absolute window coordinates via SetLayout.
func (s *surface) onMouse(t event.Type, fn func(x, y float32)) {
	s.On(t, func(ev *event.Event) {
		if ev.Phase != event.PhaseTarget && ev.Phase != event.PhaseBubble {
			return
		}
		fn(ev.GlobalX, ev.GlobalY)
	})
}

type painter struct {
	buf *render.CommandBuffer
	cfg *widget.Config
}

// Every command stays at the library's default z=0. Backends stable-sort
// the whole frame by ZOrder, so raising our fills above zero would paint
// over the placeholder glyphs of the Input widgets (which draw at z=0).
// Emission order inside one surface already guarantees fill before glyph.
const (
	zBack int32 = 0
	zFill int32 = 0
	zText int32 = 0
)

func (p *painter) rect(r uimath.Rect, color uimath.Color, radius float32, z int32) {
	if r.IsEmpty() || color.IsTransparent() {
		return
	}
	p.buf.DrawRect(render.RectCmd{
		Bounds: r, FillColor: color, Corners: uimath.CornersAll(radius),
	}, z, 1)
}

// triangle draws real geometry through the library's CmdTriangles command.
// It is used for Telegram's curved bubble tails, which a rounded rect cannot
// express.
func (p *painter) triangle(a, b, c uimath.Vec2, color uimath.Color, z int32) {
	if color.IsTransparent() {
		return
	}
	p.buf.DrawTriangles([]render.TriangleVertex{
		{X: a.X, Y: a.Y, R: color.R, G: color.G, B: color.B, A: color.A},
		{X: b.X, Y: b.Y, R: color.R, G: color.G, B: color.B, A: color.A},
		{X: c.X, Y: c.Y, R: color.R, G: color.G, B: color.B, A: color.A},
	}, z, 1)
}

// polyline strokes an arbitrary polyline as rotated quads. Unlike the old
// axis-aligned rect fallback, diagonal segments keep their true direction.
func (p *painter) polyline(pts []uimath.Vec2, width float32, color uimath.Color, z int32) {
	if len(pts) < 2 || width <= 0 || color.IsTransparent() {
		return
	}
	path := render.NewPath()
	path.MoveTo(pts[0].X, pts[0].Y)
	for _, pt := range pts[1:] {
		path.LineTo(pt.X, pt.Y)
	}
	p.buf.DrawPath(path, color, width, uimath.Color{}, z, 1)
}

// polygon fills a closed path with the library's ear-clipping triangulator.
// Telegram's selected rail glyphs and paper-plane icon are solid shapes,
// which a stroked polyline cannot express.
func (p *painter) polygon(pts []uimath.Vec2, color uimath.Color, z int32) {
	if len(pts) < 3 || color.IsTransparent() {
		return
	}
	path := render.NewPath()
	path.MoveTo(pts[0].X, pts[0].Y)
	for _, pt := range pts[1:] {
		path.LineTo(pt.X, pt.Y)
	}
	path.Close()
	p.buf.DrawPath(path, uimath.Color{}, 0, color, z, 1)
}

func (p *painter) border(r uimath.Rect, color uimath.Color, width, radius float32, z int32) {
	p.buf.DrawRect(render.RectCmd{
		Bounds: r, BorderColor: color, BorderWidth: width, Corners: uimath.CornersAll(radius),
	}, z, 1)
}

// text draws real glyphs with the host's TextRenderer. The fallback branch
// keeps headless tests without a font engine from rendering an empty screen.
func (p *painter) text(s string, x, y, size, maxW float32, color uimath.Color, z int32) {
	if s == "" {
		return
	}
	if tr := p.cfg.TextRenderer; tr != nil {
		if zd, ok := tr.(widget.ZTextDrawer); ok {
			zd.DrawTextZ(p.buf, s, x, y, size, maxW, color, 1, z)
		} else {
			tr.DrawText(p.buf, s, x, y, size, maxW, color, 1)
		}
		return
	}
	p.rect(uimath.NewRect(x, y+2, float32(len([]rune(s)))*size*0.55, size), color, 1, z)
}

func (p *painter) measure(s string, size float32) float32 {
	if p.cfg.TextRenderer != nil {
		return p.cfg.TextRenderer.MeasureText(s, size)
	}
	return float32(len([]rune(s))) * size * 0.6
}

func (p *painter) lineHeight(size float32) float32 {
	if p.cfg.TextRenderer != nil {
		if h := p.cfg.TextRenderer.LineHeight(size); h > 0 {
			return h
		}
	}
	return size * 1.3
}

// truncate shortens a string to fit maxW, appending an ellipsis. Telegram
// list rows show one line per field, so this is called on every visible row.
func (p *painter) truncate(s string, size, maxW float32) string {
	if maxW <= 0 || p.measure(s, size) <= maxW {
		return s
	}
	dots := "…"
	avail := maxW - p.measure(dots, size)
	if avail <= 0 {
		return dots
	}
	r := []rune(s)
	lo, hi := 0, len(r)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if p.measure(string(r[:mid]), size) <= avail {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(r[:lo]) + dots
}

// wrap breaks text into visual lines for a bubble, honouring explicit newlines.
func (p *painter) wrap(s string, size, maxW float32) []string {
	if maxW <= 0 {
		return []string{s}
	}
	var out []string
	for _, para := range splitNewlines(s) {
		if para == "" {
			out = append(out, "")
			continue
		}
		r := []rune(para)
		for i := 0; i < len(r); {
			j := i + 1
			for j < len(r) && p.measure(string(r[i:j+1]), size) <= maxW {
				j++
			}
			out = append(out, string(r[i:j]))
			i = j
		}
	}
	return out
}

func splitNewlines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

func (p *painter) clip(r uimath.Rect) { p.buf.PushClip(r) }
func (p *painter) unclip()            { p.buf.PopClip() }

// circle draws a round avatar with centered initials.
func (p *painter) circle(x, y, size float32, color uimath.Color, initials string, fontSize float32) {
	p.rect(uimath.NewRect(x, y, size, size), color, size/2, zFill)
	if initials == "" {
		return
	}
	w := p.measure(initials, fontSize)
	lh := p.lineHeight(fontSize)
	p.text(initials, x+(size-w)/2, y+(size-lh)/2, fontSize, 0, light.accentText, zText)
}
