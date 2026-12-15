package panel

import (
	"testing"

	"github.com/kasuganosora/ui/core"
	"github.com/kasuganosora/ui/event"

	"matrix-client/matrix"
)

// wheel dispatches a real MouseWheel event through the widget dispatcher, so
// the scroll handler's sign convention is tested rather than reimplemented.
func wheel(ctl *Controller, dy float32) {
	core.NewDispatcher(ctl.tree).Dispatch(ctl.chat.ElementID(),
		&event.Event{Type: event.MouseWheel, WheelDY: dy})
}

func TestChatStartsAtNewestMessage(t *testing.T) {
	e := newVisualEnv(t, 1280, 800)
	defer e.close()
	root, ctl, _ := e.build(t)
	e.frame(root, ctl)

	if ctl.chatOff != 0 {
		t.Fatalf("a fresh conversation must be bottom-anchored, chatOff=%v", ctl.chatOff)
	}
	blocks, total := ctl.conversationBlocks(&painter{cfg: ctl.cfg}, ctl.frame.chatW)
	viewTop, viewH := ctl.conversationViewport()
	firstY := viewTop + viewH - total + ctl.chatOff
	last := blocks[len(blocks)-1]
	if last.msg == nil || last.msg.Body != "看起来舒服多了 👍" {
		t.Fatalf("last block is not the newest demo message: %+v", last.msg)
	}
	// The final block must sit fully inside the viewport, not be clipped by
	// the composer; that was the symptom of scrolling to maxChatScroll().
	if bottom := firstY + total; bottom < viewTop+viewH-1 || bottom > viewTop+viewH+1 {
		t.Errorf("transcript is not bottom-anchored: bottom=%v viewport=%v", bottom, viewTop+viewH)
	}
	if top := firstY + total - last.h; top < viewTop {
		t.Errorf("newest bubble is clipped at the top of the viewport: %v < %v", top, viewTop)
	}
}

func TestChatWheelScrollsIntoHistoryAndBack(t *testing.T) {
	// A short window forces the demo transcript to overflow the viewport.
	e := newVisualEnv(t, 1280, 520)
	defer e.close()
	root, ctl, _ := e.build(t)
	e.frame(root, ctl)

	max := ctl.maxChatScroll()
	if max <= 0 {
		t.Fatalf("demo transcript should overflow the viewport, max=%v", max)
	}
	// macOS/NSEvent deltaY > 0 means the gesture goes up, i.e. look at older
	// messages. The ui library's Div uses the same -dy convention.
	wheel(ctl, 1)
	if ctl.chatOff <= 0 || ctl.chatOff > max {
		t.Fatalf("wheel up should reveal history: chatOff=%v max=%v", ctl.chatOff, max)
	}
	wheel(ctl, 10)
	if ctl.chatOff != max {
		t.Errorf("wheel should clamp at the oldest message: %v != %v", ctl.chatOff, max)
	}
	wheel(ctl, -10)
	if ctl.chatOff != 0 {
		t.Errorf("wheel down should return to the newest message: %v", ctl.chatOff)
	}
}

func TestChatHeaderInfoButtonTogglesDetail(t *testing.T) {
	e := newVisualEnv(t, 1280, 800)
	defer e.close()
	root, ctl, _ := e.build(t)
	e.frame(root, ctl)
	if !ctl.detailOn || ctl.frame.rightW <= 0 {
		t.Fatalf("detail pane should start open: %+v", ctl.frame)
	}
	f := ctl.frame
	bx := f.leftW + f.chatW - 36 - 16
	by := (f.headerH - 30) / 2
	// A click outside the header must not toggle anything.
	ctl.clickChat(bx+18, by+30+40)
	if !ctl.detailOn {
		t.Error("click outside the info button toggled the detail pane")
	}
	ctl.clickChat(bx+18, by+15)
	ctl.place(float32(e.width), float32(e.height))
	if ctl.detailOn || ctl.frame.rightW != 0 {
		t.Errorf("info button did not close the detail pane: %+v", ctl.frame)
	}
	// The button is pinned to the right edge of the chat pane, which widens
	// when the detail pane closes; recompute its bounds for the second click.
	ctl.clickChat(ctl.frame.leftW+ctl.frame.chatW-36-16+18, by+15)
	ctl.place(float32(e.width), float32(e.height))
	if !ctl.detailOn || ctl.frame.rightW <= 0 {
		t.Errorf("info button did not reopen the detail pane: %+v", ctl.frame)
	}
}

func TestDetailActionHitRegions(t *testing.T) {
	e := newVisualEnv(t, 1280, 800)
	defer e.close()
	root, ctl, _ := e.build(t)
	e.frame(root, ctl)
	// Store mutations are drained by Layout, just like in the real window.
	relayout := func() { ctl.Layout(e.tree, root, float32(e.width), float32(e.height)) }

	room := findRoom(t, ctl)
	rows := 1
	if room.Topic != "" {
		rows++
	}
	rows++
	if room.Encrypted {
		rows++
	}
	if room.Unread > 0 {
		rows++
	}
	actionY := 206 + 14 + float32(rows)*52 + 10 + 12
	x := ctl.width - ctl.frame.rightW/2

	// Pin toggle, then mute toggle, then mark-read button.
	ctl.clickDetail(x, actionY+detailRowH/2)
	relayout()
	if updated := findRoom(t, ctl); updated.Pinned == room.Pinned {
		t.Error("pin toggle did not change the room flag")
	}
	// Hit regions are computed from the current room, so recompute after the
	// unread row disappears once marked read.
	ctl.clickDetail(x, actionY+detailRowH+detailRowH/2)
	relayout()
	if updated := findRoom(t, ctl); updated.Muted == room.Muted {
		t.Error("mute toggle did not change the room flag")
	}
	ctl.clickDetail(x, actionY+2*detailRowH+22)
	relayout()
	if updated := findRoom(t, ctl); updated.Unread != 0 {
		t.Errorf("mark-read did not clear the unread count: %d", updated.Unread)
	}
}

func findRoom(t *testing.T, ctl *Controller) matrix.Room {
	t.Helper()
	r, ok := ctl.SelectedRoom()
	if !ok {
		t.Fatal("no selected room")
	}
	return r
}
