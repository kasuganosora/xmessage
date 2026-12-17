package panel

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	ui "github.com/kasuganosora/ui"
	"github.com/kasuganosora/ui/core"
	"github.com/kasuganosora/ui/font"
	"github.com/kasuganosora/ui/font/atlas"
	"github.com/kasuganosora/ui/font/textrender"
	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/platform"
	"github.com/kasuganosora/ui/render"
	"github.com/kasuganosora/ui/render/capture"
	"github.com/kasuganosora/ui/widget"

	"matrix-client/matrix"
)

// visualNow pins both the demo data clock and the relative-label clock. Every
// timestamp drawn into a golden screenshot is then derived from a fixed
// instant instead of time.Now(), so repeated runs produce identical PNGs.
var visualNow = time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)

// visualEnv is an off-screen window + real Metal/GL backend + real font
// engine. It renders exactly the widget tree the application builds, so the
// screenshots are a layout check rather than a mock of the drawing code.
type visualEnv struct {
	plat         platform.Platform
	win          platform.Window
	backend      render.Backend
	tree         *core.Tree
	cfg          *widget.Config
	buf          *render.CommandBuffer
	textRenderer *textrender.Renderer
	width        int
	height       int
	sdf          bool
}

func newVisualEnv(t *testing.T, width, height int) *visualEnv {
	return newVisualEnvWith(t, width, height, false)
}

// newVisualEnvWith mirrors ui.NewApp's font pipeline, including FontSDF.
func newVisualEnvWith(t *testing.T, width, height int, sdf bool) *visualEnv {
	t.Helper()
	labelNow = func() time.Time { return visualNow }
	plat := ui.NewPlatform()
	if err := plat.Init(); err != nil {
		t.Fatalf("platform init: %v", err)
	}
	win, err := plat.CreateWindow(platform.WindowOptions{
		Title: "Matrix Visual Test", Width: width, Height: height,
		Resizable: false, Visible: false, Decorated: true,
	})
	if err != nil {
		plat.Terminate()
		t.Fatalf("create window: %v", err)
	}
	backend, err := ui.CreateBackend(ui.BackendAuto, win)
	if err != nil {
		win.Destroy()
		plat.Terminate()
		t.Fatalf("backend init: %v", err)
	}
	fw, fh := win.FramebufferSize()
	backend.Resize(fw, fh)
	dpi := win.DPIScale()
	if dpi <= 0 {
		dpi = 1
	}

	var engine font.Engine
	if fe := ui.NewFontEngine(); fe != nil {
		engine = fe
	} else if fe := ui.FallbackFontEngine(); fe != nil {
		engine = fe
	} else {
		engine = ui.NewMockEngine()
	}
	// Match ui.NewApp's font pipeline: the engine rasterizes at physical
	// pixels and textrender converts the atlas bitmap back to logical units.
	// Without both, a 2x framebuffer stretches 1x bitmaps and text looks
	// blurry with chipped strokes instead of vector-crisp.
	engine.SetDPIScale(dpi)
	mgr := font.NewManager(engine)
	fontID, _ := mgr.RegisterFile("Default", font.WeightRegular, font.StyleNormal, ui.DefaultFont())
	if fontID == font.InvalidFontID {
		fontID, _ = mgr.Register("Default", font.WeightRegular, font.StyleNormal, nil)
	}
	var fallbacks []font.ID
	for _, p := range ui.FallbackFonts() {
		if id, err := mgr.RegisterFile("Symbol", font.WeightRegular, font.StyleNormal, p); err == nil && id != font.InvalidFontID {
			fallbacks = append(fallbacks, id)
		}
	}
	glyphAtlas := atlas.New(atlas.Options{
		Width: 1024, Height: 1024, Backend: backend, SDF: sdf,
	})
	tr := textrender.New(textrender.Options{
		Manager: mgr, Atlas: glyphAtlas, DPIScale: dpi, SDF: sdf,
		KeepAlive: plat.ProcessMessages, Backend: backend,
	})
	if err := tr.FormatError(); err != nil {
		t.Fatalf("font format mismatch: %v", err)
	}
	cfg := widget.DefaultConfig()
	cfg.TextRenderer = ui.NewTextDrawer(tr, fontID, engine, fallbacks...)
	cfg.Backend = backend
	return &visualEnv{
		plat: plat, win: win, backend: backend, tree: core.NewTree(), cfg: cfg,
		buf: render.NewCommandBuffer(), textRenderer: tr, width: width, height: height,
		sdf: sdf,
	}
}

func (e *visualEnv) close() {
	labelNow = time.Now
	e.textRenderer.Destroy()
	e.backend.Destroy()
	e.win.Destroy()
	e.plat.Terminate()
}

func (e *visualEnv) frame(root widget.Widget, ctl *Controller) {
	w, h := float32(e.width), float32(e.height)
	e.plat.PollEvents()
	e.tree.SetLayout(e.tree.Root(), core.LayoutResult{Bounds: uimath.NewRect(0, 0, w, h)})
	ctl.Layout(e.tree, root, w, h)
	e.backend.BeginFrame()
	e.textRenderer.BeginFrame()
	e.buf.Reset()
	e.buf.DrawRect(render.RectCmd{Bounds: uimath.NewRect(0, 0, w, h), FillColor: light.page}, 0, 1)
	root.Draw(e.buf)
	_ = e.textRenderer.Upload()
	e.backend.Submit(e.buf)
	e.backend.EndFrame()
}

func (e *visualEnv) screenshot(t *testing.T, name string) (string, *image.RGBA) {
	t.Helper()
	img, err := capture.Screenshot(e.backend)
	if err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	dir := filepath.Join("testdata", "screenshots")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".png")
	if err := capture.SavePNG(img, path); err != nil {
		t.Fatalf("save png: %v", err)
	}
	t.Logf("screenshot: %s (%dx%d)", path, img.Bounds().Dx(), img.Bounds().Dy())
	return path, img
}

func (e *visualEnv) build(t *testing.T) (widget.Widget, *Controller, *matrix.Store) {
	t.Helper()
	store := matrix.NewStore()
	matrix.LoadDemoAt(store, "@me:example.org", visualNow)
	root := widget.NewDiv(e.tree, e.cfg)
	e.tree.AppendChild(e.tree.Root(), root.ElementID())
	ctl := NewFrom(e.tree, e.cfg, root, store, nil, true, nil)
	return root, ctl, store
}

// paintedRatio measures how much of a region deviates from that pane's
// background. Works for both the light and Telegram-night palettes; a blank
// or clipped pane shows up as ~0 here.
func paintedRatio(img *image.RGBA, scale int, bg uimath.Color, x0, y0, x1, y1 int) float32 {
	br, bgc, bb := int(bg.R*255), int(bg.G*255), int(bg.B*255)
	abs := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}
	total, painted := 0, 0
	for y := y0 * scale; y < y1*scale; y++ {
		for x := x0 * scale; x < x1*scale; x++ {
			c := img.RGBAAt(x, y)
			total++
			if abs(int(c.R)-br)+abs(int(c.G)-bgc)+abs(int(c.B)-bb) > 24 {
				painted++
			}
		}
	}
	if total == 0 {
		return 0
	}
	return float32(painted) / float32(total)
}

func TestVisualTelegramThreePaneLayout(t *testing.T) {
	e := newVisualEnv(t, 1280, 800)
	defer e.close()
	root, ctl, _ := e.build(t)
	for i := 0; i < 3; i++ {
		e.frame(root, ctl)
	}
	_, img := e.screenshot(t, "telegram_layout")
	scale := int(e.win.DPIScale())
	if scale < 1 {
		scale = 1
	}
	f := ctl.frame
	if f.rightW <= 0 || f.leftW <= 0 || f.chatW <= 0 {
		t.Fatalf("three panes not laid out: %+v", f)
	}
	if ratio := paintedRatio(img, scale, light.sidebar, 10, 70, 300, 700); ratio < 0.03 {
		t.Errorf("left room list looks empty: %.3f", ratio)
	}
	if ratio := paintedRatio(img, scale, light.chat, int(f.leftW)+20, 80, int(f.leftW+f.chatW)-20, 700); ratio < 0.05 {
		t.Errorf("conversation pane looks empty: %.3f", ratio)
	}
	if ratio := paintedRatio(img, scale, light.detail, int(1280-f.rightW)+10, 20, 1270, 300); ratio < 0.02 {
		t.Errorf("detail pane looks empty: %.3f", ratio)
	}
	if ctl.bubbleCount() == 0 {
		t.Error("no bubbles were laid out")
	}
}

func TestVisualNarrowWindowHidesDetail(t *testing.T) {
	e := newVisualEnv(t, 900, 640)
	defer e.close()
	root, ctl, _ := e.build(t)
	e.frame(root, ctl)
	e.frame(root, ctl)
	e.screenshot(t, "telegram_narrow")
	if ctl.frame.rightW != 0 {
		t.Errorf("detail pane should collapse on a narrow window: %+v", ctl.frame)
	}
	if ctl.frame.chatW < 240 {
		t.Errorf("chat pane too narrow: %+v", ctl.frame)
	}
}

func TestComputeFrameKeepsPanesUsable(t *testing.T) {
	for _, size := range []struct{ w, h float32 }{{1280, 800}, {1024, 700}, {900, 640}, {700, 500}, {520, 400}} {
		f := computeFrame(size.w, size.h, true)
		if f.leftW <= 0 || f.chatW < 200 || f.rightW < 0 || f.searchH <= 0 || f.composerH <= 0 {
			t.Errorf("frame at %.0fx%.0f = %+v", size.w, size.h, f)
		}
		if f.leftW+f.rightW+f.chatW != size.w {
			t.Errorf("panes do not fill width at %.0f: %+v", size.w, f)
		}
	}
	if computeFrame(700, 500, true).rightW != 0 {
		t.Error("detail pane should not open on a small window")
	}
}

// TestVisualSDFAtlasRendersText exercises the SDF branch of the font pipeline
// on a real Metal backend: engine -> SDF bitmap -> atlas decode -> coverage
// shader -> framebuffer. A mismatched format would show up as zero glyphs or
// format mismatches, not just a slightly different looking screenshot.
func TestVisualSDFAtlasRendersText(t *testing.T) {
	e := newVisualEnvWith(t, 1280, 800, true)
	defer e.close()
	if !e.sdf || !e.textRenderer.Atlas().SDF() {
		t.Fatal("visual environment did not enable the SDF atlas")
	}
	root, ctl, _ := e.build(t)
	for i := 0; i < 3; i++ {
		e.frame(root, ctl)
	}
	_, img := e.screenshot(t, "telegram_sdf")
	if n := e.textRenderer.Atlas().FormatMismatches(); n != 0 {
		t.Errorf("SDF atlas rejected %d glyphs for format mismatch", n)
	}
	scale := int(e.win.DPIScale())
	if scale < 1 {
		scale = 1
	}
	f := ctl.frame
	if ratio := paintedRatio(img, scale, light.chat, int(f.leftW)+20, 80, int(f.leftW+f.chatW)-20, 700); ratio < 0.05 {
		t.Errorf("SDF conversation pane looks empty: %.3f", ratio)
	}
	if ctl.bubbleCount() == 0 {
		t.Error("no bubbles were laid out in SDF mode")
	}
}

// TestVisualMainMenuDrawer captures the Telegram-style left drawer that the
// rail's hamburger opens, so the reference design has a golden frame too.
func TestVisualMainMenuDrawer(t *testing.T) {
	e := newVisualEnv(t, 1280, 800)
	defer e.close()
	root, ctl, _ := e.build(t)
	ctl.openOverlay(ovMainMenu, "")
	for i := 0; i < 3; i++ {
		e.frame(root, ctl)
	}
	_, img := e.screenshot(t, "telegram_menu")
	scale := int(e.win.DPIScale())
	if scale < 1 {
		scale = 1
	}
	b := ctl.overlayBounds(ctl.width, ctl.height)
	// Telegram's menu uses thin stroked icons, so the painted area is
	// naturally lower than when the rail glyphs were solid rectangles.
	if ratio := paintedRatio(img, scale, light.modal, 20, 100, int(b.Width)-20, 500); ratio < 0.035 {
		t.Errorf("main menu drawer looks empty: %.3f", ratio)
	}
	// Path strokes must stay inside the drawer: DrawPath once gave them
	// zOrder+1, which made the rail's first icon paint on top of this menu.
	mr, mg, mb := int(light.muted.R*255), int(light.muted.G*255), int(light.muted.B*255)
	distance := func(a, b int) int {
		if a < b {
			return b - a
		}
		return a - b
	}
	for py := 84; py < 112; py++ {
		for px := 20; px < 48; px++ {
			c := img.RGBAAt(px*scale, py*scale)
			if distance(int(c.R), mr)+distance(int(c.G), mg)+distance(int(c.B), mb) < 30 {
				t.Fatalf("rail icon leaked above the menu at (%d,%d)", px, py)
			}
		}
	}
}

func TestVisualSettingsSheet(t *testing.T) {
	e := newVisualEnv(t, 1280, 800)
	defer e.close()
	root, ctl, _ := e.build(t)
	ctl.openOverlay(ovSettings, "设置")
	for i := 0; i < 3; i++ {
		e.frame(root, ctl)
	}
	_, img := e.screenshot(t, "telegram_settings")
	scale := int(e.win.DPIScale())
	if scale < 1 {
		scale = 1
	}
	b := ctl.overlayBounds(ctl.width, ctl.height)
	if ratio := paintedRatio(img, scale, light.modal, int(b.X)+20, int(b.Y)+60,
		int(b.X+b.Width)-20, int(b.Y+b.Height)-60); ratio < 0.05 {
		t.Errorf("settings sheet looks empty: %.3f", ratio)
	}
}

func TestVisualInfoPanel(t *testing.T) {
	e := newVisualEnv(t, 1280, 800)
	defer e.close()
	root, ctl, _ := e.build(t)
	ctl.openOverlay(ovInfo, "")
	for i := 0; i < 3; i++ {
		e.frame(root, ctl)
	}
	_, img := e.screenshot(t, "telegram_info")
	scale := int(e.win.DPIScale())
	if scale < 1 {
		scale = 1
	}
	b := ctl.overlayBounds(ctl.width, ctl.height)
	if ratio := paintedRatio(img, scale, light.modal, int(b.X)+20, int(b.Y)+100,
		int(b.X+b.Width)-20, int(b.Y+b.Height)-40); ratio < 0.05 {
		t.Errorf("info panel looks empty: %.3f", ratio)
	}
}

// Night Mode is a real toggle: switching back to the light palette must
// re-theme both the custom surfaces and the native Input/Button widgets.
func TestVisualLightThemeRestoresPalette(t *testing.T) {
	e := newVisualEnv(t, 1280, 800)
	defer e.close()
	root, ctl, _ := e.build(t)
	defer ctl.ApplySettings(DefaultSettings())
	ctl.ApplySettings(Settings{Theme: "light", TextScale: 1})
	if light != lightPalette {
		t.Fatal("light palette was not selected")
	}
	for i := 0; i < 3; i++ {
		e.frame(root, ctl)
	}
	_, img := e.screenshot(t, "telegram_light")
	scale := int(e.win.DPIScale())
	if scale < 1 {
		scale = 1
	}
	if ratio := paintedRatio(img, scale, light.chat, int(ctl.frame.leftW)+20, 80,
		int(ctl.frame.leftW+ctl.frame.chatW)-20, 700); ratio < 0.05 {
		t.Errorf("light conversation pane looks empty: %.3f", ratio)
	}
	if ctl.cfg.BgColor != light.input {
		t.Errorf("native widget background was not re-themed: %+v", ctl.cfg.BgColor)
	}
}
