package panel

import (
	"encoding/json"
	"strings"
	"testing"

	uimath "github.com/kasuganosora/ui/math"

	"github.com/kasuganosora/ui/widget"

	"matrix-client/matrix"
)

func testController() *Controller {
	return &Controller{
		width: 1280, height: 800,
		cfg:      &widget.Config{},
		frame:    frame{leftW: 320, chatW: 680, rightW: 280, headerH: 60, chatH: 740, composerH: 60},
		messages: map[string][]matrix.Message{},
	}
}

func TestOverlayGeometry(t *testing.T) {
	c := testController()
	if !c.overlayBounds(c.width, c.height).IsEmpty() {
		t.Fatal("no overlay should have no bounds")
	}
	c.ovKind, c.menuX, c.menuY = ovMenu, 1270, 790
	c.ovRows = []overlayRow{{Key: "a"}, {Key: "b"}, {Key: "c"}}
	b := c.overlayBounds(c.width, c.height)
	if b.X+b.Width > c.width || b.Y+b.Height > c.height {
		t.Fatalf("menu escapes the window: %+v", b)
	}
	r := c.overlayRowRect(b, 1)
	if !inRect(r.X+2, r.Y+2, r) || inRect(b.X-5, b.Y-5, b) {
		t.Fatal("hit regions are inconsistent")
	}
	c.ovKind = ovSearch
	b = c.overlayBounds(c.width, c.height)
	if b.Width != modalW || b.Height != modalH {
		t.Fatalf("modal bounds: %+v", b)
	}
	close := c.overlayCloseRect()
	if !inRect(close.X+1, close.Y+1, close) {
		t.Fatal("close button is outside its own rect")
	}
	for i := 0; i < 3; i++ {
		if c.overlayRowRect(b, i).Y >= b.Y+b.Height {
			t.Fatalf("row %d outside the modal", i)
		}
	}
}

func TestRichPlainFlattensFormatting(t *testing.T) {
	m := matrix.Message{
		Body: "fallback", Format: "org.matrix.custom.html",
		Formatted: "<p>Hello <b>world</b><br/>second &amp; <a href=\"https://example.org\">link</a></p>",
	}
	got := richPlain(m)
	if strings.Contains(got, "<") || !strings.Contains(got, "Hello world") ||
		!strings.Contains(got, "second & link") || !strings.Contains(got, "\n") {
		t.Fatalf("flattened html: %q", got)
	}
	if richPlain(matrix.Message{Body: "plain"}) != "plain" {
		t.Fatal("plain body must pass through")
	}
}

func TestOverlayRowsAndSearch(t *testing.T) {
	c := testController()
	c.store = matrix.NewStore()
	c.store.SetIdentity("@me:example.org", "https://example.org")
	c.store.ApplySync(syncFixture(t, "$1", "需要搜索的内容"))
	c.session = matrix.NewSession(nil, c.store)
	if rows := c.rowsFor(ovRooms); len(rows) < 8 {
		t.Fatalf("room tools: %d", len(rows))
	}
	if rows := c.rowsFor(ovCrypto); len(rows) < 4 {
		t.Fatalf("crypto tools: %d", len(rows))
	}
	c.ovInput = "搜索"
	if rows := c.localSearchRows("搜索"); len(rows) != 2 ||
		rows[0].Key != "search:mode" || !strings.Contains(rows[1].Key, "$1") {
		t.Fatalf("search rows: %+v", rows)
	}
	if rows := c.localSearchRows("肯定没有这个词"); len(rows) != 1 || rows[0].Key != "search:mode" {
		t.Fatalf("unexpected hits: %+v", rows)
	}
}

// syncFixture builds a minimal /sync-shaped response for panel tests.
func syncFixture(t *testing.T, eventID, body string) *matrix.SyncResponse {
	t.Helper()
	raw := `{"next_batch":"s1","rooms":{"join":{"!r:example.org":{"timeline":{"events":[` +
		`{"type":"m.room.message","event_id":"` + eventID + `","sender":"@b:example.org",` +
		`"origin_server_ts":1000,"content":{"msgtype":"m.text","body":"` + body + `"}}]}}}}}`
	var resp matrix.SyncResponse
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	return &resp
}

func TestDetailToolRegions(t *testing.T) {
	c := testController()
	b := uimath.NewRect(1000, 0, 280, 800)
	var last float32
	for i := range detailTools {
		r := c.detailToolRect(b, i)
		if r.X < b.X || r.X+r.Width > b.X+b.Width || r.Y <= 0 || r.Y >= b.Height {
			t.Fatalf("tool %d outside pane: %+v", i, r)
		}
		if i > 0 && r.X <= last {
			t.Fatalf("tool %d overlaps previous", i)
		}
		last = r.X + r.Width
	}
}

func TestAccountRowsIsolatedFromRealConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	c := testController()
	rows := c.accountRows()
	if len(rows) != 2 {
		t.Fatalf("expected the two static account actions, got %+v", rows)
	}
}

func TestRichBubbleGeometry(t *testing.T) {
	c := testController()
	c.store = matrix.NewStore()
	c.selected = "!r:example.org"
	c.messages["!r:example.org"] = []matrix.Message{
		{ID: "$1", RoomID: "!r:example.org", Sender: "@b:example.org", Body: "第一句", TS: 1000, Kind: "m.text"},
		{ID: "$2", RoomID: "!r:example.org", Sender: "@me:example.org", Body: "回复", TS: 2000,
			Kind: "m.text", ReplyTo: "$1", Edited: true, Reactions: map[string]int{"👍": 2}},
	}
	blocks, total := c.conversationBlocks(&painter{cfg: c.cfg}, c.frame.chatW)
	if len(blocks) != 3 { // date chip + two messages
		t.Fatalf("blocks: %d", len(blocks))
	}
	b := blocks[len(blocks)-1]
	if len(b.quote) == 0 || len(b.reactions) != 1 || b.bubbleH <= 0 {
		t.Fatalf("quote/reactions missing: %+v", b)
	}
	if total <= 0 {
		t.Fatal("total height must be positive")
	}
}
