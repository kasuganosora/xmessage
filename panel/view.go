// Package panel renders the Telegram-style three-pane layout with the GoUI
// widget set. The Matrix package owns the network and state; this package
// only reads a detached snapshot once per frame and never calls HTTP.
package panel

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	ui "github.com/kasuganosora/ui"
	"github.com/kasuganosora/ui/core"
	"github.com/kasuganosora/ui/event"
	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render"
	"github.com/kasuganosora/ui/widget"

	"matrix-client/matrix"
)

const frameHTML = `<div id="root" style="width:100%;height:100%"></div>`

// Controller owns the widget tree and the small amount of view state that is
// not part of the protocol model (selection, scroll, filter, detail pane).
type Controller struct {
	tree    *core.Tree
	cfg     *widget.Config
	root    widget.Widget
	store   *matrix.Store
	session *matrix.Session
	demo    bool
	ctx     context.Context

	sidebar  *surface
	chat     *surface
	detail   *surface
	search   *widget.Input
	compose  *widget.Input
	send     *widget.Button
	attach   *widget.Button
	picker   *widget.FilePicker
	pickerBG *surface
	fileSrc  diskFileSource

	pickerOpen   bool
	thumbMu      sync.Mutex
	thumbBytes   map[string][]byte
	thumbLoading map[string]bool
	thumbFailed  map[string]bool
	thumbs       map[string]render.TextureHandle
	thumbOrder   []string

	rooms    []matrix.Room
	messages map[string][]matrix.Message
	status   string
	selected string
	filter   string
	detailOn bool
	roomOff  float32
	chatOff  float32
	hoverRow int
	width    float32
	height   float32
	frame    frame
	toast    string
	toastAt  time.Time
}

type frame struct {
	leftW, rightW, chatW float32
	searchH              float32
	listTop, listH       float32
	headerH              float32
	composerH            float32
	chatTop, chatH       float32
}

// New builds the tree against a real App. The HTML root is intentionally
// minimal: all three panes are absolutely positioned by Layout, the same
// PostLayout pattern the ui library's game demo uses for its window manager.
func New(app *ui.App, store *matrix.Store, session *matrix.Session, demo bool, ctx context.Context) *Controller {
	doc := app.LoadHTML(frameHTML)
	return NewFrom(app.Tree(), app.Config(), doc.Root.Children()[0], store, session, demo, ctx)
}

// NewFrom builds the identical tree against a supplied tree/root pair so
// headless visual tests render exactly what the real window renders.
func NewFrom(tree *core.Tree, cfg *widget.Config, root widget.Widget,
	store *matrix.Store, session *matrix.Session, demo bool, ctx context.Context) *Controller {
	applyTheme(cfg)
	if ctx == nil {
		ctx = context.Background()
	}
	if d, ok := root.(*widget.Div); ok {
		d.SetBgColor(light.page)
	}
	type container interface{ AppendChild(widget.Widget) }
	parent := root.(container)

	c := &Controller{
		tree: tree, cfg: cfg, root: root, store: store, session: session,
		demo: demo, ctx: ctx, hoverRow: -1, fileSrc: newDiskFileSource(),
		rooms: []matrix.Room{}, messages: map[string][]matrix.Message{},
		detailOn:   true,
		thumbBytes: map[string][]byte{}, thumbLoading: map[string]bool{}, thumbFailed: map[string]bool{},
		thumbs: map[string]render.TextureHandle{},
	}

	c.sidebar = newSurface(tree, cfg, c.drawSidebar)
	c.chat = newSurface(tree, cfg, c.drawChat)
	c.detail = newSurface(tree, cfg, c.drawDetail)
	// The panes go in first so the floating controls (search / composer)
	// hit-test and paint above them.
	parent.AppendChild(c.sidebar)
	parent.AppendChild(c.chat)
	parent.AppendChild(c.detail)

	c.search = widget.NewInput(tree, cfg)
	c.search.SetPlaceholder("搜索")
	c.search.SetClearable(true)
	c.search.SetFontSize(13)
	c.search.OnChange(func(v string) {
		c.filter = v
		c.roomOff = 0
		c.refresh()
		tree.MarkDirty(tree.Root())
	})
	parent.AppendChild(c.search)

	c.compose = widget.NewInput(tree, cfg)
	c.compose.SetPlaceholder("输入消息…")
	c.compose.SetFontSize(14)
	c.compose.OnEnter(func(string) { c.sendMessage() })
	parent.AppendChild(c.compose)

	c.send = widget.NewButton(tree, "发送", cfg)
	c.send.SetFontSize(14)
	c.send.OnClick(func() { c.sendMessage() })
	parent.AppendChild(c.send)

	c.attach = widget.NewButton(tree, "＋", cfg)
	c.attach.SetFontSize(15)
	c.attach.OnClick(func() { c.togglePicker() })
	parent.AppendChild(c.attach)

	// The picker is a real library widget; the surface behind it draws the
	// frame and the close region, so nothing needs a native dialog.
	c.pickerBG = newSurface(tree, cfg, c.drawPickerFrame)
	c.picker = widget.NewFilePicker(tree, cfg)
	c.picker.SetSource(c.fileSrc)
	c.picker.OnOpen(func(virtual string, _ bool) { c.pickFile(virtual) })
	parent.AppendChild(c.pickerBG)
	parent.AppendChild(c.picker)

	c.sidebar.onMouse(event.MouseClick, c.clickSidebar)
	c.sidebar.onMouse(event.MouseMove, c.moveSidebar)
	c.sidebar.On(event.MouseWheel, func(ev *event.Event) {
		c.roomOff = clamp(c.roomOff-ev.WheelDY*24, 0, c.maxRoomScroll())
		tree.MarkDirty(tree.Root())
	})
	c.chat.onMouse(event.MouseClick, c.clickChat)
	c.pickerBG.onMouse(event.MouseClick, c.clickPickerFrame)
	c.detail.onMouse(event.MouseClick, c.clickDetail)
	c.chat.On(event.MouseWheel, func(ev *event.Event) {
		c.chatOff = clamp(c.chatOff+ev.WheelDY*30, 0, c.maxChatScroll())
		tree.MarkDirty(tree.Root())
	})

	c.refresh()
	return c
}

// Layout is the App's OnLayout hook: drain store notifications, then assign
// exact bounds. No CSS flexbox runs inside the panes, so rows never drift.
func (c *Controller) Layout(tree *core.Tree, _ widget.Widget, w, h float32) {
	changed := false
	for {
		select {
		case <-c.store.Changed():
			changed = true
		default:
			goto drained
		}
	}
drained:
	if changed {
		c.refresh()
		tree.MarkDirty(tree.Root())
	}
	c.place(w, h)
}

func (c *Controller) refresh() {
	c.rooms = c.store.FilterRooms(c.filter)
	st := c.store.Snapshot()
	c.messages = st.Messages
	switch {
	case c.demo:
		c.status = "演示模式 · 本地示例会话"
	case st.Connected:
		c.status = "已连接 · " + shortServer(st.Server)
	case st.LastError != "":
		c.status = "连接中断 · " + truncateStatus(st.LastError)
	default:
		c.status = "连接中…"
	}
	if c.selected == "" || !c.hasRoom(c.selected) {
		// Open the busiest conversation first, not whichever room happens to
		// have the newest single message: a two-message room shows almost no
		// bubble layout, while a real transcript demonstrates the layout.
		c.selected = ""
		best, bestN := "", -1
		for _, r := range c.rooms {
			if n := len(c.messages[r.ID]); n > bestN {
				best, bestN = r.ID, n
			}
		}
		c.selected = best
		c.chatOff = 0 // 0 is the newest message; larger values scroll back in history
	}
}

func (c *Controller) hasRoom(id string) bool {
	for _, r := range c.rooms {
		if r.ID == id {
			return true
		}
	}
	return false
}

func shortServer(s string) string {
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	return s
}

func truncateStatus(s string) string {
	if len([]rune(s)) > 48 {
		return string([]rune(s)[:48]) + "…"
	}
	return s
}

func (c *Controller) set(w widget.Widget, x, y, width, height float32) {
	c.tree.SetLayout(w.ElementID(), core.LayoutResult{Bounds: uimath.NewRect(x, y, width, height)})
}

func (c *Controller) place(w, h float32) {
	c.width, c.height = w, h
	f := computeFrame(w, h, c.detailOn)
	c.frame = f
	c.set(c.root, 0, 0, w, h)
	c.set(c.sidebar, 0, 0, f.leftW, h)
	c.set(c.chat, f.leftW, 0, f.chatW, f.chatTop+f.chatH)
	c.set(c.detail, w-f.rightW, 0, f.rightW, h)
	c.set(c.search, 12, 12, f.leftW-24, f.searchH)
	c.set(c.compose, f.leftW+16, f.chatTop+f.chatH+9, f.chatW-32-92-44, f.composerH-18)
	c.set(c.attach, f.leftW+f.chatW-16-124, f.chatTop+f.chatH+9, 40, f.composerH-18)
	c.set(c.send, f.leftW+f.chatW-16-80, f.chatTop+f.chatH+9, 80, f.composerH-18)
	c.placePicker(w, h)
	// Keep the offset valid when the window (and therefore the transcript
	// viewport) changes size. chatOff=0 stays bottom-anchored.
	c.chatOff = clamp(c.chatOff, 0, c.maxChatScroll())
}

// computeFrame is pure so narrow-window behaviour can be unit tested.
func computeFrame(w, h float32, detailOn bool) frame {
	f := frame{
		leftW:   clampF(w*0.26, 260, 340),
		searchH: 36, headerH: 60, composerH: 60,
	}
	if w < 900 {
		f.leftW = 260
	}
	if w < 720 {
		f.leftW = clampF(w*0.38, 200, 260)
	}
	if detailOn && w >= 1040 {
		f.rightW = clampF(w*0.22, 260, 320)
	}
	f.chatW = w - f.leftW - f.rightW
	if f.chatW < 240 {
		f.rightW = 0
		f.chatW = w - f.leftW
	}
	f.listTop = 12 + f.searchH + 12
	f.listH = h - f.listTop
	f.chatTop = 0
	f.chatH = h - f.composerH
	if f.chatH < 120 {
		f.chatH = h - 40
	}
	return f
}

func clampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clamp(v, lo, hi float32) float32 {
	if hi < lo {
		return lo
	}
	return clampF(v, lo, hi)
}

func (c *Controller) selectRoom(id string) {
	if id == "" || id == c.selected {
		return
	}
	c.selected = id
	c.chatOff = 0
	c.markRoomRead(id)
	c.tree.MarkDirty(c.tree.Root())
}

// markRoomRead is shared by room selection and the detail pane's button so
// both clear the badge locally and move the server-side read marker.
func (c *Controller) markRoomRead(id string) {
	if c.session == nil {
		c.store.MarkRead(id)
		return
	}
	msgs := c.messages[id]
	last := ""
	// Only a real server event ID can be used as a read marker; the last row
	// may still be an optimistic local: echo while /send is in flight.
	for i := len(msgs) - 1; i >= 0; i-- {
		if strings.HasPrefix(msgs[i].ID, "$") {
			last = msgs[i].ID
			break
		}
	}
	// Session.MarkRead clears the local badge and then moves the server marker.
	go c.session.MarkRead(c.ctx, id, last)
}

func (c *Controller) sendMessage() {
	text := strings.TrimSpace(c.compose.Value())
	if text == "" {
		return
	}
	c.compose.SetValue("")
	c.chatOff = 0
	if c.demo {
		c.store.AddLocal(c.selected, text, demoTxn())
		room := c.selected
		body := text
		go func() {
			time.Sleep(650 * time.Millisecond)
			c.store.AddDemoMessage(room, "@kanna:example.org", matrix.DemoReply(body))
		}()
		c.tree.MarkDirty(c.tree.Root())
		return
	}
	if c.session == nil {
		c.showToast("未连接 homeserver")
		return
	}
	room := c.selected
	go func() {
		if err := c.session.Send(c.ctx, room, text); err != nil {
			c.showToast("发送失败：" + err.Error())
		}
	}()
}

var demoSeq atomic.Uint64

func demoTxn() string {
	return fmt.Sprintf("demo-%d-%d", time.Now().UnixNano(), demoSeq.Add(1))
}

func (c *Controller) showToast(msg string) {
	c.toast, c.toastAt = msg, time.Now()
	c.tree.MarkDirty(c.tree.Root())
}

func (c *Controller) toastText() string {
	if c.toast == "" || time.Since(c.toastAt) > 4*time.Second {
		return ""
	}
	return c.toast
}

// SelectedRoom is the room currently shown in the middle pane.
func (c *Controller) SelectedRoom() (matrix.Room, bool) {
	for _, r := range c.rooms {
		if r.ID == c.selected {
			return r, true
		}
	}
	return matrix.Room{}, false
}
