package panel

import (
	"strings"
	"testing"

	"matrix-client/matrix"
)

func TestOverlayPaging(t *testing.T) {
	c := testController()
	c.ovKind = ovList
	c.ovRows = make([]overlayRow, 14)
	for i := range c.ovRows {
		c.ovRows[i] = overlayRow{Key: "hint", Label: "row " + itoa(i)}
	}
	if pages := c.overlayPages(); pages != 3 {
		t.Fatalf("pages = %d, want 3", pages)
	}
	if got := c.visibleOverlayRows(); len(got) != overlayRowsPerPage || got[0].Label != "row 0" {
		t.Fatalf("first page: %+v", got)
	}
	c.turnOverlayPage(1)
	if c.ovPage != 1 {
		t.Fatal("page did not advance")
	}
	if got := c.visibleOverlayRows(); len(got) != overlayRowsPerPage || got[0].Label != "row 6" {
		t.Fatalf("second page: %+v", got)
	}
	c.turnOverlayPage(9)
	if c.ovPage != 1 {
		t.Fatal("page advanced past the last page")
	}
	c.turnOverlayPage(-1)
	if c.ovPage != 0 {
		t.Fatal("page went below zero")
	}
	c.setOverlayRows([]overlayRow{{Key: "hint"}})
	if c.ovPage != 0 || c.overlayPages() != 1 {
		t.Fatal("setOverlayRows must reset paging")
	}
	// Menus are never paged: their height is computed from the row count.
	c.ovKind, c.ovRows = ovMenu, make([]overlayRow, 9)
	if c.overlayPages() != 1 || len(c.visibleOverlayRows()) != 9 {
		t.Fatal("context menu must render all rows")
	}
}

func TestLinkSegments(t *testing.T) {
	segs := linkSegments("see https://example.org/a and https://example.org/b now")
	if len(segs) != 5 {
		t.Fatalf("segments: %+v", segs)
	}
	var urls []string
	for _, s := range segs {
		if s.URL != "" {
			urls = append(urls, s.URL)
		}
	}
	if len(urls) != 2 || urls[0] != "https://example.org/a" || urls[1] != "https://example.org/b" {
		t.Fatalf("urls: %v", urls)
	}
	if got := linkSegments("plain text"); len(got) != 1 || got[0].URL != "" {
		t.Fatalf("plain line: %+v", got)
	}
}

func TestRoomRowsCoverSecondWave(t *testing.T) {
	c := testController()
	rows := c.rowsFor(ovRooms)
	want := []string{"room:find", "room:invites", "room:pinlist", "room:kick", "room:ban",
		"room:encryption", "room:profile", "room:presence", "room:topic", "room:members"}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.Key] {
			t.Fatalf("duplicate row %q", r.Key)
		}
		seen[r.Key] = true
	}
	for _, k := range want {
		if !seen[k] {
			t.Fatalf("missing room action %q", k)
		}
	}
	if c.overlayPages() == 1 {
		t.Fatal("room tools must be paged now that they exceed one sheet")
	}
}

func TestCryptoRowsIncludeWriteAndVerify(t *testing.T) {
	c := testController()
	c.store = matrix.NewStore()
	c.session = matrix.NewSession(nil, c.store)
	rows := c.cryptoRows()
	foundWrite, foundVerify := false, false
	for _, r := range rows {
		if r.Key == "crypto:backupwrite" {
			foundWrite = true
		}
		if strings.HasPrefix(r.Key, "crypto:verifydevice|") {
			foundVerify = true
		}
	}
	if !foundWrite || !foundVerify {
		t.Fatalf("crypto rows missing write/verify: %+v", rows)
	}
}

func TestPagedRowsStayInsideTheSheet(t *testing.T) {
	c := testController()
	c.ovKind, c.ovPage = ovList, 1
	c.ovRows = make([]overlayRow, 14)
	b := c.overlayBounds(c.width, c.height)
	rows := c.visibleOverlayRows()
	if len(rows) == 0 {
		t.Fatal("second page is empty")
	}
	for i := range rows {
		r := c.overlayRowRect(b, i)
		if r.Y+r.Height > b.Y+b.Height-16 {
			t.Fatalf("paged row %d overflows the sheet: %+v", i, r)
		}
	}
	// The paging buttons share the composer's button geometry.
	for i := 0; i < 2; i++ {
		r := c.overlayButtonRect(b, i)
		if r.X < b.X || r.X+r.Width > b.X+b.Width || r.Y+r.Height > b.Y+b.Height {
			t.Fatalf("paging button %d outside the sheet: %+v", i, r)
		}
	}
}

func TestDirectoryInputAndPageParsing(t *testing.T) {
	server, search := parseDirectoryInput("server=example.org  chat  rooms")
	if server != "example.org" || search != "chat rooms" {
		t.Fatalf("input = %q / %q", server, search)
	}
	if s, q := parseDirectoryInput("only keyword"); s != "" || q != "only keyword" {
		t.Fatalf("plain input = %q / %q", s, q)
	}
	srv, since := parseDirectoryPage("example.org|s123")
	if srv != "example.org" || since != "s123" {
		t.Fatalf("page = %q / %q", srv, since)
	}
	if srv, since = parseDirectoryPage("s123"); srv != "" || since != "s123" {
		t.Fatalf("legacy page = %q / %q", srv, since)
	}
}
