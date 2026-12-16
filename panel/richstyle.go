package panel

import (
	"html"
	"strings"

	uimath "github.com/kasuganosora/ui/math"

	"matrix-client/matrix"
)

// Styled rich text. Matrix sends org.matrix.custom.html in formatted_body;
// the custom surface has a single font, so emphasis is expressed with colour,
// a code background and a quote bar rather than loading extra faces. The
// flattened text stays byte-identical to the previous plain renderer, so
// bubble geometry, link hit-testing and wrapping cannot diverge.

type richStyle uint8

const (
	stylePlain richStyle = iota
	styleBold
	styleItalic
	styleCode
	styleQuote
	styleLink
	styleListItem
	styleTableSep
	styleCodeBlock
)

type richSpan struct {
	Text  string
	Style richStyle
	URL   string
}

type styledRun struct {
	Text  string
	Style richStyle
	URL   string
}

type richDoc struct {
	Text   string
	Styles []richStyle // one entry per rune of Text
	URLs   map[int]string
}

func plainDoc(text string) richDoc {
	r := []rune(text)
	doc := richDoc{Text: text, Styles: make([]richStyle, len(r)), URLs: map[int]string{}}
	// Plain bodies have no HTML markup, but URLs are still clickable.
	for _, m := range urlRe.FindAllStringIndex(text, -1) {
		start := len([]rune(text[:m[0]]))
		end := len([]rune(text[:m[1]]))
		doc.URLs[start] = text[m[0]:m[1]]
		for i := start; i < end; i++ {
			doc.Styles[i] = styleLink
		}
	}
	return doc
}

// parseFormattedHTML is a deliberately small tokenizer: only the inline and
// block tags allowed by the Matrix HTML subset are interpreted, everything
// else is treated as text so a malformed body cannot inject drawing state.
func parseFormattedHTML(formatted string) []richSpan {
	var out []richSpan
	var tag strings.Builder
	var text strings.Builder
	bold, italic, code, quote := 0, 0, 0, 0
	codeBlock := 0
	link := ""
	inTag := false
	lineHasText := false

	flush := func() {
		if text.Len() == 0 {
			return
		}
		style := stylePlain
		switch {
		case codeBlock > 0:
			style = styleCodeBlock
		case code > 0:
			style = styleCode
		case bold > 0:
			style = styleBold
		case italic > 0:
			style = styleItalic
		case quote > 0:
			style = styleQuote
		case link != "":
			style = styleLink
		}
		out = append(out, richSpan{Text: html.UnescapeString(text.String()), Style: style, URL: link})
		lineHasText = true
		text.Reset()
	}
	newline := func() {
		flush()
		out = append(out, richSpan{Text: "\n"})
		lineHasText = false
	}
	newlineInQuote := func() {
		newline()
		out = append(out, richSpan{Text: "> ", Style: styleQuote})
		lineHasText = true
	}

	for _, r := range formatted {
		switch {
		case r == '<':
			flush()
			inTag = true
			tag.Reset()
		case r == '>':
			inTag = false
			name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(tag.String(), "/")))
			closing := strings.HasPrefix(strings.TrimSpace(tag.String()), "/")
			base := strings.Fields(name)[0]
			if len(strings.Fields(name)) == 0 {
				continue
			}
			switch {
			case strings.HasPrefix(base, "br"), base == "p", base == "div":
				if !closing || strings.HasPrefix(base, "br") {
					if quote > 0 && strings.HasPrefix(base, "br") {
						newlineInQuote()
					} else {
						newline()
					}
				}
			case base == "li":
				if !closing {
					newline()
					// Keep the bullet in the flattened text so it matches a
					// plain fallback body and the bubble's wrap geometry.
					out = append(out, richSpan{Text: "- ", Style: styleListItem})
					lineHasText = true
				}
			case base == "table" || base == "tr":
				if !closing {
					newline()
				} else if base == "tr" && lineHasText {
					out = append(out, richSpan{Text: " |", Style: styleTableSep})
				}
			case base == "td" || base == "th":
				if !closing {
					sep := " | "
					if !lineHasText {
						sep = "| "
					}
					out = append(out, richSpan{Text: sep, Style: styleTableSep})
					lineHasText = true
				}
			case base == "pre":
				if closing {
					if codeBlock > 0 {
						codeBlock--
					}
				} else {
					codeBlock++
					newline()
				}
			case base == "blockquote":
				if closing {
					if quote > 0 {
						quote--
					}
					lineHasText = false
					newline()
				} else {
					quote++
					newline()
					out = append(out, richSpan{Text: "> ", Style: styleQuote})
					lineHasText = true
				}
			case base == "img":
				alt := tagAttribute(tag.String(), "alt")
				label := "[图片]"
				if alt != "" {
					label = "[图片: " + alt + "]"
				}
				// Inline images become a clickable placeholder. mxc URIs never
				// reach the OS opener: clickChat routes them to the viewer.
				src := tagAttribute(tag.String(), "src")
				out = append(out, richSpan{Text: label, Style: styleItalic, URL: src})
			case base == "a" || base == "/a":
				flush()
				if closing {
					link = ""
				} else {
					link = safeLink(tagAttribute(tag.String(), "href"))
				}
			case base == "b" || base == "strong":
				if closing {
					if bold > 0 {
						bold--
					}
				} else {
					bold++
				}
			case base == "i" || base == "em":
				if closing {
					if italic > 0 {
						italic--
					}
				} else {
					italic++
				}
			case base == "code" || base == "pre":
				if closing {
					if code > 0 {
						code--
					}
				} else {
					code++
				}
			}
		case inTag:
			tag.WriteRune(r)
		default:
			text.WriteRune(r)
		}
	}
	flush()
	return out
}

func tagAttribute(tag, key string) string {
	fields := strings.Fields(tag)
	for _, f := range fields {
		if !strings.HasPrefix(f, key+"=") {
			continue
		}
		v := strings.TrimPrefix(f, key+"=")
		// Self-closing tags leave a trailing "/" after the quoted value.
		v = strings.TrimSuffix(v, "/")
		v = strings.Trim(v, `"'`)
		return html.UnescapeString(v)
	}
	return ""
}

// safeLink only allows http(s) targets; Matrix HTML may contain arbitrary
// mxc:// or matrix.to links that must not be handed to the OS opener.
func safeLink(u string) string {
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return ""
	}
	return u
}

// decorateBlockLine derives list, quote and table styles from plain-text
// prefixes. Composer Markdown emits those markers as text (rather than block
// tags) so formatted_body and body flatten to the same string; this restores
// the visual affordances without changing the text or its geometry.
func decorateBlockLine(line []richCell) []richCell {
	if len(line) >= 2 && line[0].s == stylePlain {
		if (line[0].r == '-' || line[0].r == '>') && line[1].r == ' ' {
			st := styleListItem
			if line[0].r == '>' {
				st = styleQuote
			}
			line[0].s, line[1].s = st, st
		}
	}
	for i := 0; i+2 < len(line); i++ {
		if line[i].r == ' ' && line[i+1].r == '|' && line[i+2].r == ' ' && line[i+1].s == stylePlain {
			line[i].s, line[i+1].s, line[i+2].s = styleTableSep, styleTableSep, styleTableSep
		}
	}
	return line
}

// normalizeRich mirrors richPlain's line cleanup while keeping the style of
// every rune that survives it.
type richCell struct {
	r rune
	s richStyle
	u string
}

func normalizeRich(spans []richSpan) richDoc {
	var cells []richCell
	for _, sp := range spans {
		for _, r := range sp.Text {
			cells = append(cells, richCell{r: r, s: sp.Style, u: sp.URL})
		}
	}
	var lines [][]richCell
	cur := []richCell{}
	for _, c := range cells {
		if c.r == '\n' {
			lines = append(lines, cur)
			cur = nil
			continue
		}
		cur = append(cur, c)
	}
	lines = append(lines, cur)
	var kept [][]richCell
	blank := false
	for _, line := range lines {
		for len(line) > 0 && (line[len(line)-1].r == ' ' || line[len(line)-1].r == '\t') {
			line = line[:len(line)-1]
		}
		if len(line) == 0 {
			if blank || len(kept) == 0 {
				continue
			}
			blank = true
		} else {
			blank = false
		}
		kept = append(kept, decorateBlockLine(line))
	}
	doc := richDoc{URLs: map[int]string{}}
	var b strings.Builder
	for i, line := range kept {
		if i > 0 {
			b.WriteRune('\n')
			doc.Styles = append(doc.Styles, stylePlain)
		}
		for _, c := range line {
			pos := len([]rune(b.String()))
			b.WriteRune(c.r)
			doc.Styles = append(doc.Styles, c.s)
			if c.u != "" {
				doc.URLs[pos] = c.u
			}
		}
	}
	doc.Text = strings.TrimSpace(b.String())
	// TrimSpace can only strip leading/trailing whitespace runes; keep the
	// style array aligned with the resulting rune count.
	r := []rune(doc.Text)
	if len(doc.Styles) > len(r) {
		doc.Styles = doc.Styles[:len(r)]
	}
	for len(doc.Styles) < len(r) {
		doc.Styles = append(doc.Styles, stylePlain)
	}
	for k := range doc.URLs {
		if k >= len(r) {
			delete(doc.URLs, k)
		}
	}
	return doc
}

func richDocFor(m matrix.Message) richDoc {
	if m.Format != "org.matrix.custom.html" || m.Formatted == "" {
		return plainDoc(m.Body)
	}
	return normalizeRich(parseFormattedHTML(m.Formatted))
}

// wrapStyled uses the exact greedy break points of painter.wrap and slices
// the style array at those points, so draw and hit-testing share one layout.
func wrapStyled(p *painter, doc richDoc, size, maxW float32) ([]string, [][]styledRun) {
	text := doc.Text
	if maxW <= 0 {
		return []string{text}, [][]styledRun{styleRuns(doc, 0, len([]rune(text)))}
	}
	var lines []string
	var out [][]styledRun
	offset := 0
	for _, para := range splitNewlines(text) {
		if para == "" {
			lines = append(lines, "")
			out = append(out, nil)
			offset++
			continue
		}
		pr := []rune(para)
		for i := 0; i < len(pr); {
			j := i + 1
			for j < len(pr) && p.measure(string(pr[i:j+1]), size) <= maxW {
				j++
			}
			lines = append(lines, string(pr[i:j]))
			out = append(out, styleRuns(doc, offset+i, offset+j))
			i = j
		}
		offset += len(pr) + 1
	}
	return lines, out
}

func styleRuns(doc richDoc, start, end int) []styledRun {
	if end <= start || start >= len(doc.Styles) {
		return []styledRun{}
	}
	if end > len(doc.Styles) {
		end = len(doc.Styles)
	}
	runes := []rune(doc.Text)
	if end > len(runes) {
		end = len(runes)
	}
	var out []styledRun
	var cur strings.Builder
	curStyle := doc.Styles[start]
	curURL := ""
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, styledRun{Text: cur.String(), Style: curStyle, URL: curURL})
			cur.Reset()
		}
	}
	for i := start; i < end; i++ {
		s := doc.Styles[i]
		u := ""
		if u2, ok := doc.URLs[i]; ok {
			u = u2
		}
		if s != curStyle || (u != "" && u != curURL) {
			flush()
			curStyle, curURL = s, u
		}
		if curURL == "" && u != "" {
			curURL = u
		}
		cur.WriteRune(runes[i])
	}
	flush()
	return out
}

func styleColor(s richStyle, mine bool) uimath.Color {
	if mine {
		// The outgoing bubble is blue: dark emphasis colours would vanish.
		switch s {
		case styleCode, styleCodeBlock:
			return uimath.ColorHex("#EAF4FF")
		case styleItalic, styleQuote, styleListItem, styleTableSep:
			return uimath.ColorHex("#D9ECFF")
		default:
			return light.bubbleOutText
		}
	}
	switch s {
	case styleCode, styleCodeBlock, styleLink:
		return light.accent
	case styleBold:
		return light.text
	case styleItalic, styleQuote, styleListItem, styleTableSep:
		return light.secondary
	default:
		return light.text
	}
}
