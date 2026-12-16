package panel

import (
	"strings"
	"testing"

	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

func TestInlineImageDocsOrderDedupeAndCap(t *testing.T) {
	body := `<img src="mxc://example.org/a" alt="a"/>` +
		`<img src="mxc://example.org/a" alt="a again"/>` +
		`<img src="mxc://example.org/b" alt="b"/>` +
		`<img src="https://example.org/not-mxc" alt="web"/>` +
		`<img src="mxc://example.org/c" alt="c"/>` +
		`<img src="mxc://example.org/d" alt="d"/>`
	got := inlineImageDocs(richDocFor(matrix.Message{
		Body: "fallback", Format: "org.matrix.custom.html", Formatted: body,
	}))
	want := []string{"mxc://example.org/a", "mxc://example.org/b", "mxc://example.org/c"}
	if len(got) != len(want) {
		t.Fatalf("inline images = %+v, want %d", got, len(want))
	}
	for i := range want {
		if got[i].URI != want[i] || got[i].Kind != "m.image" {
			t.Fatalf("inline[%d] = %+v, want %s", i, got[i], want[i])
		}
	}
}

func TestInlineImageBubbleGeometryAndDrawing(t *testing.T) {
	e := newHeadlessEnv(1280, 800)
	root, c, store := e.build(t)
	room := c.selected
	formatted := `<img src="mxc://example.org/one" alt="one"/>` +
		`<img src="mxc://example.org/two" alt="two"/>`
	store.AddDemoMessage(room, "@a:example.org", "text")
	e.frame(root, c)
	blocks, _ := c.conversationBlocks(&painter{cfg: c.cfg}, c.frame.chatW)
	baseline := blocks[len(blocks)-1].bubbleH
	c.messages[room][len(c.messages[room])-1].Format = "org.matrix.custom.html"
	c.messages[room][len(c.messages[room])-1].Formatted = formatted
	blocks, _ = c.conversationBlocks(&painter{cfg: c.cfg}, c.frame.chatW)
	b := blocks[len(blocks)-1]
	if len(b.inline) != 2 {
		t.Fatalf("inline = %+v", b.inline)
	}
	if b.bubbleH < baseline+2*(inlineImageH+6) || b.bubbleW < inlineImageW+22 {
		t.Fatalf("bubble did not grow for inline images: %+v", b)
	}
	p := &painter{cfg: c.cfg, buf: &render.CommandBuffer{}}
	c.drawBubble(p, &b, c.frame.leftW, 100, c.frame.chatW)
}

func TestInlineImageRectsStableAndHitTestable(t *testing.T) {
	e := newHeadlessEnv(1280, 800)
	root, c, store := e.build(t)
	room := c.selected
	store.AddDemoMessage(room, "@a:example.org", "text")
	e.frame(root, c)
	m := &c.messages[room][len(c.messages[room])-1]
	m.Format, m.Formatted = "org.matrix.custom.html", `<img src="mxc://example.org/one" alt="one"/>`
	p := &painter{cfg: c.cfg}
	blocks, total := c.conversationBlocks(p, c.frame.chatW)
	b := blocks[len(blocks)-1]
	viewTop, viewH := c.conversationViewport()
	cy := viewTop + viewH - total + c.chatOff
	for i := range blocks[:len(blocks)-1] {
		cy += blocks[i].h
	}
	bx := c.frame.leftW + 16
	if m.Mine {
		bx = c.frame.leftW + c.frame.chatW - 16 - b.bubbleW
	}
	if b.showAuthor {
		cy += 16
	}
	rects := inlineImageRects(p, &b, bx, cy)
	if len(rects) != 1 {
		t.Fatalf("rects = %+v", rects)
	}
	got := c.hitInlineImage(rects[0].X+10, rects[0].Y+10)
	if got != "mxc://example.org/one" {
		t.Fatalf("hitInlineImage = %q", got)
	}
	if c.hitInlineImage(rects[0].X-30, rects[0].Y+10) != "" {
		t.Fatal("hit outside the thumbnail")
	}
}

func TestInlineImageDocsIgnoresOtherLinks(t *testing.T) {
	doc := richDoc{Text: "link", URLs: map[int]string{0: "https://example.org"}}
	if got := inlineImageDocs(doc); len(got) != 0 {
		t.Fatalf("non-mxc link became an inline image: %+v", got)
	}
	if strings.Contains(doc.Text, "mxc://") {
		t.Fatal("fixture should not contain an mxc URI")
	}
}
