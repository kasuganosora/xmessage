package panel

import (
	"hash/fnv"
	"strings"
	"time"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/widget"
)

// Telegram-style palette. Every colour lives here so the panes cannot drift
// apart, and switching night mode is one swap of these values. The names
// follow Telegram Desktop's own theme keys (windowBg / msgOutBg / boxBg ...)
// so the dark values can be checked directly against the reference design.
type palette struct {
	page, sidebar, chat, detail        uimath.Color
	rail, modal, input, scrim          uimath.Color
	line, hover, selected              uimath.Color
	text, secondary, muted             uimath.Color
	accent, accentText, link, online   uimath.Color
	accentHover, accentActive          uimath.Color
	bubbleIn, bubbleOut, bubbleOutText uimath.Color
	badge, badgeMuted, badgeText       uimath.Color
	composer, composerBorder, dateChip uimath.Color
	divider                            uimath.Color
	// Nested surfaces: quotes, code, media cards, floating chips.
	quoteIn, quoteOut, codeBg, codeBlockBg uimath.Color
	mediaCard, mediaIcon, scrollbar        uimath.Color
	systemChip, toast, viewer              uimath.Color
}

// light is the *active* palette; setPalette swaps it at runtime so every
// surface keeps reading the same variable without threading a theme pointer
// through the drawing code.
var lightPalette = palette{
	accentHover:    uimath.ColorHex("#2B7FD6"),
	accentActive:   uimath.ColorHex("#276FBA"),
	page:           uimath.ColorHex("#FFFFFF"),
	sidebar:        uimath.ColorHex("#FFFFFF"),
	chat:           uimath.ColorHex("#EEF2F6"),
	detail:         uimath.ColorHex("#FFFFFF"),
	rail:           uimath.ColorHex("#F4F7FA"),
	modal:          uimath.ColorHex("#FFFFFF"),
	input:          uimath.ColorHex("#F1F3F5"),
	scrim:          uimath.RGBA(0, 0, 0, 0.35),
	line:           uimath.ColorHex("#E7EAED"),
	hover:          uimath.ColorHex("#F3F5F7"),
	selected:       uimath.ColorHex("#3390EC"),
	text:           uimath.ColorHex("#1B1D21"),
	secondary:      uimath.ColorHex("#6B7580"),
	muted:          uimath.ColorHex("#9AA4AE"),
	accent:         uimath.ColorHex("#3390EC"),
	accentText:     uimath.ColorHex("#FFFFFF"),
	link:           uimath.ColorHex("#2B7FD6"),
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
	quoteIn:        uimath.ColorHex("#E8F1FB"),
	quoteOut:       uimath.ColorHex("#2C7FD6"),
	codeBg:         uimath.ColorHex("#E7EAED"),
	codeBlockBg:    uimath.ColorHex("#D9E6F2"),
	mediaCard:      uimath.ColorHex("#E9F1F8"),
	mediaIcon:      uimath.ColorHex("#D5E4F1"),
	scrollbar:      uimath.ColorHex("#D5DCE2"),
	systemChip:     uimath.ColorHex("#DCE6EE"),
	toast:          uimath.ColorHex("#30363D"),
	viewer:         uimath.ColorHex("#1B2027"),
}

// Telegram "Night" theme, matched to the reference desktop screenshots:
// windowBg #17212B, msgInBg #182533, msgOutBg #2B5278, boxBg #212D3B.
var darkPalette = palette{
	page:           uimath.ColorHex("#17212B"),
	sidebar:        uimath.ColorHex("#17212B"),
	chat:           uimath.ColorHex("#0E1621"),
	detail:         uimath.ColorHex("#212D3B"),
	rail:           uimath.ColorHex("#101921"),
	modal:          uimath.ColorHex("#212D3B"),
	input:          uimath.ColorHex("#242F3D"),
	scrim:          uimath.RGBA(0, 0, 0, 0.55),
	line:           uimath.ColorHex("#253442"),
	hover:          uimath.ColorHex("#202B36"),
	selected:       uimath.ColorHex("#2B5278"),
	text:           uimath.ColorHex("#F1F5F9"),
	secondary:      uimath.ColorHex("#A1B2C1"),
	muted:          uimath.ColorHex("#708B9F"),
	accent:         uimath.ColorHex("#3390EC"),
	accentText:     uimath.ColorHex("#FFFFFF"),
	accentHover:    uimath.ColorHex("#4AA3F0"),
	accentActive:   uimath.ColorHex("#2B7FD6"),
	link:           uimath.ColorHex("#6AB3F3"),
	online:         uimath.ColorHex("#4CC38A"),
	bubbleIn:       uimath.ColorHex("#182533"),
	bubbleOut:      uimath.ColorHex("#2B5278"),
	bubbleOutText:  uimath.ColorHex("#FFFFFF"),
	badge:          uimath.ColorHex("#3390EC"),
	badgeMuted:     uimath.ColorHex("#4C6071"),
	badgeText:      uimath.ColorHex("#FFFFFF"),
	composer:       uimath.ColorHex("#17212B"),
	composerBorder: uimath.ColorHex("#242F3D"),
	dateChip:       uimath.ColorHex("#1B2B3A"),
	divider:        uimath.ColorHex("#253442"),
	quoteIn:        uimath.ColorHex("#22384B"),
	quoteOut:       uimath.ColorHex("#3A6288"),
	codeBg:         uimath.ColorHex("#22303D"),
	codeBlockBg:    uimath.ColorHex("#1E2C3A"),
	mediaCard:      uimath.ColorHex("#22303D"),
	mediaIcon:      uimath.ColorHex("#2B3C4C"),
	scrollbar:      uimath.ColorHex("#3A4B5C"),
	systemChip:     uimath.ColorHex("#1B2B3A"),
	toast:          uimath.ColorHex("#30363D"),
	viewer:         uimath.ColorHex("#0B131C"),
}

var light = darkPalette

func setPalette(name string) {
	if name == "light" {
		light = lightPalette
		return
	}
	light = darkPalette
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
	// Native Input / Button widgets read these directly; the custom surfaces
	// read `light`. Rounded, borderless inputs match Telegram's search and
	// composer fields instead of the library's default outlined box.
	cfg.BgColor = light.input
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
	cfg.BorderWidth = 0
	cfg.BorderRadius = 18
	cfg.MaskColor = light.scrim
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
