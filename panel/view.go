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

	sidebar     *surface
	chat        *surface
	detail      *surface
	composerBar *surface
	search      *widget.Input
	compose     *widget.Input
	send        *widget.Button
	attach      *widget.Button
	picker      *widget.FilePicker
	pickerBG    *surface
	fileSrc     diskFileSource

	// Modal overlays and their shared input widgets.
	overlay    *surface
	modalInput *widget.Input
	modalArea  *widget.TextArea
	expand     *widget.Button
	ovKind     int
	ovTitle    string
	ovRows     []overlayRow
	ovPage     int
	ovSeq      uint64 // bumps on every user open/close; stale async results are dropped
	publishing bool   // UI thread only: a queued publisher is opening its sheet
	anchorID   string // event to centre after a /context jump
	ovInput    string
	menuMsg    matrix.Message
	menuRows   []overlayRow
	menuX      float32
	menuY      float32
	viewerTex  render.TextureHandle
	viewerMsg  matrix.Message
	replyTo    *matrix.Message
	editID     string

	settings      Settings
	settingsSaver func(Settings) error // injectable for tests; nil = disk
	indexHandler  func(bool)           // toggles the derived search index
	// Async work must not touch the retained-mode widget tree: core.Tree is
	// not thread-safe. postUI queues UI-thread callbacks that Layout drains.
	uiMu    sync.Mutex
	uiTasks []func()
	// Login form state. The host (main.go) owns credential bootstrapping;
	// the panel only collects input and reports the outcome.
	loginHandler    func(LoginRequest) (string, error)
	flowsHandler    func(string) ([]string, error)
	accountsHandler func() []LoginAccount
	switchHandler   func(string) error
	loginMode       int
	// loginMu guards loginStatus/loginBusy: the credential bootstrap runs in a
	// goroutine while the render loop reads both on the UI thread.
	loginMu     sync.RWMutex
	loginStatus string
	loginBusy   bool
	loginServer *widget.Input
	loginUser   *widget.Input
	loginPass   *widget.Input
	loginToken  *widget.Input

	verify     matrix.VerificationState
	threadMu   sync.Mutex
	threadRoom string
	threadRoot string
	threadMsgs []matrix.Message
	threadPage int
	// Thread notification preference (MSC4306), guarded by threadMu.
	threadSubscribed bool
	threadAuto       bool
	threadSubKnown   bool
	pushMu           sync.RWMutex
	pushRules        map[string][]matrix.PushRule
	pushEditor       pushRuleEditor
	dirFilter        directoryFilter
	spaceGraph       spaceGraphState
	srvSearch        serverSearchState
	playerMu         sync.Mutex
	player           *playerState
	dropMu           sync.Mutex
	dropQueue        []string
	dropBusy         int
	uploadMu         sync.Mutex
	uploads          map[string]*uploadJob
	uploadSeq        int
	nextDropJob      bool
	lastNotifyTS     int64
	notifyInit       bool
	hist             historyState
	presence         map[string]string
	presenceMu       sync.RWMutex

	pickerOpen   bool
	thumbMu      sync.Mutex
	thumbBytes   map[string][]byte
	thumbLoading map[string]bool
	thumbFailed  map[string]bool
	thumbs       map[string]render.TextureHandle
	thumbOrder   []string

	rooms     []matrix.Room
	messages  map[string][]matrix.Message
	status    string
	selected  string
	filter    string
	detailOn  bool
	roomOff   float32
	chatOff   float32
	hoverRow  int
	railHover int
	width     float32
	height    float32
	frame     frame
	toast     string
	toastAt   time.Time
}

type frame struct {
	railW, leftW, rightW, chatW float32
	searchH                     float32
	listTop, listH              float32
	headerH                     float32
	composerH                   float32
	chatTop, chatH              float32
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
		demo: demo, ctx: ctx, hoverRow: -1, railHover: -1, fileSrc: newDiskFileSource(),
		settings: DefaultSettings(),
		rooms:    []matrix.Room{}, messages: map[string][]matrix.Message{},
		detailOn:   true,
		presence:   map[string]string{},
		uploads:    map[string]*uploadJob{},
		thumbBytes: map[string][]byte{}, thumbLoading: map[string]bool{}, thumbFailed: map[string]bool{},
		thumbs: map[string]render.TextureHandle{},
	}

	c.sidebar = newSurface(tree, cfg, c.drawSidebar)
	c.chat = newSurface(tree, cfg, c.drawChat)
	c.detail = newSurface(tree, cfg, c.drawDetail)
	c.composerBar = newSurface(tree, cfg, c.drawComposerBar)
	// The panes go in first so the floating controls (search / composer)
	// hit-test and paint above them.
	parent.AppendChild(c.sidebar)
	parent.AppendChild(c.chat)
	parent.AppendChild(c.detail)
	parent.AppendChild(c.composerBar)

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
	// Telegram's composer is a flat bar, not a rounded input box. Override the
	// themed BgColor for this field only; search/login inputs keep their boxes.
	c.compose.SetBorderless(true)
	c.compose.SetFillColor(light.composer)
	c.compose.OnEnter(func(string) { c.sendMessage() })
	c.compose.OnChange(func(string) {
		if c.settings.SendTyping && c.session != nil && c.selected != "" {
			c.session.NotifyTyping(c.ctx, c.selected)
		}
	})
	parent.AppendChild(c.compose)

	// The composer buttons are transparent hit targets; composerBar draws the
	// paperclip / emoji / mic / send icons underneath in Telegram's style.
	c.send = widget.NewButton(tree, "", cfg)
	c.send.SetGhost(true)
	c.send.OnClick(func() { c.sendMessage() })
	parent.AppendChild(c.send)

	c.attach = widget.NewButton(tree, "", cfg)
	c.attach.SetGhost(true)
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

	c.overlay = newSurface(tree, cfg, c.drawOverlay)
	c.modalInput = widget.NewInput(tree, cfg)
	c.modalInput.SetPlaceholder("输入…")
	c.modalInput.SetFontSize(13)
	c.modalInput.OnChange(c.onModalChange)
	c.modalArea = widget.NewTextArea(tree, cfg)
	c.modalArea.SetPlaceholder("写点什么…")
	c.modalArea.SetRows(4)
	c.modalArea.OnChange(c.onModalChange)
	c.expand = widget.NewButton(tree, "", cfg)
	c.expand.SetGhost(true)
	c.expand.OnClick(func() {
		c.replyTo, c.editID = nil, ""
		c.modalArea.SetValue("")
		c.openOverlay(ovCompose, "写消息")
	})
	parent.AppendChild(c.overlay)
	parent.AppendChild(c.modalInput)
	parent.AppendChild(c.modalArea)
	parent.AppendChild(c.expand)

	c.loginServer = widget.NewInput(tree, cfg)
	c.loginServer.SetPlaceholder("https://example.org")
	c.loginServer.SetFontSize(13)
	c.loginServer.OnEnter(func(string) { c.probeLoginFlows() })
	c.loginUser = widget.NewInput(tree, cfg)
	c.loginUser.SetPlaceholder("@me:example.org")
	c.loginUser.SetFontSize(13)
	c.loginUser.OnEnter(func(string) { c.submitLogin() })
	c.loginPass = widget.NewInput(tree, cfg)
	c.loginPass.SetPlaceholder("密码（不会写入磁盘）")
	c.loginPass.SetType(widget.InputTypePassword)
	c.loginPass.SetFontSize(13)
	c.loginPass.OnEnter(func(string) { c.submitLogin() })
	c.loginToken = widget.NewInput(tree, cfg)
	c.loginToken.SetPlaceholder("access token（SSO 或已有设备）")
	c.loginToken.SetFontSize(13)
	c.loginToken.OnEnter(func(string) { c.submitLogin() })
	for _, inp := range []*widget.Input{c.loginServer, c.loginUser, c.loginPass, c.loginToken} {
		parent.AppendChild(inp)
	}

	c.overlay.onMouse(event.MouseClick, c.clickOverlay)
	c.overlay.onMouse(event.MouseDown, c.spaceGraphMouseDown)
	c.overlay.onMouse(event.MouseMove, c.spaceGraphMouseMove)
	c.overlay.onMouse(event.MouseUp, c.spaceGraphMouseUp)
	c.chat.On(event.MouseDown, func(ev *event.Event) {
		if ev.Button != event.MouseButtonRight {
			return
		}
		if m := c.hitBubble(ev.GlobalX, ev.GlobalY); m != nil {
			c.openContextMenu(*m, ev.GlobalX, ev.GlobalY)
		}
	})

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
		maxScroll := c.maxChatScroll()
		c.chatOff = clamp(c.chatOff+ev.WheelDY*30, 0, maxScroll)
		if c.chatOff >= maxScroll-1 && maxScroll > 0 {
			c.loadMoreHistory()
		}
		tree.MarkDirty(tree.Root())
	})
	c.addShortcuts()

	c.refresh()
	return c
}

// Layout is the App's OnLayout hook: drain store notifications, then assign
// exact bounds. No CSS flexbox runs inside the panes, so rows never drift.
// postUI schedules fn on the UI thread. A store signal wakes the layout loop
// even when the app is otherwise idle, so the callback runs on the next frame.
func (c *Controller) postUI(fn func()) {
	if fn == nil {
		return
	}
	c.uiMu.Lock()
	c.uiTasks = append(c.uiTasks, fn)
	c.uiMu.Unlock()
	if c.store != nil {
		c.store.SignalChanged()
	}
}

func (c *Controller) drainUITasks() {
	c.uiMu.Lock()
	tasks := c.uiTasks
	c.uiTasks = nil
	c.uiMu.Unlock()
	for _, fn := range tasks {
		fn()
	}
}

func (c *Controller) markDirty() {
	if c.tree != nil {
		c.tree.MarkDirty(c.tree.Root())
	}
}

func (c *Controller) Layout(tree *core.Tree, _ widget.Widget, w, h float32) {
	c.drainUITasks()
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
	c.applyHistoryAnchor()
	c.applyAnchor()
	c.notifyNewMessages(st.Messages)
	c.loadPresence(st)
	c.syncVerificationState()
	c.refreshThread()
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
	c.set(c.search, f.railW+12, 12, f.leftW-f.railW-24, f.searchH)
	barY := f.chatTop + f.chatH
	inputX, inputW := c.composerInputRect()
	c.set(c.composerBar, f.leftW, barY, f.chatW, f.composerH)
	c.set(c.compose, inputX, barY+9, inputW, f.composerH-18)
	c.set(c.attach, c.composerIconRect(0).X, barY+9, composerIconW, f.composerH-18)
	c.set(c.expand, c.composerIconRect(2).X, barY+9, composerIconW, f.composerH-18)
	c.set(c.send, c.composerIconRect(3).X, barY+9, composerIconW, f.composerH-18)
	c.placePicker(w, h)
	c.placeOverlay(w, h)
	// Native input widgets draw above our custom dim layer, so hide the
	// composer and search controls while any sheet is open.
	if c.pickerOpen || c.ovKind != ovNone {
		for _, w := range []widget.Widget{c.search, c.compose, c.expand, c.attach, c.send} {
			c.set(w, 0, 0, 0, 0)
		}
	}
	// Keep the offset valid when the window (and therefore the transcript
	// viewport) changes size. chatOff=0 stays bottom-anchored.
	c.chatOff = clamp(c.chatOff, 0, c.maxChatScroll())
}

// computeFrame is pure so narrow-window behaviour can be unit tested.
func computeFrame(w, h float32, detailOn bool) frame {
	// Telegram Desktop keeps a narrow icon rail left of the chat list;
	// leftW is the right edge of the whole left column (rail + list).
	f := frame{
		railW:   64,
		leftW:   64 + clampF(w*0.26, 260, 340),
		searchH: 36, headerH: 60, composerH: 60,
	}
	if w < 900 {
		f.leftW = f.railW + 260
	}
	if w < 720 {
		f.leftW = f.railW + clampF(w*0.38, 200, 260)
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
	if c.settings.AutoMarkRead {
		c.markRoomRead(id)
	}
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
	if c.replyTo != nil {
		to := *c.replyTo
		c.replyTo = nil
		if !c.demo && c.session != nil {
			room := c.selected
			go func() {
				if _, err := c.session.SendReply(c.ctx, room, text, to); err != nil {
					c.toastAsync("回复失败：" + err.Error())
				}
			}()
			return
		}
	}
	if c.editID != "" {
		id, room := c.editID, c.selected
		c.editID = ""
		if !c.demo && c.session != nil {
			go func() {
				if err := c.session.EditEvent(c.ctx, room, id, text); err != nil {
					c.toastAsync("编辑失败：" + err.Error())
				}
			}()
			return
		}
	}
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
			c.toastAsync("发送失败：" + err.Error())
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

// toastAsync is the worker-goroutine form of showToast. core.Tree.MarkDirty
// is lock-free and the retained-mode widget tree must only be touched from
// the Layout thread, so every async result hops through the UI task queue.
func (c *Controller) toastAsync(msg string) {
	c.postUI(func() { c.showToast(msg) })
}

// ovEpoch snapshots the overlay generation on the UI thread. Async work that
// will publish a sheet captures it before launching the worker; if the user
// closes or replaces the sheet meanwhile, the late result is discarded
// instead of popping a stale overlay back up.
func (c *Controller) ovEpoch() uint64 { return c.ovSeq }

func (c *Controller) publishUI(epoch uint64, fn func()) {
	c.postUI(func() {
		if c.ovSeq != epoch {
			return
		}
		// Opening the result sheet is part of this publication, not a user
		// action: don't invalidate other tasks queued for the same epoch.
		c.publishing = true
		fn()
		c.publishing = false
	})
}

// openListAsync and setOverlayRowsAsync are the worker-goroutine forms of their
// UI-thread counterparts. Rows are plain values, so building them off the UI
// thread is safe; only publishing them needs the Layout thread.
func (c *Controller) openListAsync(epoch uint64, title string, rows []overlayRow) {
	c.publishUI(epoch, func() { c.openList(title, rows) })
}

func (c *Controller) setOverlayRowsAsync(epoch uint64, rows []overlayRow) {
	c.publishUI(epoch, func() { c.setOverlayRows(rows) })
}

func (c *Controller) markDirtyAsync() {
	c.postUI(func() { c.markDirty() })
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

// addShortcuts wires a few desktop-style shortcuts onto the root widget.
func (c *Controller) addShortcuts() {
	c.tree.AddHandler(c.root.ElementID(), event.KeyDown, func(ev *event.Event) {
		switch {
		case ev.Key == event.KeyEscape && c.ovKind != ovNone:
			c.closeOverlay()
		case ev.Modifiers.Ctrl && ev.Key == event.KeyF:
			c.openTool("search")
		case ev.Modifiers.Ctrl && ev.Key == event.KeyK:
			c.openTool("rooms")
		case ev.Modifiers.Ctrl && ev.Key == event.KeyComma:
			c.openTool("settings")
		case ev.Modifiers.Ctrl && ev.Modifiers.Shift && ev.Key == event.KeyV:
			c.sendPath("")
		}
	})
}

// syncVerificationState opens the SAS sheet when a new request arrives or
// the emoji list is ready, so an incoming to-device verification request is
// not silently missed while the user is reading another conversation.
func (c *Controller) syncVerificationState() {
	if c.session == nil {
		c.verify = matrix.VerificationState{}
		return
	}
	st := c.session.VerificationState()
	if st.Stage == c.verify.Stage && st.TxnID == c.verify.TxnID {
		return
	}
	c.verify = st
	if st.Stage == matrix.VerifyRequested || st.Stage == matrix.VerifyEmoji {
		c.openOverlay(ovVerify, "交互式验证")
	}
	if c.tree != nil {
		c.tree.MarkDirty(c.tree.Root())
	}
}

// loadPresence fetches the peer's presence for DMs on demand. /sync excludes
// presence on purpose (it would dominate the initial payload), so this is a
// single lazy request per selected conversation.
func (c *Controller) loadPresence(st matrix.State) {
	if c.session == nil || c.presence == nil {
		return
	}
	r, ok := c.SelectedRoom()
	if !ok || !r.Direct {
		return
	}
	c.presenceMu.RLock()
	_, cached := c.presence[r.ID]
	c.presenceMu.RUnlock()
	if cached {
		return
	}
	peer := ""
	for id := range r.DisplayName {
		if id != st.UserID {
			peer = id
			break
		}
	}
	if peer == "" {
		return
	}
	c.presenceMu.Lock()
	c.presence[r.ID] = ""
	c.presenceMu.Unlock()
	go func(roomID, userID string) {
		state, err := c.session.Presence(c.ctx, userID)
		if err != nil {
			return
		}
		c.presenceMu.Lock()
		c.presence[roomID] = state
		c.presenceMu.Unlock()
		c.markDirtyAsync()
	}(r.ID, peer)
}
