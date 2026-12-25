// Package design adapts https://ui.lobehub.com/design-tokens to MyGo.
// Both appearances share the same roles. Resolve them while building a frame
// so a change of appearance also updates existing windows and popovers.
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

// Palette is one appearance's colors.
type Palette struct {
	Page       ui.Color // window / page
	Ground     ui.Color // striped page ground
	Canvas     ui.Color // recessed area: diff view, chips behind a page
	Surface    ui.Color // workspace and cards
	SurfaceHi  ui.Color // a card under the pointer
	Elevated   ui.Color // composer, menus and dialogs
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

	Link          ui.Color
	Info          ui.Color
	InfoTint      ui.Color
	Focus         ui.Color
	OverlayLine   ui.Color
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
	Page:       ui.Hex("#f8f8f8"),
	Ground:     ui.Hex("#f8f8f8"),
	Canvas:     ui.Hex("#f5f5f5"),
	Surface:    ui.Hex("#ffffff"),
	SurfaceHi:  ui.Hex("#fafafa"),
	Elevated:   ui.Hex("#ffffff"),
	Inset:      ui.Hex("#f8f8f8"),
	Hover:      ui.Hex("#f0f0f0"),
	Hover2:     ui.Hex("#e3e3e3"),
	Field:      ui.Hex("#f5f5f5"),
	Ink:        ui.Hex("#1f1f1f"),
	Ink2:       ui.Hex("#666666"),
	Ink3:       ui.Hex("#8a8a8a"),
	Line:       ui.Hex("#eeeeee"),
	LineStrong: ui.Hex("#e3e3e3"),
	LineSoft:   ui.Hex("#f5f5f5"),
	GridLine:   ui.Hex("#eeeeee"),
	Stripe:     ui.Hex("#00000008"),
	StripeBg:   ui.Hex("#f8f8f8"),

	Link:          ui.Hex("#0060cc"),
	Info:          ui.Hex("#0076e3"),
	InfoTint:      ui.Hex("#f8f9ff"),
	Focus:         ui.Hex("#aaaaaa"),
	OverlayLine:   ui.Hex("#e3e3e3"),
	Accent:        ui.Hex("#222222"),
	AccentHover:   ui.Hex("#333333"),
	AccentPressed: ui.Hex("#111111"),
	AccentInk:     ui.Hex("#222222"),
	AccentTint:    ui.Hex("#eaeaea"),
	OnAccent:      ui.Hex("#ffffff"),

	Green:      ui.Hex("#00a03f"),
	GreenInk:   ui.Hex("#008249"),
	GreenTint:  ui.Hex("#f8fbf1"),
	Orange:     ui.Hex("#feb400"),
	OrangeInk:  ui.Hex("#996000"),
	OrangeTint: ui.Hex("#fff8f3"),
	Red:        ui.Hex("#f35837"),
	RedInk:     ui.Hex("#c8401b"),
	RedTint:    ui.Hex("#fef8f7"),
	RedLine:    ui.Hex("#ffded8"),
	Purple:     ui.Hex("#7a5af8"),
	PurpleTint: ui.Hex("#f1ecff"),
	Teal:       ui.Hex("#16a6c7"),
	TealTint:   ui.Hex("#e5f6fa"),

	Bubble:  ui.Hex("#f5f5f5"),
	CodeInk: ui.Hex("#333333"),

	// A light terminal: a white sheet under the page, with the tab strip a
	// step greyer so the active tab reads as raised.
	TermBg:    ui.Hex("#ffffff"),
	TermBar:   ui.Hex("#f8f8f8"),
	TermTab:   ui.Hex("#ffffff"),
	TermInk:   ui.Hex("#1f1f1f"),
	TermInk2:  ui.Hex("#666666"),
	TermLine:  ui.Hex("#e3e3e3"),
	TermHover: ui.Hex("#f0f0f0"),

	TooltipBg:     ui.Hex("#222222"),
	TooltipFg:     ui.Hex("#ffffff"),
	TooltipMuted:  ui.Hex("#b4b4b4"),
	TooltipBorder: ui.Hex("#333333"),
}

var darkPalette = Palette{
	Page:       ui.Hex("#000000"),
	Ground:     ui.Hex("#000000"),
	Canvas:     ui.Hex("#111111"),
	Surface:    ui.Hex("#0d0d0d"),
	SurfaceHi:  ui.Hex("#202020"),
	Elevated:   ui.Hex("#1a1a1a"),
	Inset:      ui.Hex("#161616"),
	Hover:      ui.Hex("#252525"),
	Hover2:     ui.Hex("#343434"),
	Field:      ui.Hex("#202020"),
	Ink:        ui.Hex("#e6e6e6"),
	Ink2:       ui.Hex("#b4b4b4"),
	Ink3:       ui.Hex("#8f8f8f"),
	Line:       ui.Hex("#1a1a1a"),
	LineStrong: ui.Hex("#202020"),
	LineSoft:   ui.Hex("#161616"),
	GridLine:   ui.Hex("#1a1a1a"),
	Stripe:     ui.Hex("#ffffff08"),
	StripeBg:   ui.Hex("#000000"),

	Link:          ui.Hex("#4cb3ff"),
	Info:          ui.Hex("#4cb3ff"),
	InfoTint:      ui.Hex("#001a35"),
	Focus:         ui.Hex("#666666"),
	OverlayLine:   ui.Hex("#383838"),
	Accent:        ui.Hex("#eeeeee"),
	AccentHover:   ui.Hex("#ffffff"),
	AccentPressed: ui.Hex("#cccccc"),
	AccentInk:     ui.Hex("#eeeeee"),
	AccentTint:    ui.Hex("#292929"),
	OnAccent:      ui.Hex("#111111"),

	Green:      ui.Hex("#80c933"),
	GreenInk:   ui.Hex("#80c933"),
	GreenTint:  ui.Hex("#061f00"),
	Orange:     ui.Hex("#ffbe45"),
	OrangeInk:  ui.Hex("#ffbe45"),
	OrangeTint: ui.Hex("#251700"),
	Red:        ui.Hex("#e95350"),
	RedInk:     ui.Hex("#ff8079"),
	RedTint:    ui.Hex("#340b0c"),
	RedLine:    ui.Hex("#8a3334"),
	Purple:     ui.Hex("#a98bff"),
	PurpleTint: ui.Hex("#201a35"),
	Teal:       ui.Hex("#4cc3da"),
	TealTint:   ui.Hex("#11262c"),

	Bubble:  ui.Hex("#202020"),
	CodeInk: ui.Hex("#eeeeee"),

	TermBg:    ui.Hex("#0d0d0d"),
	TermBar:   ui.Hex("#000000"),
	TermTab:   ui.Hex("#1a1a1a"),
	TermInk:   ui.Hex("#e6e6e6"),
	TermInk2:  ui.Hex("#b4b4b4"),
	TermLine:  ui.Hex("#202020"),
	TermHover: ui.Hex("#252525"),

	TooltipBg:     ui.Hex("#252525"),
	TooltipFg:     ui.Hex("#eeeeee"),
	TooltipMuted:  ui.Hex("#b4b4b4"),
	TooltipBorder: ui.Hex("#343434"),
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

	Link          ui.Color
	Info          ui.Color
	InfoTint      ui.Color
	Focus         ui.Color
	OverlayLine   ui.Color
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

	Link, Info, InfoTint = p.Link, p.Info, p.InfoTint
	Focus, OverlayLine = p.Focus, p.OverlayLine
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
	Blue, Amber = Link, Orange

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

// Radii in DIPs. Reserve the largest radius for the window frame.
const (
	RadiusXS      float32 = 4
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

// Share easing curves across frames.
var (
	CurveOut    = ui.CubicBezier(.215, .61, .355, 1)
	CurveInOut  = ui.CubicBezier(.645, .045, .355, 1)
	CurveStrong = ui.CubicBezier(.23, 1, .32, 1)
	CurveLink   = ui.CubicBezier(.16, 1, .3, 1)

	EaseOut       = ui.Animation{Duration: Fast * time.Millisecond, Ease: CurveOut}
	EaseInOut     = ui.Animation{Duration: Base * time.Millisecond, Ease: CurveInOut}
	EaseOutStrong = ui.Animation{Duration: Pop * time.Millisecond, Ease: CurveStrong}
	EaseLink      = ui.Animation{Duration: Slow * time.Millisecond, Ease: CurveLink}
)

// Durations in milliseconds, for the older call sites.
const (
	Fast = 100
	Base = 200
	Slow = 300
	Pop  = Base
)

// Typography scale, in DIPs.
const (
	SizeXS    float32 = 11
	SizeSM    float32 = 12
	SizeMD    float32 = 13
	SizeBase  float32 = 14
	SizeLG    float32 = 16
	SizeXL    float32 = 20
	SizeTitle float32 = 30
	Tracking  float32 = -0.01
)

// Shadow adds depth without doubling the component's own border.
func Shadow(e ui.Element, level int) ui.Element {
	strength := float32(1)
	if DarkMode() {
		strength = 2.5
	}
	shade := func(alpha float32) ui.Color { return ui.RGBA(0, 0, 0, alpha*strength) }
	switch level {
	case 1: // button
		return e.Shadow(0, 1, 2, 0, shade(.05))
	case 2: // card
		return e.Shadow(0, 1, 3, 0, shade(.04)).
			Shadow(0, 4, 12, -4, shade(.07))
	case 3: // popover
		return e.Shadow(0, 2, 6, -2, shade(.08)).
			Shadow(0, 8, 24, -6, shade(.12))
	default: // dialog
		return e.Shadow(0, 6, 16, -4, shade(.10)).
			Shadow(0, 16, 48, -8, shade(.15))
	}
}

// Popover separates a floating panel even when the anchor is also elevated.
func Popover(panel ui.Element) ui.Element {
	panel.Radius(RadiusCard).Background(Elevated).Border(1, OverlayLine)
	return Shadow(panel, 3)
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
	t.Focus = Focus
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
		t.Selection = ui.RGBA(76, 179, 255, 0.30)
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
		t.Selection = ui.RGBA(0, 118, 227, 0.16)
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
