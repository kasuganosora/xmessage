package matrix

import (
	"html"
	"strings"
	"unicode/utf8"
)

// FormatHTML is the only format the client emits. The HTML below is restricted
// to the Matrix org.matrix.custom.html subset: no scripts, styles, images or
// arbitrary attributes can be produced from composer text.
const FormatHTML = "org.matrix.custom.html"

// MarkdownToMatrix converts a small Markdown subset into (plain body,
// formatted_body). The plain body keeps the visual text (including list and
// quote markers) so it matches what the HTML renderer flattens back to; an
// empty formatted_body means the text had no markup worth sending.
//
// Supported: **bold**, *italic*, `code`, [text](https://...), > quote,
// - list item, | table | cells |, ``` fenced code.
func MarkdownToMatrix(src string) (string, string) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(src, "\n")
	body := make([]string, 0, len(lines))
	out := make([]string, 0, len(lines))
	styled := false
	inCode := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if inCode {
				out = append(out, "</code></pre>")
				inCode = false
			} else {
				out = append(out, "<pre><code>")
				inCode = true
			}
			styled = true
			continue
		}
		if inCode {
			body = append(body, line)
			out = append(out, html.EscapeString(line)+"\n")
			continue
		}
		pl, hl, has := inlineMarkdown(line)
		styled = styled || has
		switch {
		case strings.HasPrefix(trimmed, "> "):
			// Block markers stay in both bodies as plain text; the renderer
			// derives their style from the prefix, so flattened HTML can never
			// diverge from the fallback body.
			pl, _, has = inlineMarkdown(strings.TrimPrefix(trimmed, "> "))
			styled = true
			body = append(body, "> "+pl)
			out = append(out, "&gt; "+html.EscapeString(pl)+"<br>")
		case strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* "):
			item := strings.TrimPrefix(trimmed, "- ")
			item = strings.TrimPrefix(item, "* ")
			pl, hl, has = inlineMarkdown(item)
			styled = true
			body = append(body, "- "+pl)
			out = append(out, "- "+hl+"<br>")
		case strings.HasPrefix(trimmed, "|") && strings.Count(trimmed, "|") >= 3:
			styled = true
			body = append(body, trimmed)
			out = append(out, html.EscapeString(trimmed)+"<br>")
		default:
			styled = styled || has
			body = append(body, pl)
			if hl != "" {
				out = append(out, hl)
			}
			out = append(out, "<br>")
		}
	}
	if inCode {
		out = append(out, "</code></pre>")
	}
	plain := strings.TrimSpace(strings.Join(body, "\n"))
	if !styled {
		return plain, ""
	}
	return plain, strings.TrimSuffix(strings.Join(out, ""), "<br>")
}

// inlineMarkdown strips inline markers and returns (plain, html, hadMarkup).
// Only http(s) links are turned into anchors; anything else stays plain text.
func inlineMarkdown(line string) (string, string, bool) {
	var plain, out strings.Builder
	styled := false
	for i := 0; i < len(line); {
		switch {
		case strings.HasPrefix(line[i:], "**"):
			if end := strings.Index(line[i+2:], "**"); end > 0 {
				inner := line[i+2 : i+2+end]
				p, h, _ := inlineMarkdown(inner)
				plain.WriteString(p)
				out.WriteString("<strong>" + h + "</strong>")
				styled = true
				i += end + 4
				continue
			}
		case strings.HasPrefix(line[i:], "`"):
			if end := strings.IndexByte(line[i+1:], '`'); end > 0 {
				inner := line[i+1 : i+1+end]
				plain.WriteString(inner)
				out.WriteString("<code>" + html.EscapeString(inner) + "</code>")
				styled = true
				i += end + 2
				continue
			}
		case line[i] == '[':
			if close := strings.IndexByte(line[i:], ']'); close > 0 {
				j := i + close
				if strings.HasPrefix(line[j+1:], "(") {
					if end := strings.IndexByte(line[j+2:], ')'); end > 0 {
						label, href := line[i+1:j], line[j+2:j+2+end]
						if strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "http://") {
							plain.WriteString(label)
							out.WriteString(`<a href="` + html.EscapeString(href) + `">` +
								html.EscapeString(label) + "</a>")
							styled = true
							i = j + end + 3
							continue
						}
					}
				}
			}
		case (line[i] == '*' || line[i] == '_') && !strings.HasPrefix(line[i:], "**"):
			mark := line[i]
			if end := strings.IndexByte(line[i+1:], mark); end > 0 {
				inner := line[i+1 : i+1+end]
				p, h, _ := inlineMarkdown(inner)
				plain.WriteString(p)
				out.WriteString("<em>" + h + "</em>")
				styled = true
				i += end + 2
				continue
			}
		}
		// Consume one rune so multi-byte text is never split mid-codepoint.
		_, size := utf8.DecodeRuneInString(line[i:])
		chunk := line[i : i+size]
		plain.WriteString(chunk)
		out.WriteString(html.EscapeString(chunk))
		i += size
	}
	return plain.String(), out.String(), styled
}

// quoteFallbackHTML converts the "> " prefix lines of a reply/thread fallback
// into a blockquote so formatted_body carries the same context as body.
func quoteFallbackHTML(body string) string {
	var lines []string
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "> ") {
			lines = append(lines, html.EscapeString(strings.TrimPrefix(line, "> ")))
			continue
		}
		if strings.TrimSpace(line) == "" && len(lines) > 0 {
			break
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "<blockquote>" + strings.Join(lines, "<br>") + "</blockquote>"
}

// AddFormatted attaches format/formatted_body to an m.text content map.
func AddFormatted(content map[string]any, formatted string) map[string]any {
	if formatted != "" {
		content["format"] = FormatHTML
		content["formatted_body"] = formatted
	}
	return content
}
