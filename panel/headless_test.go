package panel

import (
	"testing"

	"github.com/kasuganosora/ui/core"
	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/widget"

	"matrix-client/matrix"
)

// headlessEnv builds the exact widget tree the application uses, but without
// a native window, backend or font engine. State/geometry tests only need the
// layout pass; creating an NSWindow off the main thread makes -race abort on
// macOS. The painter has a headless text-measure fallback for this config.
type headlessEnv struct {
	tree   *core.Tree
	cfg    *widget.Config
	width  int
	height int
}

func newHeadlessEnv(width, height int) *headlessEnv {
	return &headlessEnv{tree: core.NewTree(), cfg: widget.DefaultConfig(), width: width, height: height}
}

func (e *headlessEnv) frame(root widget.Widget, ctl *Controller) {
	w, h := float32(e.width), float32(e.height)
	e.tree.SetLayout(e.tree.Root(), core.LayoutResult{Bounds: uimath.NewRect(0, 0, w, h)})
	ctl.Layout(e.tree, root, w, h)
}

func (e *headlessEnv) build(t *testing.T) (widget.Widget, *Controller, *matrix.Store) {
	t.Helper()
	store := matrix.NewStore()
	matrix.LoadDemoAt(store, "@me:example.org", visualNow)
	root := widget.NewDiv(e.tree, e.cfg)
	e.tree.AppendChild(e.tree.Root(), root.ElementID())
	ctl := NewFrom(e.tree, e.cfg, root, store, nil, true, nil)
	return root, ctl, store
}
