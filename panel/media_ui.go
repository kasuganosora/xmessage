package panel

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"strings"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

const maxTextures = 64

// drawMediaCard renders one attachment inside its bubble. Image thumbnails
// are decoded and uploaded on the render thread: the library's Backend is
// only safe to use during Draw, exactly like its Avatar widget.
func (c *Controller) drawMediaCard(p *painter, a *matrix.Attachment,
	x, y, w, metaTop float32) {
	if a == nil || w <= 0 {
		return
	}
	h := float32(mediaCardH)
	if y+h > metaTop-2 {
		h = metaTop - 2 - y
	}
	if h < 24 {
		return
	}
	p.rect(uimath.NewRect(x, y, w, h), light.mediaCard, 8, zFill)
	icon := uimath.NewRect(x+6, y+6, thumbSize-4, h-12)
	p.rect(icon, light.mediaIcon, 6, zFill)
	tex := c.thumbnailTexture(p, a)
	if tex != render.InvalidTexture {
		p.buf.DrawImage(render.ImageCmd{
			Tint:    uimath.ColorWhite,
			Texture: tex,
			DstRect: uimath.NewRect(icon.X, icon.Y, icon.Width, icon.Height),
			SrcRect: uimath.NewRect(0, 0, 1, 1),
			Corners: uimath.CornersAll(6),
		}, zText, 1)
	} else {
		label := "文件"
		if isImageAttachment(a) {
			label = "图"
		}
		p.text(label, icon.X+14, icon.Y+11, 14, 0, light.accent, zText)
	}
	name := a.Filename
	if name == "" {
		name = "附件"
	}
	tx := x + thumbSize + 8
	p.text(p.truncate(name, 12, w-thumbSize-20), tx, y+10, 12,
		w-thumbSize-20, light.text, zText)
	sub := humanSize(a.Size)
	if a.URI == "" {
		sub = "附件不可用"
	} else if len(a.EncryptedFile) > 0 {
		sub += " · 已加密 · 点击保存"
	} else {
		sub += " · 点击保存"
	}
	p.text(p.truncate(sub, 10, w-thumbSize-20), tx, y+29, 10,
		w-thumbSize-20, light.muted, zText)
}

func isImageAttachment(a *matrix.Attachment) bool {
	return a.Kind == "m.image" || strings.HasPrefix(a.MimeType, "image/")
}

func humanSize(n int64) string {
	switch {
	case n <= 0:
		return "未知大小"
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func thumbURI(a *matrix.Attachment) string {
	if a.ThumbnailURI != "" {
		return a.ThumbnailURI
	}
	return a.URI
}

// textureForURI consumes bytes downloaded by a background goroutine and
// creates the GPU texture once, or starts the fetch if nothing is in flight.
// The same bounded cache serves bubble thumbnails, the image viewer and room
// avatars; a decode failure is remembered so no frame re-downloads forever.
func (c *Controller) textureForURI(p *painter, key string, a *matrix.Attachment, thumbnail bool) render.TextureHandle {
	if key == "" || a == nil {
		return render.InvalidTexture
	}
	// Explicit previews still fetch; this switch only stops the automatic
	// thumbnail traffic generated while drawing a transcript.
	if thumbnail && !c.settings.MediaAutoDownload {
		return render.InvalidTexture
	}
	if tex := c.thumbs[key]; tex != render.InvalidTexture {
		return tex
	}
	c.thumbMu.Lock()
	if c.thumbFailed[key] {
		c.thumbMu.Unlock()
		return render.InvalidTexture
	}
	data, ready := c.thumbBytes[key]
	loading := c.thumbLoading[key]
	if !ready && !loading {
		c.thumbLoading[key] = true
	}
	c.thumbMu.Unlock()
	if !ready {
		if !loading && c.session != nil {
			go c.fetchBytes(key, a, thumbnail)
		}
		return render.InvalidTexture
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		c.thumbMu.Lock()
		delete(c.thumbBytes, key)
		delete(c.thumbLoading, key)
		c.thumbFailed[key] = true
		c.thumbMu.Unlock()
		return render.InvalidTexture
	}
	if p.cfg == nil || p.cfg.Backend == nil {
		return render.InvalidTexture
	}
	rgba := image.NewRGBA(image.Rect(0, 0, decoded.Bounds().Dx(), decoded.Bounds().Dy()))
	draw.Draw(rgba, rgba.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	// The image pipeline ignores ImageCmd.Corners, so avatars are masked in
	// the decoded pixels instead. Premultiplying RGB too avoids a dark fringe
	// at the antialiased edge when the backend blends with its background.
	if strings.HasPrefix(key, "avatar:") {
		maskCircle(rgba)
	}
	tex, err := p.cfg.Backend.CreateTexture(render.TextureDesc{
		Width: rgba.Bounds().Dx(), Height: rgba.Bounds().Dy(),
		Format: render.TextureFormatRGBA8, Filter: render.TextureFilterLinear,
	})
	if err != nil {
		return render.InvalidTexture
	}
	if err := p.cfg.Backend.UpdateTexture(tex,
		uimath.NewRect(0, 0, float32(rgba.Bounds().Dx()), float32(rgba.Bounds().Dy())), rgba.Pix); err != nil {
		p.cfg.Backend.DestroyTexture(tex)
		return render.InvalidTexture
	}
	c.thumbs[key] = tex
	c.thumbOrder = append(c.thumbOrder, key)
	for len(c.thumbOrder) > maxTextures {
		oldest := c.thumbOrder[0]
		c.thumbOrder = c.thumbOrder[1:]
		if old := c.thumbs[oldest]; old != render.InvalidTexture {
			p.cfg.Backend.DestroyTexture(old)
			delete(c.thumbs, oldest)
		}
	}
	return tex
}

func (c *Controller) thumbnailTexture(p *painter, a *matrix.Attachment) render.TextureHandle {
	if a == nil || !isImageAttachment(a) {
		return render.InvalidTexture
	}
	return c.textureForURI(p, thumbURI(a), a, true)
}

// textureFor serves the image viewer: full=true decodes the original file,
// while the bubble path always uses the smaller thumbnail payload.
func (c *Controller) textureFor(a *matrix.Attachment, full bool, p *painter) render.TextureHandle {
	if a == nil || !isImageAttachment(a) {
		return render.InvalidTexture
	}
	key := thumbURI(a)
	if full {
		if a.URI == "" {
			return render.InvalidTexture
		}
		key = "full:" + a.URI
	}
	return c.textureForURI(p, key, a, !full)
}

func (c *Controller) fetchBytes(key string, a *matrix.Attachment, thumbnail bool) {
	var data []byte
	if c.session != nil {
		thumb := thumbnail && a.ThumbnailURI != ""
		got, _, err := c.session.FetchAttachment(c.ctx, matrix.Message{Attachment: a}, thumb)
		if err == nil {
			data = got
		}
	}
	c.thumbMu.Lock()
	if len(data) > 0 {
		c.thumbBytes[key] = data
	}
	c.thumbLoading[key] = false
	if len(data) == 0 {
		c.thumbFailed[key] = true
	}
	c.thumbMu.Unlock()
	c.tree.MarkDirty(c.tree.Root())
}

// hitBubble maps a click back to the message whose card/bubble was drawn at
// that point. It uses the same block geometry as drawing and scrolling.
func (c *Controller) hitBubble(x, y float32) *matrix.Message {
	viewTop, viewH := c.conversationViewport()
	if y < viewTop || y > viewTop+viewH {
		return nil
	}
	blocks, total := c.conversationBlocks(&painter{cfg: c.cfg}, c.frame.chatW)
	cy := viewTop + viewH - total + c.chatOff
	for i := range blocks {
		blk := &blocks[i]
		if cy+blk.h < viewTop || cy > viewTop+viewH {
			cy += blk.h
			continue
		}
		if blk.msg != nil && !blk.system && y >= cy && y <= cy+blk.bubbleH {
			bx := c.frame.leftW + 16
			if blk.msg.Mine {
				bx = c.frame.leftW + c.frame.chatW - 16 - blk.bubbleW
			}
			if x >= bx && x <= bx+blk.bubbleW {
				return blk.msg
			}
		}
		cy += blk.h
	}
	return nil
}

func (c *Controller) downloadAttachment(m matrix.Message) {
	if c.session == nil {
		c.showToast("演示模式不能下载附件")
		return
	}
	if m.Attachment == nil || m.Attachment.URI == "" {
		c.showToast("附件不可用")
		return
	}
	c.showToast("正在下载附件…")
	go func() {
		data, _, err := c.session.FetchAttachment(c.ctx, m, false)
		if err != nil {
			c.toastAsync("下载失败：" + err.Error())
			return
		}
		name := m.Attachment.Filename
		if name == "" {
			name = "attachment"
		}
		path, err := downloadTarget(name)
		if err != nil {
			c.toastAsync("保存失败：" + err.Error())
			return
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			c.toastAsync("保存失败：" + err.Error())
			return
		}
		c.toastAsync("已保存：" + path)
	}()
}

// maskCircle fades the pixels outside a centred circle to transparent with a
// one-pixel antialiased edge. It is applied to avatar textures only; message
// thumbnails keep their rectangular shape.
func maskCircle(img *image.RGBA) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return
	}
	cx, cy := float64(w)/2, float64(h)/2
	r := cx
	if cy < r {
		r = cy
	}
	if r <= 0 {
		return
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx := (float64(x) + 0.5 - cx) / r
			dy := (float64(y) + 0.5 - cy) / r
			d := math.Sqrt(dx*dx + dy*dy)
			coverage := (1 - d) * r
			if coverage >= 1 {
				continue
			}
			if coverage < 0 {
				coverage = 0
			}
			i := img.PixOffset(x, y)
			for ch := 0; ch < 4; ch++ {
				img.Pix[i+ch] = uint8(float64(img.Pix[i+ch]) * coverage)
			}
		}
	}
}
