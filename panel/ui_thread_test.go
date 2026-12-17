package panel

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// core.Tree.MarkDirty is lock-free and the GoUI widget tree is retained-mode:
// it may only be touched from the Layout thread. Worker goroutines must publish
// results through postUI (or one of the *Async helpers that wrap it).
//
// These two sets are the UI-thread-only surface of Controller. Session, Store
// and the mutex-protected state (hist, presence, thread, player, ...) are
// deliberately absent: those are safe to use from workers.
var uiThreadOnlyMethods = map[string]bool{
	"showToast": true, "setOverlayRows": true, "openList": true,
	"closeOverlay": true, "refresh": true, "markDirty": true,
	"openOverlay": true, "place": true, "placeOverlay": true,
	"placePicker": true, "placeDirectoryInput": true, "placeLogin": true,
	"settingsRows": true, "govUserID": true, "SelectedRoom": true,
	"selectRoom": true, "activateRow": true, "searchRows": true,
}

// setThreadMessages / setLoginState are deliberately not in the list above:
// they only write mutex-protected state and queue their own markDirty.

var uiThreadOnlyFields = map[string]bool{
	"tree": true, "modalInput": true, "ovInput": true,
	"loginPass": true, "loginToken": true, "loginUser": true, "loginServer": true,
	"selected": true, "ovRows": true, "ovKind": true, "ovPage": true, "ovTitle": true,
	"anchorID": true, "status": true, "toast": true, "toastAt": true,
	"messages": true, "rooms": true, "dirFilter": true, "spaceGraph": true,
	"srvSearch": true, "pushEditor": true, "demo": true, "loginMode": true,
	"editID": true, "replyTo": true, "menuMsg": true, "viewerTex": true,
	"pickerOpen": true, "detailOn": true, "filter": true,
}

type uiSpan struct{ from, to token.Pos }

func postUISpans(body *ast.BlockStmt) []uiSpan {
	var spans []uiSpan
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "postUI" && sel.Sel.Name != "publishUI") {
			return true
		}
		recv, ok := sel.X.(*ast.Ident)
		if !ok || recv.Name != "c" {
			return true
		}
		for _, arg := range call.Args {
			switch a := arg.(type) {
			case *ast.FuncLit:
				spans = append(spans, uiSpan{a.Pos(), a.End()})
			case *ast.SelectorExpr:
				// Method value such as c.postUI(c.closeOverlay): the selector
				// is an argument, not a call off the UI thread.
				spans = append(spans, uiSpan{a.Pos(), a.End()})
			}
		}
		return true
	})
	return spans
}

func inUISpans(pos token.Pos, spans []uiSpan) bool {
	for _, s := range spans {
		if pos >= s.from && pos < s.to {
			return true
		}
	}
	return false
}

// TestWorkerGoroutinesUseUIQueue is a source-level guard: any direct use of a
// UI-thread-only Controller member inside a `go func` literal (outside a
// postUI closure) fails the build's test suite.
func TestWorkerGoroutinesUseUIQueue(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			goStmt, ok := n.(*ast.GoStmt)
			if !ok {
				return true
			}
			lit, ok := goStmt.Call.Fun.(*ast.FuncLit)
			if !ok {
				return true
			}
			checked++
			safe := postUISpans(lit.Body)
			ast.Inspect(lit.Body, func(inner ast.Node) bool {
				sel, ok := inner.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				recv, ok := sel.X.(*ast.Ident)
				if !ok || recv.Name != "c" {
					return true
				}
				name := sel.Sel.Name
				if !uiThreadOnlyMethods[name] && !uiThreadOnlyFields[name] {
					return true
				}
				if inUISpans(sel.Pos(), safe) {
					return true
				}
				t.Errorf("%s: worker goroutine touches UI-thread-only c.%s; use postUI or an *Async helper",
					fset.Position(sel.Pos()), name)
				return true
			})
			return false
		})
	}
	if checked == 0 {
		t.Fatal("no worker goroutines found; the guard did not check anything")
	}
}

// TestAsyncUIPublishersDeferToLayout checks the runtime side of the contract:
// the *Async helpers queue rather than mutate, and Layout drains them in order.
func TestAsyncUIPublishersDeferToLayout(t *testing.T) {
	e := newHeadlessEnv(1280, 800)
	root, c, _ := e.build(t)

	epoch := c.ovEpoch()
	c.openListAsync(epoch, "异步列表", []overlayRow{{Key: "hint", Label: "loading"}})
	c.setOverlayRowsAsync(epoch, []overlayRow{{Key: "hint", Label: "ready"}})
	c.markDirtyAsync()
	if c.ovKind != ovNone || len(c.ovRows) != 0 {
		t.Fatal("async publishers mutated overlay state before Layout")
	}

	c.Layout(e.tree, root, float32(e.width), float32(e.height))
	if c.ovKind != ovList || c.ovTitle != "异步列表" {
		t.Fatalf("overlay = kind %d title %q, want list/异步列表", c.ovKind, c.ovTitle)
	}
	if len(c.ovRows) != 1 || c.ovRows[0].Label != "ready" {
		t.Fatalf("rows = %+v, want the queued replacement", c.ovRows)
	}
}

// A request that finishes after the user closed the sheet must not pop it
// back open, while a result from the current sheet still publishes normally.
func TestStaleAsyncOverlayResultIsDropped(t *testing.T) {
	e := newHeadlessEnv(1280, 800)
	root, c, _ := e.build(t)
	layout := func() {
		c.Layout(e.tree, root, float32(e.width), float32(e.height))
	}

	epoch := c.ovEpoch()
	c.openListAsync(epoch, "旧结果", []overlayRow{{Key: "hint", Label: "stale"}})
	c.closeOverlay()
	layout()
	if c.ovKind != ovNone || len(c.ovRows) != 0 {
		t.Fatal("stale async result reopened the closed sheet")
	}

	epoch = c.ovEpoch()
	c.openListAsync(epoch, "新结果", []overlayRow{{Key: "hint", Label: "fresh"}})
	layout()
	if c.ovKind != ovList || c.ovTitle != "新结果" ||
		len(c.ovRows) != 1 || c.ovRows[0].Label != "fresh" {
		t.Fatalf("fresh result was dropped: kind=%d title=%q rows=%+v",
			c.ovKind, c.ovTitle, c.ovRows)
	}
}
