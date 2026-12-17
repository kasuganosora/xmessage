package panel

import (
	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

// richPlain returns the flattened text of a formatted body. The styled
// counterpart (richDocFor) keeps the same text but also carries per-rune
// emphasis, so wrapping, drawing and link hit-testing cannot diverge.
func richPlain(m matrix.Message) string {
	return richDocFor(m).Text
}

// drawAvatar renders an mxc room/user avatar when its texture is ready and
// falls back to the deterministic initials circle while it loads.
func (c *Controller) drawAvatar(p *painter, x, y, size float32, uri, name string, fontSize float32) {
	if uri != "" {
		att := &matrix.Attachment{URI: uri, Kind: "m.image", MimeType: "image/png"}
		if tex := c.textureForURI(p, "avatar:"+uri, att, false); tex != render.InvalidTexture {
			p.buf.DrawImage(render.ImageCmd{
				Tint:    uimath.ColorWhite,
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
