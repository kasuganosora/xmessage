package panel

import (
	"math"

	uimath "github.com/kasuganosora/ui/math"
)

// drawLinearIcon draws Telegram-style stroked icons in a 24x24 viewBox. It
// uses the ui library's CmdTriangles path stroker, so diagonal lines, circles
// and arcs are real geometry instead of stacked rectangles.
func drawLinearIcon(p *painter, kind string, x, y, size float32, color uimath.Color) {
	s := size / 24
	pt := func(px, py float32) uimath.Vec2 { return uimath.NewVec2(x+px*s, y+py*s) }
	line := func(coords ...float32) {
		pts := make([]uimath.Vec2, 0, len(coords)/2)
		for i := 0; i+1 < len(coords); i += 2 {
			pts = append(pts, pt(coords[i], coords[i+1]))
		}
		p.polyline(pts, 1.7*s, color, zText)
	}
	circle := func(cx, cy, r float32) {
		pts := make([]uimath.Vec2, 0, 17)
		for i := 0; i <= 16; i++ {
			a := float64(i) * 2 * math.Pi / 16
			pts = append(pts, pt(cx+float32(math.Cos(a))*r, cy+float32(math.Sin(a))*r))
		}
		p.polyline(pts, 1.7*s, color, zText)
	}
	dot := func(cx, cy float32) {
		p.rect(uimath.NewRect(x+(cx-0.9)*s, y+(cy-0.9)*s, 1.8*s, 1.8*s), color, 0.9*s, zText)
	}

	switch kind {
	case "chatsFilled": // selected rail item: solid blue speech bubble
		p.rect(uimath.NewRect(x+3*s, y+3*s, 18*s, 14*s), color, 7*s, zFill)
		p.triangle(pt(6, 14), pt(5, 21), pt(11, 17), color, zText)
		for _, bar := range [][4]float32{{7, 8, 10, 1.8}, {7, 12, 7, 1.8}} {
			o := pt(bar[0], bar[1])
			p.rect(uimath.NewRect(o.X, o.Y, bar[2]*s, bar[3]*s), light.rail, 0.9*s, zFill)
		}
	case "chats", "notify": // speech bubble with a tail
		line(5, 4, 19, 4, 21, 6, 21, 15, 19, 17, 9, 17,
			4, 21, 4, 17, 3, 16, 3, 6, 5, 4)
		line(7, 9, 17, 9)
		line(7, 13, 14, 13)
	case "search":
		circle(10, 10, 7)
		line(15, 15, 21, 21)
	case "rooms":
		circle(12, 7, 3.2)
		circle(5, 11, 2.4)
		circle(19, 11, 2.4)
		line(2, 20, 2, 18, 4, 16, 8, 16)
		line(16, 16, 20, 16, 22, 18, 22, 20)
		line(8, 20, 8, 17, 10, 15, 14, 15, 16, 17, 16, 20)
	case "accounts":
		circle(12, 8, 4)
		line(4, 21, 4, 19, 6, 16, 10, 15, 14, 15, 18, 16, 20, 19, 20, 21)
	case "settings": // cog: hub, outer ring and eight teeth
		circle(12, 12, 3.2)
		circle(12, 12, 7.2)
		for i := 0; i < 8; i++ {
			a := float64(i) * math.Pi / 4
			dx, dy := float32(math.Cos(a)), float32(math.Sin(a))
			line(12+dx*7.2, 12+dy*7.2, 12+dx*10, 12+dy*10)
		}
	case "moon": // crescent for the night-mode row
		a := []uimath.Vec2{}
		for i := 0; i <= 14; i++ {
			t := float64(i) * math.Pi * 1.35 / 14
			a = append(a, pt(14-8*float32(math.Cos(t)), 12-8*float32(math.Sin(t))))
		}
		p.polyline(a, 1.7*s, color, zText)
		line(11, 4, 5, 8, 4, 12, 11, 20)
	case "panel": // sidebar toggle
		line(2, 3, 16, 3, 16, 17, 2, 17, 2, 3)
		line(11, 3, 11, 17)
	case "more":
		dot(6, 4)
		dot(6, 10)
		dot(6, 16)
	case "clip": // paperclip
		line(9, 3, 9, 17, 7, 20, 5, 20, 3, 18, 3, 8,
			19, 8, 19, 16, 17, 19, 13, 19)
		line(7, 12, 15, 12)
	case "emoji":
		circle(12, 12, 9)
		dot(9, 9.5)
		dot(15, 9.5)
		line(8, 14.5, 10, 16.5, 14, 16.5, 16, 14.5)
	case "mic":
		line(9, 3, 15, 3, 16.5, 5, 16.5, 12, 15, 14, 9, 14,
			7.5, 12, 7.5, 5, 9, 3)
		line(5, 11, 5, 13, 7, 15, 12, 15.5, 17, 15, 19, 13, 19, 11)
		line(12, 15.5, 12, 20)
		line(8, 20, 16, 20)
	case "send": // paper plane, drawn on a filled accent disc by the caller
		line(5, 12, 19, 5, 15, 19, 12, 14, 5, 12)
		line(12, 14, 19, 5)
	case "speakerOff":
		line(4, 9, 8, 9, 12, 5, 12, 19, 8, 15, 4, 15, 4, 9)
		line(16, 9, 21, 15)
		line(21, 9, 16, 15)
	case "crypto": // shield
		line(12, 2, 20, 5, 20, 12, 18, 18, 12, 22,
			6, 18, 4, 12, 4, 5, 12, 2)
		line(9, 12, 11.5, 15, 16, 9)
	case "cryptoDevice", "folder":
		line(3, 7, 9, 7, 11, 9, 21, 9, 21, 19, 3, 19, 3, 7)
		line(3, 13, 21, 13)
	case "mute", "bellOff": // muted bell with a strike
		line(5, 17, 8, 17, 12, 5, 16, 17, 19, 17)
		line(10, 20, 14, 20)
		line(3, 3, 21, 21)
	case "manage", "sliders": // three slider tracks with knobs
		for i, cy := range []float32{7, 12, 17} {
			line(3, cy, 21, cy)
			kx := []float32{15, 8, 17}[i]
			circle(kx, cy, 1.8)
		}
	case "video": // video-chat / waveform bars
		line(5, 12, 5, 14)
		line(9, 8, 9, 18)
		line(13, 4, 13, 20)
		line(17, 8, 17, 18)
		line(21, 12, 21, 14)
	case "moreTile":
		dot(6, 12)
		dot(12, 12)
		dot(18, 12)
	case "photos": // framed picture with a mountain and sun
		line(3, 4, 21, 4, 21, 20, 3, 20, 3, 4)
		circle(8, 9, 1.6)
		line(4, 17, 10, 11, 14, 15, 17, 13, 20, 17)
	case "file": // document with a folded corner
		line(6, 3, 15, 3, 19, 7, 19, 21, 6, 21, 6, 3)
		line(15, 3, 15, 7, 19, 7)
		line(9, 12, 16, 12)
		line(9, 16, 16, 16)
	case "links": // two chain links
		line(9, 9, 15, 15)
		line(7, 7, 5, 9, 5, 13, 9, 17, 13, 17, 17, 13, 17, 9, 15, 7)
		line(13, 13, 15, 11, 19, 15, 19, 19, 15, 19)
	case "members": // two people
		circle(9, 8, 3.2)
		circle(17, 9, 2.4)
		line(3, 20, 3, 18, 5, 15, 9, 14, 13, 14, 15, 17, 15, 20)
		line(16, 14, 19, 14, 21, 16, 21, 20)
	case "add": // add-person
		circle(9, 8, 3.4)
		line(3, 20, 3, 18, 5, 15, 9, 14, 13, 14, 15, 17, 15, 20)
		line(19, 5, 19, 13)
		line(15, 9, 23, 9)
	case "pins": // pin
		line(9, 3, 15, 3, 17, 5, 17, 11, 15, 13, 9, 13, 7, 11, 7, 5, 9, 3)
		line(12, 13, 12, 21)
		line(8, 9, 16, 9)
	default:
		circle(12, 12, 8)
		line(8, 12, 16, 12)
	}
}
