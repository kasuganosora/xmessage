package panel

import (
	"os/exec"
	"regexp"
)

// Plain-text URLs in a bubble are highlighted and clickable. richPlain has
// already flattened formatted bodies to text, so this is the same detection
// for both plain and HTML-formatted messages.
var urlRe = regexp.MustCompile(`https?://[^\s<>"'（）【】]+`)

type linkSegment struct {
	Text string
	URL  string
}

func linkSegments(line string) []linkSegment {
	idx := urlRe.FindAllStringIndex(line, -1)
	if len(idx) == 0 {
		return []linkSegment{{Text: line}}
	}
	out := make([]linkSegment, 0, len(idx)*2+1)
	prev := 0
	for _, m := range idx {
		if m[0] > prev {
			out = append(out, linkSegment{Text: line[prev:m[0]]})
		}
		out = append(out, linkSegment{Text: line[m[0]:m[1]], URL: line[m[0]:m[1]]})
		prev = m[1]
	}
	if prev < len(line) {
		out = append(out, linkSegment{Text: line[prev:]})
	}
	return out
}

// richRunsFromLinks is the fallback for a line whose styled runs were not
// built by wrapStyled (for example a test-constructed convBlock).
func richRunsFromLinks(line string) []styledRun {
	out := make([]styledRun, 0, 3)
	for _, seg := range linkSegments(line) {
		st := stylePlain
		if seg.URL != "" {
			st = styleLink
		}
		out = append(out, styledRun{Text: seg.Text, Style: st, URL: seg.URL})
	}
	return out
}

// hitLink mirrors drawBubble's text geometry: it walks the same blocks, the
// same quote offset and the same line segments to find the URL under (x,y).
func (c *Controller) hitLink(x, y float32) string {
	p := &painter{cfg: c.cfg}
	blocks, total := c.conversationBlocks(p, c.frame.chatW)
	viewTop, viewH := c.conversationViewport()
	cy := viewTop + viewH - total + c.chatOff
	for i := range blocks {
		blk := &blocks[i]
		if cy+blk.h >= viewTop && cy <= viewTop+viewH && blk.msg != nil && !blk.system {
			by := cy
			if blk.showAuthor {
				by += 16
			}
			bx := c.frame.leftW + 16
			if blk.msg.Mine {
				bx = c.frame.leftW + c.frame.chatW - 16 - blk.bubbleW
			}
			quoteH := float32(0)
			if len(blk.quote) > 0 {
				quoteH = float32(len(blk.quote))*p.lineHeight(10) + 8
			}
			lh := p.lineHeight(msgFontSize)
			for li := range blk.lines {
				ly := by + 7 + quoteH + float32(li)*lh
				if y < ly || y > ly+lh {
					continue
				}
				lx := bx + 11
				segs := linkSegments(blk.lines[li])
				if li < len(blk.runs) && len(blk.runs[li]) > 0 {
					segs = make([]linkSegment, 0, len(blk.runs[li]))
					for _, run := range blk.runs[li] {
						segs = append(segs, linkSegment{Text: run.Text, URL: run.URL})
					}
				}
				for _, seg := range segs {
					w := p.measure(seg.Text, msgFontSize)
					if seg.URL != "" && x >= lx && x <= lx+w {
						return seg.URL
					}
					lx += w
				}
			}
		}
		cy += blk.h
	}
	return ""
}

// openURL hands a verified http(s) URL to the OS opener. It is passed as an
// argument (never through a shell), so message text cannot inject commands.
func openURL(u string) {
	var cmd *exec.Cmd
	switch {
	case fileExists("/usr/bin/open"):
		cmd = exec.Command("/usr/bin/open", u)
	case fileExists("/usr/bin/xdg-open"):
		cmd = exec.Command("/usr/bin/xdg-open", u)
	default:
		return
	}
	_ = cmd.Start()
}
