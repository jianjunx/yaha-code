// Package design holds the app's visual language. It is a direct port of
// Beautiful UI's tokens (beautifului.dev) into MyGo: the same cool neutral
// palette, one vivid blue accent, hairline borders with layered shadows,
// Inter + JetBrains Mono, and short eased transitions.
//
// The palette comes in two modes that share every name: light, which is
// Beautiful UI's :root, and dark, the same cool grays turned down with the
// accent lifted a step so it still reads on a dark ground. SetMode swaps the
// tokens in place before a frame builds, so call sites never care which one
// is on.
package design

import (
	"fmt"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// Family names registered from the bundled fonts.
const (
	Sans = "Inter"
	Mono = "JetBrains Mono"
)

// PaneScrollbar places the thumb against the pane divider.
var PaneScrollbar = ui.ScrollbarStyle{TrackWidth: 6, ThumbWidth: 6}

// palette is every color the app paints with, in one appearance. The light
// values are Beautiful UI's :root; the dark ones keep the same relationships
// (ground < page < surface < raised) at the other end of the ramp.
// Palette is one appearance's colors.
type Palette struct {
	Page       ui.Color // window / page
	Ground     ui.Color // striped page ground
	Canvas     ui.Color // recessed area: diff view, chips behind a page
	Surface    ui.Color // cards, composer, popovers, sidebar
	SurfaceHi  ui.Color // a card under the pointer
	Elevated   ui.Color // a control lifted off a surface
	Inset      ui.Color // soft inset fields
	Hover      ui.Color // hover
	Hover2     ui.Color // pressed / active
	Field      ui.Color // filled chips, selected rows
	Ink        ui.Color // primary text
	Ink2       ui.Color // secondary text
	Ink3       ui.Color // tertiary text
	Line       ui.Color // hairline
	LineStrong ui.Color
	LineSoft   ui.Color
	GridLine   ui.Color
	Stripe     ui.Color // the diagonal rule on the ground
	StripeBg   ui.Color

	Accent        ui.Color
	AccentHover   ui.Color
	AccentPressed ui.Color
	AccentInk     ui.Color // accent-colored text on a tint
	AccentTint    ui.Color
	OnAccent      ui.Color // text on the accent

	Green      ui.Color
	GreenInk   ui.Color
	GreenTint  ui.Color
	Orange     ui.Color
	OrangeInk  ui.Color
	OrangeTint ui.Color
	Red        ui.Color
	RedInk     ui.Color
	RedTint    ui.Color
	RedLine    ui.Color
	Purple     ui.Color
	PurpleTint ui.Color
	Teal       ui.Color
	TealTint   ui.Color

	// Bubble is the user's message bubble, CodeInk the inline code color,
	// Term* the terminal drawer: its ground, its tab strip, the tab on
	// screen, and the text it prints.
	Bubble    ui.Color
	CodeInk   ui.Color
	TermBg    ui.Color
	TermBar   ui.Color
	TermTab   ui.Color
	TermInk   ui.Color
	TermInk2  ui.Color
	TermLine  ui.Color
	TermHover ui.Color

	TooltipBg     ui.Color
	TooltipFg     ui.Color
	TooltipMuted  ui.Color
	TooltipBorder ui.Color
}

var lightPalette = Palette{
	Page:       ui.Hex("#fafafb"),
	Ground:     ui.Hex("#f7f7f8"),
	Canvas:     ui.Hex("#f1f2f3"),
	Surface:    ui.Hex("#ffffff"),
	SurfaceHi:  ui.Hex("#fcfcfd"),
	Elevated:   ui.Hex("#ffffff"),
	Inset:      ui.Hex("#f7f8f9"),
	Hover:      ui.Hex("#f4f5f6"),
	Hover2:     ui.Hex("#e7e9eb"),
	Field:      ui.Hex("#f2f2f3"),
	Ink:        ui.Hex("#363b42"),
	Ink2:       ui.Hex("#555e68"),
	Ink3:       ui.Hex("#646c75"),
	Line:       ui.Hex("#ecedef"),
	LineStrong: ui.Hex("#e0e2e5"),
	LineSoft:   ui.Hex("#f3f4f5"),
	GridLine:   ui.Hex("#eeeff1"),
	Stripe:     ui.Hex("#1012160a"),
	StripeBg:   ui.Hex("#f7f7f8"),

	Accent:        ui.Hex("#416b9b"),
	AccentHover:   ui.Hex("#4874a4"),
	AccentPressed: ui.Hex("#355a83"),
	AccentInk:     ui.Hex("#3e6289"),
	AccentTint:    ui.Hex("#e9eff6"),
	OnAccent:      ui.Hex("#ffffff"),

	Green:      ui.Hex("#199a4d"),
	GreenInk:   ui.Hex("#147a3c"),
	GreenTint:  ui.Hex("#e8f5ed"),
	Orange:     ui.Hex("#ef720d"),
	OrangeInk:  ui.Hex("#b95708"),
	OrangeTint: ui.Hex("#fdf1e5"),
	Red:        ui.Hex("#e3474c"),
	RedInk:     ui.Hex("#c0393e"),
	RedTint:    ui.Hex("#fcecec"),
	RedLine:    ui.Hex("#f4cdd0"),
	Purple:     ui.Hex("#7a5af8"),
	PurpleTint: ui.Hex("#f1ecff"),
	Teal:       ui.Hex("#16a6c7"),
	TealTint:   ui.Hex("#e5f6fa"),

	Bubble:  ui.Hex("#eef2f6"),
	CodeInk: ui.Hex("#79556c"),

	// A light terminal: a white sheet under the page, with the tab strip a
	// step greyer so the active tab reads as raised.
	TermBg:    ui.Hex("#fbfbfc"),
	TermBar:   ui.Hex("#f1f2f4"),
	TermTab:   ui.Hex("#ffffff"),
	TermInk:   ui.Hex("#1f2124"),
	TermInk2:  ui.Hex("#6b6e74"),
	TermLine:  ui.Hex("#e3e5e8"),
	TermHover: ui.Hex("#e9ebee"),

	TooltipBg:     ui.Hex("#25272b"),
	TooltipFg:     ui.Hex("#f6f7f8"),
	TooltipMuted:  ui.Hex("#a5a8ad"),
	TooltipBorder: ui.Hex("#3a3c40"),
}

var darkPalette = Palette{
	Page:       ui.Hex("#17181a"),
	Ground:     ui.Hex("#131416"),
	Canvas:     ui.Hex("#141517"),
	Surface:    ui.Hex("#1e2023"),
	SurfaceHi:  ui.Hex("#25272b"),
	Elevated:   ui.Hex("#2a2c30"),
	Inset:      ui.Hex("#191a1c"),
	Hover:      ui.Hex("#26282c"),
	Hover2:     ui.Hex("#303338"),
	Field:      ui.Hex("#26282b"),
	Ink:        ui.Hex("#d6d9dc"),
	Ink2:       ui.Hex("#adb3ba"),
	Ink3:       ui.Hex("#949ca5"),
	Line:       ui.Hex("#2c2e32"),
	LineStrong: ui.Hex("#3a3d42"),
	LineSoft:   ui.Hex("#232529"),
	GridLine:   ui.Hex("#26282c"),
	Stripe:     ui.Hex("#ffffff08"),
	StripeBg:   ui.Hex("#131416"),

	Accent:        ui.Hex("#486f9b"),
	AccentHover:   ui.Hex("#50749e"),
	AccentPressed: ui.Hex("#3c6089"),
	AccentInk:     ui.Hex("#a5bfdd"),
	AccentTint:    ui.Hex("#233140"),
	OnAccent:      ui.Hex("#ffffff"),

	Green:      ui.Hex("#3fbf74"),
	GreenInk:   ui.Hex("#6fd69b"),
	GreenTint:  ui.Hex("#14251b"),
	Orange:     ui.Hex("#f59042"),
	OrangeInk:  ui.Hex("#ffb277"),
	OrangeTint: ui.Hex("#2a1e13"),
	Red:        ui.Hex("#f2696e"),
	RedInk:     ui.Hex("#ff9a9d"),
	RedTint:    ui.Hex("#2b1719"),
	RedLine:    ui.Hex("#47262a"),
	Purple:     ui.Hex("#a98bff"),
	PurpleTint: ui.Hex("#201a35"),
	Teal:       ui.Hex("#4cc3da"),
	TealTint:   ui.Hex("#11262c"),

	Bubble:  ui.Hex("#29323b"),
	CodeInk: ui.Hex("#cfaabe"),

	// The dark terminal is the same drawer one step below the page, so it
	// still reads as a separate material.
	TermBg:    ui.Hex("#17181a"),
	TermBar:   ui.Hex("#1c1d1f"),
	TermTab:   ui.Hex("#2c2e32"),
	TermInk:   ui.Hex("#f2f3f4"),
	TermInk2:  ui.Hex("#a5a8ad"),
	TermLine:  ui.Hex("#2e3033"),
	TermHover: ui.Hex("#33363a"),

	TooltipBg:     ui.Hex("#2b2d31"),
	TooltipFg:     ui.Hex("#f4f5f7"),
	TooltipMuted:  ui.Hex("#a0a4aa"),
	TooltipBorder: ui.Hex("#3d4045"),
}

// The tokens every page reads. They hold the active palette and are
// reassigned by SetMode before a frame builds, which is why pages must read
// them while building rather than caching them.
var (
	Page       ui.Color
	Ground     ui.Color
	Canvas     ui.Color
	Surface    ui.Color
	SurfaceHi  ui.Color
	Elevated   ui.Color
	Inset      ui.Color
	Hover      ui.Color
	Hover2     ui.Color
	Field      ui.Color
	Ink        ui.Color
	Ink2       ui.Color
	Ink3       ui.Color
	Line       ui.Color
	LineStrong ui.Color
	LineSoft   ui.Color
	GridLine   ui.Color
	Stripe     ui.Color
	StripeBg   ui.Color

	Accent        ui.Color
	AccentHover   ui.Color
	AccentPressed ui.Color
	AccentInk     ui.Color
	AccentTint    ui.Color
	OnAccent      ui.Color

	Green      ui.Color
	GreenInk   ui.Color
	GreenTint  ui.Color
	Orange     ui.Color
	OrangeInk  ui.Color
	OrangeTint ui.Color
	Red        ui.Color
	RedInk     ui.Color
	RedTint    ui.Color
	RedLine    ui.Color
	Purple     ui.Color
	PurpleTint ui.Color
	Teal       ui.Color
	TealTint   ui.Color

	Bubble  ui.Color
	CodeInk ui.Color

	TermBg    ui.Color
	TermBar   ui.Color
	TermTab   ui.Color
	TermInk   ui.Color
	TermInk2  ui.Color
	TermLine  ui.Color
	TermHover ui.Color

	TooltipBg     ui.Color
	TooltipFg     ui.Color
	TooltipMuted  ui.Color
	TooltipBorder ui.Color
)

// Dark equivalents of the terminal's chrome, which stays dark in both modes.
var (
	DarkPage   = ui.Hex("#17181a")
	DarkCanvas = ui.Hex("#1c1d1f")
	DarkInset  = ui.Hex("#1f2022")
	DarkLine   = ui.Hex("#2e3033")
	DarkInk    = ui.Hex("#f2f3f4")
	DarkInk2   = ui.Hex("#a5a8ad")
	DarkInk3   = ui.Hex("#6c6f75")
)

// Backwards-compatible names used throughout the UI code.
var (
	Bg          ui.Color
	Sidebar     ui.Color
	SidebarAlt  ui.Color
	Text        ui.Color
	Muted       ui.Color
	Faint       ui.Color
	Hairline    ui.Color
	HairlineStr ui.Color
	SurfaceHov  ui.Color
	SurfaceAct  ui.Color
	Raised      ui.Color
	Blue        ui.Color
	Amber       ui.Color
)

var (
	modeMu sync.Mutex
	// dark is the mode the tokens hold right now.
	dark bool
	// set says whether SetMode ran at least once, so the tokens are not the
	// zero color before the first frame.
	set bool
)

func init() { apply(lightPalette, false) }

// SetMode puts the tokens in the light or the dark palette. It is meant for
// the top of a view function, before anything is built; a page that reads a
// token while building sees the mode of that frame.
func SetMode(d bool) {
	modeMu.Lock()
	changed := !set || d != dark
	if changed {
		if d {
			apply(darkPalette, true)
		} else {
			apply(lightPalette, false)
		}
	}
	modeMu.Unlock()
}

// DarkMode reports the mode the tokens hold.
func DarkMode() bool {
	modeMu.Lock()
	defer modeMu.Unlock()
	return dark
}

// apply copies a palette into the tokens.
func apply(p Palette, isDark bool) {
	Page, Ground, Canvas = p.Page, p.Ground, p.Canvas
	Surface, SurfaceHi, Elevated = p.Surface, p.SurfaceHi, p.Elevated
	Inset, Hover, Hover2, Field = p.Inset, p.Hover, p.Hover2, p.Field
	Ink, Ink2, Ink3 = p.Ink, p.Ink2, p.Ink3
	Line, LineStrong, LineSoft, GridLine = p.Line, p.LineStrong, p.LineSoft, p.GridLine
	Stripe, StripeBg = p.Stripe, p.StripeBg

	Accent, AccentHover, AccentPressed = p.Accent, p.AccentHover, p.AccentPressed
	AccentInk, AccentTint, OnAccent = p.AccentInk, p.AccentTint, p.OnAccent

	Green, GreenInk, GreenTint = p.Green, p.GreenInk, p.GreenTint
	Orange, OrangeInk, OrangeTint = p.Orange, p.OrangeInk, p.OrangeTint
	Red, RedInk, RedTint, RedLine = p.Red, p.RedInk, p.RedTint, p.RedLine
	Purple, PurpleTint = p.Purple, p.PurpleTint
	Teal, TealTint = p.Teal, p.TealTint

	Bubble, CodeInk = p.Bubble, p.CodeInk
	TermBg, TermBar, TermTab = p.TermBg, p.TermBar, p.TermTab
	TermInk, TermInk2, TermLine, TermHover = p.TermInk, p.TermInk2, p.TermLine, p.TermHover
	TooltipBg, TooltipFg, TooltipMuted, TooltipBorder = p.TooltipBg, p.TooltipFg, p.TooltipMuted, p.TooltipBorder

	Bg, Sidebar, SidebarAlt = Page, Surface, Inset
	Text, Muted, Faint = Ink, Ink2, Ink3
	Hairline, HairlineStr = Line, LineStrong
	SurfaceHov, SurfaceAct, Raised = Hover, Hover2, Elevated
	Blue, Amber = Accent, Orange

	dark = isDark
	set = true
}

// HexString formats a color as #rrggbb, for the window's native background.
func HexString(c ui.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// Look returns the colors of one appearance, for previews that show both
// at once.
func Look(dark bool) Palette {
	if dark {
		return darkPalette
	}
	return lightPalette
}

// WindowBackground is the color the native window paints behind the page in
// one mode, so a resize never flashes the other appearance.
func WindowBackground(dark bool) string {
	if dark {
		return HexString(darkPalette.Surface)
	}
	return HexString(lightPalette.Surface)
}

// Radii, from Beautiful UI: chip 6, control 8, card 12, window 16.
const (
	RadiusChip    float32 = 6
	RadiusControl float32 = 8
	RadiusCard    float32 = 12
	RadiusWindow  float32 = 16
	RadiusPill    float32 = 999

	// Aliases kept for the older call sites.
	RadiusSm = RadiusChip
	RadiusMd = RadiusControl
	RadiusLg = RadiusCard
	RadiusXl = RadiusWindow
)

// Motion. Beautiful UI uses 120–160ms eased transitions, with a stronger
// ease for entrances and a gentle one for links. The curves are made once:
// ui.CubicBezier returns a closure, and a row asks for one every frame it
// draws, which allocates a closure per row per frame.
var (
	CurveOut    = ui.CubicBezier(0, 0, .2, 1)
	CurveInOut  = ui.CubicBezier(.4, 0, .2, 1)
	CurveStrong = ui.CubicBezier(.23, 1, .32, 1)
	CurveLink   = ui.CubicBezier(.16, 1, .3, 1)

	EaseOut       = ui.Animation{Duration: 150 * time.Millisecond, Ease: CurveOut}
	EaseInOut     = ui.Animation{Duration: 150 * time.Millisecond, Ease: CurveInOut}
	EaseOutStrong = ui.Animation{Duration: 140 * time.Millisecond, Ease: CurveStrong}
	EaseLink      = ui.Animation{Duration: 280 * time.Millisecond, Ease: CurveLink}
)

// Durations in milliseconds, for the older call sites.
const (
	Fast = 120
	Base = 150
	Slow = 240
	Pop  = 160
)

// Typography scale, in DIPs.
const (
	SizeXS   float32 = 10.5
	SizeSM   float32 = 11.5
	SizeMD   float32 = 12.5
	SizeBase float32 = 14
	SizeLG   float32 = 17
	SizeXL   float32 = 21
	Tracking float32 = -0.01
)

// Shadow applies Beautiful UI's layered shadow at one of four levels:
// hairline, button, card/raised, and overlay. Each is a 1px line plus a
// very soft lift, so nothing looks like a heavy drop shadow.
//
// Dark mode keeps the same four levels but leans on the hairline and a
// deeper ambient shadow: black at 4% disappears on a dark ground.
func Shadow(e ui.Element, level int) ui.Element {
	if DarkMode() {
		switch level {
		case 1: // shadow-btn
			return e.Shadow(0, 0, 0, 1, LineStrong).
				Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.28))
		case 2: // shadow-card
			return e.Shadow(0, 0, 0, 1, Line).
				Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.24)).
				Shadow(0, 4, 10, -4, ui.RGBA(0, 0, 0, 0.28)).
				Shadow(0, 8, 22, -12, ui.RGBA(0, 0, 0, 0.34))
		case 3: // shadow-raised
			return e.Shadow(0, 0, 0, 1, Line).
				Shadow(0, 2, 10, -2, ui.RGBA(0, 0, 0, 0.36))
		default: // shadow-overlay
			return e.Shadow(0, 0, 0, 1, LineStrong).
				Shadow(0, 10, 32, -6, ui.RGBA(0, 0, 0, 0.55))
		}
	}
	switch level {
	case 1: // shadow-btn
		return e.Shadow(0, 0, 0, 1, LineStrong).
			Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
	case 2: // shadow-card
		return e.Shadow(0, 0, 0, 1, Line).
			Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.04)).
			Shadow(0, 4, 10, -4, ui.RGBA(0, 0, 0, 0.04)).
			Shadow(0, 8, 22, -12, ui.RGBA(0, 0, 0, 0.05))
	case 3: // shadow-raised
		return e.Shadow(0, 0, 0, 1, Line).
			Shadow(0, 2, 10, -2, ui.RGBA(0, 0, 0, 0.07))
	default: // shadow-overlay
		return e.Shadow(0, 0, 0, 1, Line).
			Shadow(0, 8, 28, -6, ui.RGBA(0, 0, 0, 0.16))
	}
}

var fontOnce sync.Once

// themeCache keeps the theme of each mode: Theme is asked for once a frame,
// and building it copies the whole struct each time.
var (
	themeCacheMu    sync.Mutex
	themeCacheLight *ui.Theme
	themeCacheDark  *ui.Theme
)

// Theme returns the window theme for the active mode, registering the
// bundled Inter and JetBrains Mono faces the first time it is built. The
// theme of a mode is built once and shared: it is read while a frame
// draws, never changed.
func Theme() *ui.Theme {
	fontOnce.Do(registerFonts)
	dark := DarkMode()
	themeCacheMu.Lock()
	defer themeCacheMu.Unlock()
	if cached := themeCacheFor(dark); cached != nil {
		return cached
	}
	t := buildTheme(dark)
	if dark {
		themeCacheDark = t
	} else {
		themeCacheLight = t
	}
	return t
}

func themeCacheFor(dark bool) *ui.Theme {
	if dark {
		return themeCacheDark
	}
	return themeCacheLight
}

// buildTheme fills the base theme of a mode from the tokens.
func buildTheme(dark bool) *ui.Theme {
	var base *ui.Theme
	if dark {
		base = ui.DarkTheme()
	} else {
		base = ui.LightTheme()
	}
	t := *base
	t.Background = Bg
	t.Surface = Surface
	t.SurfaceHover = Hover
	t.SurfacePressed = Hover2
	t.Border = Line
	t.Text = Ink
	t.TextMuted = Ink2
	t.Accent = Accent
	t.AccentHover = AccentHover
	t.AccentPressed = AccentPressed
	t.AccentText = OnAccent
	t.InactiveAccent = Accent
	t.Danger = Red
	t.Warning = Orange
	t.Success = Green
	t.Focus = Accent
	t.FocusRingWidth = 1.5
	t.FocusRingOffset = 1
	t.Inverse = TooltipBg
	t.InverseText = TooltipFg
	t.Radius = RadiusControl
	t.Spacing = 4
	t.FontSize = SizeBase
	t.Font = Sans
	t.TooltipDelay = 400 * time.Millisecond
	if dark {
		t.Selection = ui.RGBA(31, 138, 247, 0.32)
		t.Scrollbar = ui.RGBA(255, 255, 255, 0.28)
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 10,
			ThumbWidth: 4,
			Radius:     3,
			MinLength:  28,
			Thumb:      ui.RGBA(255, 255, 255, 0.16),
			Hover:      ui.RGBA(255, 255, 255, 0.3),
			Active:     ui.RGBA(255, 255, 255, 0.44),
		}
	} else {
		t.Selection = ui.RGBA(2, 133, 255, 0.18)
		t.Scrollbar = ui.RGBA(0, 0, 0, 0.22)
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 10,
			ThumbWidth: 4,
			Radius:     3,
			MinLength:  28,
			Thumb:      ui.RGBA(0, 0, 0, 0.16),
			Hover:      ui.RGBA(0, 0, 0, 0.3),
			Active:     ui.RGBA(0, 0, 0, 0.42),
		}
	}
	return &t
}
