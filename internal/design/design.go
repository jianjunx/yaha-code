// Package design adapts https://ui.lobehub.com/design-tokens to MyGo.
// Both appearances share the same roles. Resolve them while building a frame
// so a change of appearance also updates existing windows and popovers.
package design

import (
	"fmt"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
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
	Page       s.Color // window / page
	Ground     s.Color // striped page ground
	Canvas     s.Color // recessed area: diff view, chips behind a page
	Surface    s.Color // workspace and cards
	SurfaceHi  s.Color // a card under the pointer
	Elevated   s.Color // composer, menus and dialogs
	Inset      s.Color // soft inset fields
	Hover      s.Color // hover
	Hover2     s.Color // pressed / active
	Field      s.Color // filled chips, selected rows
	Ink        s.Color // primary text
	Ink2       s.Color // secondary text
	Ink3       s.Color // tertiary text
	Line       s.Color // hairline
	LineStrong s.Color
	LineSoft   s.Color
	GridLine   s.Color
	Stripe     s.Color // the diagonal rule on the ground
	StripeBg   s.Color

	Link          s.Color
	Info          s.Color
	InfoTint      s.Color
	Focus         s.Color
	OverlayLine   s.Color
	Accent        s.Color
	AccentHover   s.Color
	AccentPressed s.Color
	AccentInk     s.Color // accent-colored text on a tint
	AccentTint    s.Color
	OnAccent      s.Color // text on the accent

	Green      s.Color
	GreenInk   s.Color
	GreenTint  s.Color
	Orange     s.Color
	OrangeInk  s.Color
	OrangeTint s.Color
	Red        s.Color
	RedInk     s.Color
	RedTint    s.Color
	RedLine    s.Color
	Purple     s.Color
	PurpleTint s.Color
	Teal       s.Color
	TealTint   s.Color

	// Bubble is the user's message bubble, CodeInk the inline code color,
	// Term* the terminal drawer: its ground, its tab strip, the tab on
	// screen, and the text it prints.
	Bubble    s.Color
	CodeInk   s.Color
	TermBg    s.Color
	TermBar   s.Color
	TermTab   s.Color
	TermInk   s.Color
	TermInk2  s.Color
	TermLine  s.Color
	TermHover s.Color

	TooltipBg     s.Color
	TooltipFg     s.Color
	TooltipMuted  s.Color
	TooltipBorder s.Color
}

var lightPalette = Palette{
	Page:       s.Hex("#f8f8f8"),
	Ground:     s.Hex("#f8f8f8"),
	Canvas:     s.Hex("#f5f5f5"),
	Surface:    s.Hex("#ffffff"),
	SurfaceHi:  s.Hex("#fafafa"),
	Elevated:   s.Hex("#ffffff"),
	Inset:      s.Hex("#f8f8f8"),
	Hover:      s.Hex("#f0f0f0"),
	Hover2:     s.Hex("#e3e3e3"),
	Field:      s.Hex("#f5f5f5"),
	Ink:        s.Hex("#1f1f1f"),
	Ink2:       s.Hex("#666666"),
	Ink3:       s.Hex("#8a8a8a"),
	Line:       s.Hex("#eeeeee"),
	LineStrong: s.Hex("#e3e3e3"),
	LineSoft:   s.Hex("#f5f5f5"),
	GridLine:   s.Hex("#eeeeee"),
	Stripe:     s.Hex("#00000008"),
	StripeBg:   s.Hex("#f8f8f8"),

	Link:          s.Hex("#0060cc"),
	Info:          s.Hex("#0076e3"),
	InfoTint:      s.Hex("#f8f9ff"),
	Focus:         s.Hex("#aaaaaa"),
	OverlayLine:   s.Hex("#e3e3e3"),
	Accent:        s.Hex("#222222"),
	AccentHover:   s.Hex("#333333"),
	AccentPressed: s.Hex("#111111"),
	AccentInk:     s.Hex("#222222"),
	AccentTint:    s.Hex("#eaeaea"),
	OnAccent:      s.Hex("#ffffff"),

	Green:      s.Hex("#00a03f"),
	GreenInk:   s.Hex("#008249"),
	GreenTint:  s.Hex("#f8fbf1"),
	Orange:     s.Hex("#feb400"),
	OrangeInk:  s.Hex("#996000"),
	OrangeTint: s.Hex("#fff8f3"),
	Red:        s.Hex("#f35837"),
	RedInk:     s.Hex("#c8401b"),
	RedTint:    s.Hex("#fef8f7"),
	RedLine:    s.Hex("#ffded8"),
	Purple:     s.Hex("#7a5af8"),
	PurpleTint: s.Hex("#f1ecff"),
	Teal:       s.Hex("#16a6c7"),
	TealTint:   s.Hex("#e5f6fa"),

	Bubble:  s.Hex("#f5f5f5"),
	CodeInk: s.Hex("#333333"),

	// A light terminal: a white sheet under the page, with the tab strip a
	// step greyer so the active tab reads as raised.
	TermBg:    s.Hex("#ffffff"),
	TermBar:   s.Hex("#f8f8f8"),
	TermTab:   s.Hex("#ffffff"),
	TermInk:   s.Hex("#1f1f1f"),
	TermInk2:  s.Hex("#666666"),
	TermLine:  s.Hex("#e3e3e3"),
	TermHover: s.Hex("#f0f0f0"),

	TooltipBg:     s.Hex("#222222"),
	TooltipFg:     s.Hex("#ffffff"),
	TooltipMuted:  s.Hex("#b4b4b4"),
	TooltipBorder: s.Hex("#333333"),
}

var darkPalette = Palette{
	Page:       s.Hex("#000000"),
	Ground:     s.Hex("#000000"),
	Canvas:     s.Hex("#111111"),
	Surface:    s.Hex("#0d0d0d"),
	SurfaceHi:  s.Hex("#202020"),
	Elevated:   s.Hex("#1a1a1a"),
	Inset:      s.Hex("#161616"),
	Hover:      s.Hex("#252525"),
	Hover2:     s.Hex("#343434"),
	Field:      s.Hex("#202020"),
	Ink:        s.Hex("#e6e6e6"),
	Ink2:       s.Hex("#b4b4b4"),
	Ink3:       s.Hex("#8f8f8f"),
	Line:       s.Hex("#1a1a1a"),
	LineStrong: s.Hex("#202020"),
	LineSoft:   s.Hex("#161616"),
	GridLine:   s.Hex("#1a1a1a"),
	Stripe:     s.Hex("#ffffff08"),
	StripeBg:   s.Hex("#000000"),

	Link:          s.Hex("#4cb3ff"),
	Info:          s.Hex("#4cb3ff"),
	InfoTint:      s.Hex("#001a35"),
	Focus:         s.Hex("#666666"),
	OverlayLine:   s.Hex("#383838"),
	Accent:        s.Hex("#eeeeee"),
	AccentHover:   s.Hex("#ffffff"),
	AccentPressed: s.Hex("#cccccc"),
	AccentInk:     s.Hex("#eeeeee"),
	AccentTint:    s.Hex("#292929"),
	OnAccent:      s.Hex("#111111"),

	Green:      s.Hex("#80c933"),
	GreenInk:   s.Hex("#80c933"),
	GreenTint:  s.Hex("#061f00"),
	Orange:     s.Hex("#ffbe45"),
	OrangeInk:  s.Hex("#ffbe45"),
	OrangeTint: s.Hex("#251700"),
	Red:        s.Hex("#e95350"),
	RedInk:     s.Hex("#ff8079"),
	RedTint:    s.Hex("#340b0c"),
	RedLine:    s.Hex("#8a3334"),
	Purple:     s.Hex("#a98bff"),
	PurpleTint: s.Hex("#201a35"),
	Teal:       s.Hex("#4cc3da"),
	TealTint:   s.Hex("#11262c"),

	Bubble:  s.Hex("#202020"),
	CodeInk: s.Hex("#eeeeee"),

	TermBg:    s.Hex("#0d0d0d"),
	TermBar:   s.Hex("#000000"),
	TermTab:   s.Hex("#1a1a1a"),
	TermInk:   s.Hex("#e6e6e6"),
	TermInk2:  s.Hex("#b4b4b4"),
	TermLine:  s.Hex("#202020"),
	TermHover: s.Hex("#252525"),

	TooltipBg:     s.Hex("#252525"),
	TooltipFg:     s.Hex("#eeeeee"),
	TooltipMuted:  s.Hex("#b4b4b4"),
	TooltipBorder: s.Hex("#343434"),
}

// The tokens every page reads. They hold the active palette and are
// reassigned by SetMode before a frame builds, which is why pages must read
// them while building rather than caching them.
var (
	Page       s.Color
	Ground     s.Color
	Canvas     s.Color
	Surface    s.Color
	SurfaceHi  s.Color
	Elevated   s.Color
	Inset      s.Color
	Hover      s.Color
	Hover2     s.Color
	Field      s.Color
	Ink        s.Color
	Ink2       s.Color
	Ink3       s.Color
	Line       s.Color
	LineStrong s.Color
	LineSoft   s.Color
	GridLine   s.Color
	Stripe     s.Color
	StripeBg   s.Color

	Link          s.Color
	Info          s.Color
	InfoTint      s.Color
	Focus         s.Color
	OverlayLine   s.Color
	Accent        s.Color
	AccentHover   s.Color
	AccentPressed s.Color
	AccentInk     s.Color
	AccentTint    s.Color
	OnAccent      s.Color

	Green      s.Color
	GreenInk   s.Color
	GreenTint  s.Color
	Orange     s.Color
	OrangeInk  s.Color
	OrangeTint s.Color
	Red        s.Color
	RedInk     s.Color
	RedTint    s.Color
	RedLine    s.Color
	Purple     s.Color
	PurpleTint s.Color
	Teal       s.Color
	TealTint   s.Color

	Bubble  s.Color
	CodeInk s.Color

	TermBg    s.Color
	TermBar   s.Color
	TermTab   s.Color
	TermInk   s.Color
	TermInk2  s.Color
	TermLine  s.Color
	TermHover s.Color

	TooltipBg     s.Color
	TooltipFg     s.Color
	TooltipMuted  s.Color
	TooltipBorder s.Color
)

// Dark equivalents of the terminal's chrome, which stays dark in both modes.
var (
	DarkPage   = s.Hex("#17181a")
	DarkCanvas = s.Hex("#1c1d1f")
	DarkInset  = s.Hex("#1f2022")
	DarkLine   = s.Hex("#2e3033")
	DarkInk    = s.Hex("#f2f3f4")
	DarkInk2   = s.Hex("#a5a8ad")
	DarkInk3   = s.Hex("#6c6f75")
)

// Backwards-compatible names used throughout the UI code.
var (
	Bg          s.Color
	Sidebar     s.Color
	SidebarAlt  s.Color
	Text        s.Color
	Muted       s.Color
	Faint       s.Color
	Hairline    s.Color
	HairlineStr s.Color
	SurfaceHov  s.Color
	SurfaceAct  s.Color
	Raised      s.Color
	Blue        s.Color
	Amber       s.Color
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
func HexString(c s.Color) string {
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
	shade := func(alpha float32) s.Color { return s.RGBA(0, 0, 0, alpha*strength) }
	switch level {
	case 1: // button

		return e.Style(s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Spread: 0, Color: shade(.05)}))
	case 2: // card

		return e.Style(s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Spread: 0, Color: shade(.04)}, s.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: -4, Color: shade(.07)}))
	case 3: // popover

		return e.Style(s.Shadow(s.BoxShadow{Y: 2, Blur: 6, Spread: -2, Color: shade(.08)}, s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: -6, Color: shade(.12)}))
	default: // dialog

		return e.Style(s.Shadow(s.BoxShadow{Y: 6, Blur: 16, Spread: -4, Color: shade(.10)}, s.BoxShadow{X: 0, Y: 16, Blur: 48, Spread: -8, Color: shade(.15)}))
	}
}

// Popover separates a floating panel even when the anchor is also elevated.
func Popover(panel ui.Element) ui.Element {

	panel.Style(s.Radius(RadiusCard), s.Background(Elevated), s.BorderWidth(1), s.BorderColor(OverlayLine))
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
		t.Selection = s.RGBA(76, 179, 255, 0.30)
		t.Scrollbar = s.RGBA(255, 255, 255, 0.28)
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 10,
			ThumbWidth: 4,
			Radius:     3,
			MinLength:  28,
			Thumb:      s.RGBA(255, 255, 255, 0.16),
			Hover:      s.RGBA(255, 255, 255, 0.3),
			Active:     s.RGBA(255, 255, 255, 0.44),
		}
	} else {
		t.Selection = s.RGBA(0, 118, 227, 0.16)
		t.Scrollbar = s.RGBA(0, 0, 0, 0.22)
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 10,
			ThumbWidth: 4,
			Radius:     3,
			MinLength:  28,
			Thumb:      s.RGBA(0, 0, 0, 0.16),
			Hover:      s.RGBA(0, 0, 0, 0.3),
			Active:     s.RGBA(0, 0, 0, 0.42),
		}
	}
	return &t
}
