package matrix

import (
	"strings"
	"testing"
)

func TestMarkdownToMatrixPlainTextNeedsNoFormatting(t *testing.T) {
	body, formatted := MarkdownToMatrix("你好，纯文本一行\n第二行")
	if body != "你好，纯文本一行\n第二行" || formatted != "" {
		t.Fatalf("body=%q formatted=%q", body, formatted)
	}
}

func TestMarkdownToMatrixInlineStyles(t *testing.T) {
	body, formatted := MarkdownToMatrix("**粗** 和 *斜* 和 `代码` 和 [链接](https://example.org/x)")
	wantBody := "粗 和 斜 和 代码 和 链接"
	if body != wantBody {
		t.Fatalf("body = %q, want %q", body, wantBody)
	}
	for _, tag := range []string{"<strong>粗</strong>", "<em>斜</em>", "<code>代码</code>",
		`<a href="https://example.org/x">链接</a>`} {
		if !strings.Contains(formatted, tag) {
			t.Errorf("formatted missing %s: %s", tag, formatted)
		}
	}
}

func TestMarkdownToMatrixBlocks(t *testing.T) {
	src := "> 引用一行\n- 列表项\n| a | b |\n```\ncode & <tag>\n```"
	body, formatted := MarkdownToMatrix(src)
	for _, want := range []string{"> 引用一行", "- 列表项", "| a | b |", "code & <tag>"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q: %q", want, body)
		}
	}
	for _, tag := range []string{"&gt; 引用一行<br>", "- 列表项<br>", "| a | b |<br>",
		"<pre><code>", "code &amp; &lt;tag&gt;"} {
		if !strings.Contains(formatted, tag) {
			t.Errorf("formatted missing %s: %s", tag, formatted)
		}
	}
}

func TestMarkdownToMatrixEscapesHTML(t *testing.T) {
	_, formatted := MarkdownToMatrix("**<script>alert(1)</script>**")
	if strings.Contains(formatted, "<script") || !strings.Contains(formatted, "&lt;script&gt;") {
		t.Fatalf("unescaped HTML in formatted body: %s", formatted)
	}
	_, formatted = MarkdownToMatrix("[x](javascript:alert(1))")
	if strings.Contains(formatted, "<a ") {
		t.Fatalf("unsafe link became an anchor: %s", formatted)
	}
}

func TestQuoteFallbackHTMLAndAddFormatted(t *testing.T) {
	fallback := "> <@a:example.org> 原文\n> 第二行\n\n新回复"
	html := quoteFallbackHTML(fallback)
	if !strings.Contains(html, "<blockquote>") || !strings.Contains(html, "第二行") || strings.Contains(html, "新回复") {
		t.Fatalf("fallback html = %q", html)
	}
	c := AddFormatted(map[string]any{"msgtype": "m.text", "body": fallback}, html)
	if c["format"] != FormatHTML || c["formatted_body"] != html {
		t.Fatalf("content = %+v", c)
	}
	if len(AddFormatted(map[string]any{"body": "x"}, "")) != 1 {
		t.Fatal("empty formatted body added format fields")
	}
}
