package panel

import (
	"hash/fnv"
	"strings"
	"time"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/widget"
)

// Telegram-style light palette. Every colour lives here so the three panes
// cannot drift apart, and a future dark theme is one swap of these values.
type palette struct {
	page, sidebar, chat, detail        uimath.Color
	line, hover, selected              uimath.Color
	text, secondary, muted             uimath.Color
	accent, accentText, online         uimath.Color
	accentHover, accentActive          uimath.Color
	bubbleIn, bubbleOut, bubbleOutText uimath.Color
	badge, badgeMuted, badgeText       uimath.Color
	composer, composerBorder, dateChip uimath.Color
	divider                            uimath.Color
}

// light is the *active* palette; setPalette swaps it at runtime so every
// surface keeps reading the same variable without threading a theme pointer
// through the drawing code. Defaults to light so headless frames stay stable.
var lightPalette = palette{
	accentHover:    uimath.ColorHex("#2B7FD6"),
	accentActive:   uimath.ColorHex("#276FBA"),
	page:           uimath.ColorHex("#FFFFFF"),
	sidebar:        uimath.ColorHex("#FFFFFF"),
	chat:           uimath.ColorHex("#EEF2F6"),
	detail:         uimath.ColorHex("#FFFFFF"),
	line:           uimath.ColorHex("#E7EAED"),
	hover:          uimath.ColorHex("#F3F5F7"),
	selected:       uimath.ColorHex("#3390EC"),
	text:           uimath.ColorHex("#1B1D21"),
	secondary:      uimath.ColorHex("#6B7580"),
	muted:          uimath.ColorHex("#9AA4AE"),
	accent:         uimath.ColorHex("#3390EC"),
	accentText:     uimath.ColorHex("#FFFFFF"),
	online:         uimath.ColorHex("#3AA76D"),
	bubbleIn:       uimath.ColorHex("#FFFFFF"),
	bubbleOut:      uimath.ColorHex("#3390EC"),
	bubbleOutText:  uimath.ColorHex("#FFFFFF"),
	badge:          uimath.ColorHex("#3390EC"),
	badgeMuted:     uimath.ColorHex("#C3CBCF"),
	badgeText:      uimath.ColorHex("#FFFFFF"),
	composer:       uimath.ColorHex("#FFFFFF"),
	composerBorder: uimath.ColorHex("#E3E8EC"),
	dateChip:       uimath.ColorHex("#7B8C99"),
	divider:        uimath.ColorHex("#E7EAED"),
}

var darkPalette = palette{
	page:           uimath.ColorHex("#1E242B"),
	sidebar:        uimath.ColorHex("#212932"),
	chat:           uimath.ColorHex("#172028"),
	detail:         uimath.ColorHex("#212932"),
	line:           uimath.ColorHex("#333D48"),
	hover:          uimath.ColorHex("#2C3742"),
	selected:       uimath.ColorHex("#3390EC"),
	text:           uimath.ColorHex("#EDF1F5"),
	secondary:      uimath.ColorHex("#A5B0BC"),
	muted:          uimath.ColorHex("#7B8794"),
	accent:         uimath.ColorHex("#3390EC"),
	accentText:     uimath.ColorHex("#FFFFFF"),
	accentHover:    uimath.ColorHex("#2B7FD6"),
	accentActive:   uimath.ColorHex("#276FBA"),
	online:         uimath.ColorHex("#4CC38A"),
	bubbleIn:       uimath.ColorHex("#2C3742"),
	bubbleOut:      uimath.ColorHex("#3390EC"),
	bubbleOutText:  uimath.ColorHex("#FFFFFF"),
	badge:          uimath.ColorHex("#3390EC"),
	badgeMuted:     uimath.ColorHex("#4C5763"),
	badgeText:      uimath.ColorHex("#FFFFFF"),
	composer:       uimath.ColorHex("#212932"),
	composerBorder: uimath.ColorHex("#39434F"),
	dateChip:       uimath.ColorHex("#9AA4AE"),
	divider:        uimath.ColorHex("#333D48"),
}

var light = lightPalette

func setPalette(name string) {
	if name == "dark" {
		light = darkPalette
		return
	}
	light = lightPalette
}

var avatarColors = []uimath.Color{
	uimath.ColorHex("#3390EC"), uimath.ColorHex("#E17076"),
	uimath.ColorHex("#58B957"), uimath.ColorHex("#F0A634"),
	uimath.ColorHex("#8A6BD1"), uimath.ColorHex("#42B7B0"),
	uimath.ColorHex("#D672B6"), uimath.ColorHex("#6C86D6"),
}

// avatarColor is a stable hash of the room ID: the same conversation always
// gets the same placeholder colour, exactly like Telegram's generated avatars.
func avatarColor(id string) uimath.Color {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	return avatarColors[int(h.Sum32())%len(avatarColors)]
}

// applyTheme points the shared widget.Config at our palette so Input/Button
// and our custom surfaces agree on the same foreground/background pairing.
func applyTheme(cfg *widget.Config) {
	cfg.BgColor = light.page
	cfg.TextColor = light.text
	cfg.TextSecondaryColor = light.secondary
	cfg.BorderColor = light.line
	cfg.PrimaryColor = light.accent
	cfg.HoverColor = light.accentHover
	cfg.ActiveColor = light.accentActive
	cfg.FocusBorderColor = light.accent
	cfg.ErrorColor = uimath.ColorHex("#E17076")
	cfg.SuccessColor = light.online
	cfg.DisabledColor = light.muted
	cfg.MaskColor = uimath.RGBA(0, 0, 0, 0.35)
}

// labelNow is the clock behind relative time labels. Visual tests pin it so
// golden screenshots stay byte-identical across runs and across days.
var labelNow = time.Now

func clockTime(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.UnixMilli(ts).Local().Format("15:04")
}

func listTime(ts int64) string {
	if ts <= 0 {
		return ""
	}
	t := time.UnixMilli(ts).Local()
	now := labelNow()
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04")
	}
	if now.Sub(t) < 7*24*time.Hour {
		return []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[int(t.Weekday())]
	}
	return t.Format("1/2")
}

func dateLabel(ts int64) string {
	t := time.UnixMilli(ts).Local()
	now := labelNow()
	if sameDay(t, now) {
		return "今天"
	}
	if sameDay(t, now.AddDate(0, 0, -1)) {
		return "昨天"
	}
	if t.Year() == now.Year() {
		return t.Format("1月2日")
	}
	return t.Format("2006年1月2日")
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

func formatCount(n int) string {
	if n >= 1000 {
		return strings.TrimSuffix(strings.TrimSuffix(
			formatFixed(float64(n)/1000, 1), "0"), ".") + "K"
	}
	if n > 99 {
		return "99+"
	}
	return itoa(n)
}

func formatFixed(v float64, digits int) string {
	// No strconv dependency in the drawing layer: badge text is small integers.
	if digits == 1 {
		return itoa(int(v*10)/10) + "." + itoa(int(v*10)%10)
	}
	return itoa(int(v))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
