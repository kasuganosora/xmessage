package panel

import (
	"strings"
	"testing"

	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

func TestParseFormattedHTMLStyles(t *testing.T) {
	htmlBody := `<p>Hello <b>world</b> and <i>italic</i><br/><code>snippet</code></p>` +
		`<blockquote>quoted &amp; more</blockquote>` +
		`<p><a href="https://example.org/a">link</a> <img src="mxc://example.org/x" alt="pic"/></p>`
	spans := parseFormattedHTML(htmlBody)
	joined := ""
	for _, sp := range spans {
		joined += sp.Text
	}
	for _, want := range []string{"Hello ", "world", "italic", "snippet", "> ", "quoted & more", "link", "[图片: pic]"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
	styles := map[string]richStyle{}
	urls := map[string]string{}
	for _, sp := range spans {
		if sp.Text == "world" {
			styles["bold"] = sp.Style
		}
		if sp.Text == "italic" {
			styles["italic"] = sp.Style
		}
		if sp.Text == "snippet" {
			styles["code"] = sp.Style
		}
		if sp.Text == "link" {
			urls["link"] = sp.URL
		}
	}
	if styles["bold"] != styleBold || styles["italic"] != styleItalic || styles["code"] != styleCode {
		t.Fatalf("styles = %+v", styles)
	}
	if urls["link"] != "https://example.org/a" {
		t.Fatalf("link = %q", urls["link"])
	}
	if got := safeLink("mxc://example.org/x"); got != "" {
		t.Fatalf("mxc link must not reach the OS opener: %q", got)
	}
}

func TestRichDocTextMatchesPlainRenderer(t *testing.T) {
	m := matrix.Message{
		Body: "fallback", Format: "org.matrix.custom.html",
		Formatted: "<p>Hello <b>world</b><br/>second &amp; <a href=\"https://example.org\">link</a></p>",
	}
	doc := richDocFor(m)
	if doc.Text != richPlain(m) {
		t.Fatalf("text mismatch: %q vs %q", doc.Text, richPlain(m))
	}
	if len(doc.Styles) != len([]rune(doc.Text)) {
		t.Fatalf("styles = %d runes, text = %d", len(doc.Styles), len([]rune(doc.Text)))
	}
	if !strings.Contains(doc.Text, "Hello world") || !strings.Contains(doc.Text, "second & link") {
		t.Fatalf("flattened = %q", doc.Text)
	}
	// The link's first rune must carry both styleLink and its URL.
	pos := strings.Index(doc.Text, "link")
	if pos < 0 {
		t.Fatal("link text missing")
	}
	idx := len([]rune(doc.Text[:pos]))
	if doc.Styles[idx] != styleLink || doc.URLs[idx] != "https://example.org" {
		t.Fatalf("link style = %v / %q", doc.Styles[idx], doc.URLs[idx])
	}
}

func TestWrapStyledKeepsGeometryAndStyles(t *testing.T) {
	c := testController()
	p := &painter{cfg: c.cfg, buf: &render.CommandBuffer{}}
	m := matrix.Message{
		Body: "x", Format: "org.matrix.custom.html",
		Formatted: "<p>alpha <b>beta gamma</b> delta <code>code</code></p>",
	}
	doc := richDocFor(m)
	lines, runs := wrapStyled(p, doc, msgFontSize, 120)
	plain := p.wrap(richPlain(m), msgFontSize, 120)
	if len(lines) != len(plain) || len(runs) != len(lines) {
		t.Fatalf("lines = %d / %d, plain = %d", len(lines), len(runs), len(plain))
	}
	for i := range lines {
		if lines[i] != plain[i] {
			t.Fatalf("line %d = %q, want %q", i, lines[i], plain[i])
		}
		joined := ""
		for _, r := range runs[i] {
			joined += r.Text
		}
		if joined != lines[i] {
			t.Fatalf("runs for line %d = %q, want %q", i, joined, lines[i])
		}
	}
	foundCode, foundBold := false, false
	for _, line := range runs {
		for _, r := range line {
			if r.Style == styleCode {
				foundCode = true
			}
			if r.Style == styleBold {
				foundBold = true
			}
		}
	}
	if !foundCode || !foundBold {
		t.Fatalf("style runs lost: %+v", runs)
	}
}

func TestPlainDocLinksAreClickable(t *testing.T) {
	doc := plainDoc("see https://example.org/a now")
	if len(doc.Styles) != len([]rune(doc.Text)) {
		t.Fatal("style array not aligned")
	}
	pos := strings.Index(doc.Text, "https")
	for i := pos; i < pos+len("https://example.org/a"); i++ {
		if doc.Styles[i] != styleLink {
			t.Fatalf("rune %d not styled as link", i)
		}
	}
	if doc.URLs[pos] != "https://example.org/a" {
		t.Fatalf("url = %q", doc.URLs[pos])
	}
	if got := richRunsFromLinks("go https://example.org/a"); got[1].Style != styleLink {
		t.Fatalf("fallback runs = %+v", got)
	}
}

func TestFormattedBlocksAndInlineImage(t *testing.T) {
	htmlBody := `<ul><li>一</li><li>二</li></ul>` +
		`<table><tr><td>a</td><td>b</td></tr></table>` +
		`<pre><code>code</code></pre>` +
		`<img src="mxc://example.org/x" alt="pic"/>`
	m := matrix.Message{Body: "fallback", Format: "org.matrix.custom.html", Formatted: htmlBody}
	doc := richDocFor(m)
	for _, want := range []string{"- 一", "- 二", "| a | b |", "code", "[图片: pic]"} {
		if !strings.Contains(doc.Text, want) {
			t.Errorf("flattened text missing %q: %q", want, doc.Text)
		}
	}
	seen := map[richStyle]bool{}
	for _, st := range doc.Styles {
		seen[st] = true
	}
	for _, st := range []richStyle{styleListItem, styleTableSep, styleCodeBlock} {
		if !seen[st] {
			t.Errorf("style %d never rendered", st)
		}
	}
	idx := len([]rune(doc.Text[:strings.Index(doc.Text, "[图片")]))
	if doc.URLs[idx] != "mxc://example.org/x" {
		t.Errorf("inline image URL = %q", doc.URLs[idx])
	}
}

func TestComposerMarkdownMatchesFlattenedHTML(t *testing.T) {
	for _, src := range []string{
		"**粗** 和 *斜* 和 `代码`",
		"- 一\n- 二",
		"> 引用\n> 第二行",
		"| a | b |\n| c | d |",
		"```\ncode line\n```",
	} {
		body, formatted := matrix.MarkdownToMatrix(src)
		if formatted == "" {
			t.Errorf("no formatting produced for %q", src)
			continue
		}
		doc := richDocFor(matrix.Message{Body: body,
			Format: matrix.FormatHTML, Formatted: formatted})
		if doc.Text != body {
			t.Errorf("source %q: body=%q flattened=%q", src, body, doc.Text)
		}
	}
}
