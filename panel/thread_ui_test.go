package panel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

func threadFixture(c *Controller) {
	if c.store == nil {
		c.store = matrix.NewStore()
	}
	c.selected = "!r:example.org"
	c.messages = map[string][]matrix.Message{
		c.selected: {
			{ID: "$root", RoomID: c.selected, Sender: "@a:example.org", SenderName: "A",
				Body: "root body", Kind: "m.text", TS: 1000, ThreadCount: 3},
		},
	}
	c.ovKind, c.threadRoom, c.threadRoot = ovThread, c.selected, "$root"
	c.setThreadMessages([]matrix.Message{
		c.messages[c.selected][0],
		{ID: "$r1", RoomID: c.selected, SenderName: "B", Body: "reply one",
			Kind: "m.text", TS: 2000, ThreadRoot: "$root"},
		{ID: "$r2", RoomID: c.selected, SenderName: "A", Body: "reply two",
			Kind: "m.text", TS: 3000, ThreadRoot: "$root"},
	})
}

func TestThreadSheetGeometry(t *testing.T) {
	c := testController()
	c.ovKind = ovThread
	b := c.overlayBounds(c.width, c.height)
	if b.Width != 620 || b.Height != 560 {
		t.Fatalf("thread bounds = %+v", b)
	}
	for i := 0; i < threadRowsPerPage; i++ {
		if !inside(c.threadReplyRect(b, i), b) {
			t.Fatalf("reply row %d outside sheet", i)
		}
	}
	for i := 0; i < 2; i++ {
		if !inside(c.threadPageRect(b, i), b) {
			t.Fatalf("page button %d outside sheet", i)
		}
	}
	if !inside(c.threadSendRect(b), b) {
		t.Fatal("send button outside sheet")
	}
	if c.overlayPages() != 1 {
		t.Fatal("thread sheet must use its own paging, not the generic one")
	}
}

func TestThreadRepliesAndPaging(t *testing.T) {
	c := testController()
	threadFixture(c)
	if got := c.threadReplies(); len(got) != 2 || got[0].ID != "$r1" {
		t.Fatalf("replies = %+v", got)
	}
	if root, ok := c.threadRootMessage(); !ok || root.ID != "$root" {
		t.Fatalf("root = %+v / %v", root, ok)
	}
	rows := make([]matrix.Message, 0, 12)
	for i := 0; i < 12; i++ {
		rows = append(rows, matrix.Message{ID: "$x" + itoa(i), Body: "x",
			TS: int64(4000 + i), ThreadRoot: "$root"})
	}
	c.setThreadMessages(append(c.threadSnapshot(), rows...))
	if c.threadPages() != 3 {
		t.Fatalf("pages = %d", c.threadPages())
	}
	if len(c.visibleThreadReplies()) != threadRowsPerPage {
		t.Fatal("first page is not full")
	}
	b := c.overlayBounds(c.width, c.height)
	c.clickThread(c.threadPageRect(b, 1).X+2, c.threadPageRect(b, 1).Y+2, b)
	if c.threadPage != 1 || len(c.visibleThreadReplies()) != threadRowsPerPage {
		t.Fatalf("next page = %d / %d rows", c.threadPage, len(c.visibleThreadReplies()))
	}
	c.threadPage = 8
	c.refreshThread()
	if c.threadPage != 0 {
		t.Fatalf("stale page not reset: %d", c.threadPage)
	}
}

func TestThreadSheetKeepsOlderRemoteRepliesOnRefresh(t *testing.T) {
	c := testController()
	threadFixture(c)
	c.store = matrix.NewStore()
	c.setThreadMessages(append(c.threadSnapshot(), matrix.Message{
		ID: "$older", Body: "older", TS: 500, ThreadRoot: "$root",
	}))
	c.refreshThread()
	found := false
	for _, m := range c.threadSnapshot() {
		if m.ID == "$older" {
			found = true
		}
	}
	if !found {
		t.Fatal("a /sync refresh dropped a /relations-only reply")
	}
}

func TestThreadSheetDrawsAndCloses(t *testing.T) {
	c := formController(t)
	threadFixture(c)
	c.openThread(c.messages[c.selected][0])
	if c.ovKind != ovThread || c.threadRoot != "$root" {
		t.Fatalf("thread sheet not opened: %d", c.ovKind)
	}
	b := c.overlayBounds(c.width, c.height)
	p := &painter{cfg: c.cfg, buf: &render.CommandBuffer{}}
	c.drawThread(p, b)
	c.clickThread(b.X-10, b.Y-10, b)
	if c.ovKind != ovNone {
		t.Fatal("clicking the dim layer should close the sheet")
	}
	if c.modalInput.Value() != "" {
		t.Fatal("thread composer leaked into the shared modal input")
	}
}

func TestThreadContextMenuEntry(t *testing.T) {
	c := formController(t)
	c.selected = "!r:example.org"
	c.messages = map[string][]matrix.Message{c.selected: {{
		ID: "$root", Body: "root", Kind: "m.text", ThreadCount: 2,
	}}}
	c.openContextMenu(c.messages[c.selected][0], 400, 300)
	found := false
	for _, row := range c.ovRows {
		if row.Key == "msg:thread" && row.Label == "查看话题 · 2 条回复" {
			found = true
		}
	}
	if !found {
		t.Fatalf("context menu has no thread entry: %+v", c.ovRows)
	}
	c.messageAction("thread")
	if c.ovKind != ovThread {
		t.Fatal("menu action did not open the thread sheet")
	}
}

func TestThreadChipHitRegion(t *testing.T) {
	c := testController()
	threadFixture(c)
	blocks, total := c.conversationBlocks(&painter{cfg: c.cfg}, c.frame.chatW)
	var rootBlock *convBlock
	for i := range blocks {
		if blocks[i].msg != nil {
			rootBlock = &blocks[i]
		}
	}
	if rootBlock == nil || rootBlock.threadN != 3 {
		t.Fatalf("root block missing: %+v", blocks)
	}
	viewTop, viewH := c.conversationViewport()
	cy := viewTop + viewH - total
	for i := range blocks {
		if &blocks[i] == rootBlock {
			break
		}
		cy += blocks[i].h
	}
	chipY := cy + rootBlock.bubbleH - 40 + 8
	bx := c.frame.leftW + 16
	if root, ok := c.hitThreadChip(bx+20, chipY); !ok || root != "$root" {
		t.Fatalf("chip hit = %q / %v", root, ok)
	}
	if _, ok := c.hitThreadChip(bx+20, cy+2); ok {
		t.Fatal("body text must not be a thread chip hit")
	}
}

func TestThreadSendRejectsLocalRoot(t *testing.T) {
	c := formController(t)
	c.selected = "!r:example.org"
	c.openThread(matrix.Message{ID: "local:1"})
	if c.ovKind == ovThread {
		t.Fatal("local echo must not open a thread")
	}
}

func TestThreadSubscriptionButtonGeometry(t *testing.T) {
	c := testController()
	c.ovKind = ovThread
	b := c.overlayBounds(c.width, c.height)
	sub := c.threadSubscribeRect(b)
	if !inside(sub, b) {
		t.Fatalf("subscription button outside sheet: %+v", sub)
	}
	send := c.threadSendRect(b)
	if sub.X+sub.Width >= send.X {
		t.Fatal("subscription button overlaps the send button")
	}
	if got := c.threadSubscriptionLabel(); got != "读取通知偏好…" {
		t.Fatalf("unexpected loading label %q", got)
	}
	c.threadSubKnown = true
	if got := c.threadSubscriptionLabel(); got != "○ 订阅话题通知" {
		t.Fatalf("unsubscribed label = %q", got)
	}
	c.threadSubscribed = true
	if got := c.threadSubscriptionLabel(); got != "✓ 已订阅通知" {
		t.Fatalf("subscribed label = %q", got)
	}
	c.threadAuto = true
	if got := c.threadSubscriptionLabel(); got != "✓ 自动订阅中" {
		t.Fatalf("automatic label = %q", got)
	}
}

func TestThreadSubscriptionButtonClickRouted(t *testing.T) {
	c := formController(t)
	threadFixture(c)
	c.ovKind = ovThread
	b := c.overlayBounds(c.width, c.height)
	sub := c.threadSubscribeRect(b)
	if !c.clickThread(sub.X+2, sub.Y+2, b) {
		t.Fatal("subscription button click was swallowed")
	}
	if c.ovKind != ovThread {
		t.Fatal("subscription click must not close the sheet")
	}
	if !strings.Contains(c.toastText(), "演示模式") {
		t.Fatalf("demo toggle should toast, got %q", c.toastText())
	}
}

func TestThreadUnreadBadgeReachesChip(t *testing.T) {
	c := testController()
	store := matrix.NewStore()
	store.SetIdentity("@me:example.org", "https://example.org")
	var resp matrix.SyncResponse
	raw := `{"next_batch":"s1","rooms":{"join":{"!r:example.org":{` +
		`"timeline":{"events":[{"type":"m.room.message","event_id":"$root",` +
		`"sender":"@b:example.org","origin_server_ts":1000,` +
		`"content":{"msgtype":"m.text","body":"root"}}]},` +
		`"unread_thread_notifications":{"$root":{"notification_count":2,"highlight_count":1}}}}}}`
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	store.ApplySync(&resp)
	c.store = store
	if got := store.ThreadUnreadCount("!r:example.org", "$root"); got != 3 {
		t.Fatalf("badge = %d", got)
	}
	snap := store.Snapshot()
	c.messages = snap.Messages
	c.selected = "!r:example.org"
	blocks, _ := c.conversationBlocks(&painter{cfg: c.cfg}, c.frame.chatW)
	found := false
	for i := range blocks {
		if blocks[i].msg != nil && blocks[i].msg.ID == "$root" {
			found = blocks[i].threadUnread == 3
		}
	}
	if !found {
		t.Fatal("root bubble has no unread badge")
	}
	// A root with no locally retained replies still gets a clickable chip
	// when the server reports unread notifications.
	viewTop, viewH := c.conversationViewport()
	_, total := c.conversationBlocks(&painter{cfg: c.cfg}, c.frame.chatW)
	cy := viewTop + viewH - total
	for i := range blocks {
		if blocks[i].msg != nil && blocks[i].msg.ID == "$root" {
			if root, ok := c.hitThreadChip(c.frame.leftW+36, cy+blocks[i].bubbleH-32); !ok || root != "$root" {
				t.Fatalf("unread chip hit = %q / %v", root, ok)
			}
			break
		}
		cy += blocks[i].h
	}
	store.ClearThreadUnread("!r:example.org", "$root")
	if got := store.ThreadUnreadCount("!r:example.org", "$root"); got != 0 {
		t.Fatalf("badge not cleared: %d", got)
	}
}

func TestThreadReadReceiptUsesNewestThreadEvent(t *testing.T) {
	var mu sync.Mutex
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(req.Body).Decode(&b)
		mu.Lock()
		gotPath, gotBody = req.URL.Path, b
		mu.Unlock()
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	client, err := matrix.NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := formController(t)
	threadFixture(c)
	c.demo = false
	c.ctx = context.Background()
	c.session = matrix.NewSession(client, c.store)
	c.markThreadRead(c.threadRoom, c.threadRoot)
	mu.Lock()
	path, body := gotPath, gotBody
	mu.Unlock()
	if !strings.HasSuffix(path, "/receipt/m.read/$r2") {
		t.Fatalf("receipt used %q, want newest thread event", path)
	}
	if body["thread_id"] != "$root" {
		t.Fatalf("receipt body = %+v", body)
	}
	// With no replies, the root itself is the only valid receipt target.
	c.setThreadMessages([]matrix.Message{c.messages[c.selected][0]})
	c.markThreadRead(c.threadRoom, c.threadRoot)
	mu.Lock()
	path = gotPath
	mu.Unlock()
	if !strings.HasSuffix(path, "/receipt/m.read/$root") {
		t.Fatalf("empty thread receipt used %q", path)
	}
}
