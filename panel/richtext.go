package panel

import (
	"html"
	"strings"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

// richPlain converts the org.matrix.custom.html body into readable plain
// text. The custom surface has one font and one colour per text run, so
// formatting is deliberately flattened: tags are dropped, <br> and block
// ends become newlines, and entities are decoded. The raw body stays as a
// fallback for clients that do not send formatted_body.
func richPlain(m matrix.Message) string {
	if m.Format != "org.matrix.custom.html" || m.Formatted == "" {
		return m.Body
	}
	var b strings.Builder
	var tag strings.Builder
	inTag := false
	for _, r := range m.Formatted {
		switch {
		case r == '<':
			inTag = true
			tag.Reset()
		case r == '>':
			inTag = false
			name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(tag.String(), "/")))
			if strings.HasPrefix(name, "br") || strings.HasPrefix(name, "p") ||
				strings.HasPrefix(name, "div") || strings.HasPrefix(name, "li") {
				b.WriteRune('\n')
			}
		case inTag:
			tag.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	text := html.UnescapeString(b.String())
	text = strings.ReplaceAll(text, "\r\n", "\n")
	// Collapse the blank lines produced by block tags, but keep intentional
	// paragraph breaks so quoted/formatted replies stay readable.
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	blank := false
	for _, line := range lines {
		line = strings.TrimRight(line, " \t")
		if line == "" {
			if blank || len(out) == 0 {
				continue
			}
			blank = true
		} else {
			blank = false
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// drawAvatar renders an mxc room/user avatar when its texture is ready and
// falls back to the deterministic initials circle while it loads.
func (c *Controller) drawAvatar(p *painter, x, y, size float32, uri, name string, fontSize float32) {
	if uri != "" {
		att := &matrix.Attachment{URI: uri, Kind: "m.image", MimeType: "image/png"}
		if tex := c.textureForURI(p, "avatar:"+uri, att, false); tex != render.InvalidTexture {
			p.buf.DrawImage(render.ImageCmd{
				Texture: tex,
				DstRect: uimath.NewRect(x, y, size, size),
				SrcRect: uimath.NewRect(0, 0, 1, 1),
				Corners: uimath.CornersAll(size / 2),
			}, zFill, 1)
			return
		}
	}
	p.circle(x, y, size, avatarColor(name), matrix.Initials(name), fontSize)
}
