package kit

import (
	"time"

	"my-codex/internal/design"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Hover applies a shared color transition to pointer states.
func Hover(e ui.Element, rest, hov, act s.Color) ui.Element {
	return e.Style(s.Background(rest), s.Hover(s.Background(hov)), s.Pressed(s.Background(act)), ui.Animate(&ui.Transition{Colors: true, Animation: design.EaseOut}))
}

// Hairline is a 1 DIP divider.
func Hairline() ui.Element {
	return ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(design.Line))
}

// SoftRule is the lighter variant, for the inside of a card.
func SoftRule() ui.Element {
	return ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(design.LineSoft))
}

// Striped paints the page ground
// with diagonal hairlines at 45 degrees. It is a Draw callback on the
// container itself, so it lands behind that container's children.
//
// The rules are drawn as rotated 1 DIP rects rather than Painter.Line:
// a diagonal Line collapses into a horizontal strip, because Line takes
// the bounding box of its endpoints. The rotation spreads past the box,
// so the drawing is clipped to it.
func Striped(e ui.Element) ui.Element {
	return e.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, design.StripeBg, 0)
		const step float32 = 8.5
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		half := (r.W + r.H) / 2
		p.Clip(r, 0, func() {
			p.Transform(ui.Rotation(45).Around(cx, cy), func() {
				for x := -half; x <= half; x += step {
					p.Fill(ui.Rect{X: cx + x, Y: cy - half, W: 1, H: 2 * half}, design.Stripe, 0)
				}
			})
		})
	})
}

// VRule is a 1 DIP vertical hairline the height of a toolbar's content.
func VRule(height float32) ui.Element {
	return ui.Box().Style(s.Width(1), s.Height(height), s.Background(design.Line), s.Margin(3, 0, 3, 0))
}

// Card is a resting surface: white, hairline, and a layered shadow that
// only just lifts it off the page.
func Card(radius float32) ui.Element {
	e := ui.Column().Style(s.Radius(radius), s.Background(design.Surface), s.BorderWidth(1), s.BorderColor(design.Line))
	return design.Shadow(e, 2)
}

// Showcase frames a component preview.
func Showcase() ui.Element {
	return ui.Column().Style(s.Radius(design.RadiusWindow), s.Background(design.Canvas), s.BorderWidth(1), s.BorderColor(design.Line), s.Overflow(s.Clip))
}

// IconButton is a 28 DIP square control holding one icon.
func IconButton(ic *ui.SVG, tip string, onClick func()) ui.Element {
	return IconButtonSized(ic, 28, 16, design.Ink3, tip, onClick)
}

// IconButtonSized is IconButton with explicit metrics, for toolbars.
func IconButtonSized(ic *ui.SVG, box, glyph float32, color s.Color, tip string, onClick func()) ui.Element {
	b := ui.ButtonBase().Style(s.Width(box), s.Height(box), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer))
	Hover(b, s.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		hover := ui.NewSignal(false)
		b.OnHover(hover.Set)
		glyphColor := func() s.Color {
			if hover.Get() {
				return design.Ink
			}
			return color
		}
		ui.Icon(ic).Style(s.FontSize(glyph), s.NoShrink(true), s.TextColor(glyphColor), ui.Animate(&ui.Transition{Animation: design.EaseOut, Colors: true}))
	})
	if tip != "" {
		b.Tooltip(tip)
	}
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// IconSwitch keeps the native switch semantics with a compact toolbar glyph.
func IconSwitch(on *ui.Signal[bool], outline, filled *ui.SVG) ui.Element {
	b := ui.SwitchBase(on).Style(s.Width(28), s.Height(28), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer), s.TextColor(design.Ink2), s.Checked(s.TextColor(design.Ink)))
	Hover(b, s.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Icon(func() *ui.SVG {
			if on.Get() {
				return filled
			}
			return outline
		}).Style(s.FontSize(16))
	})
	return b
}

// Ghost is a button with an optional icon and a label.
func Ghost(ic *ui.SVG, label string, onClick func()) ui.Element {
	b := ui.ButtonBase().Style(s.Height(32), s.Padding(0, 10, 0, 10), s.Gap(7), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer))
	Hover(b, s.Transparent, design.Hover, design.Hover2)
	b.Children(func() {

		if ic != nil {
			ui.Icon(ic).Style(s.FontSize(14), s.TextColor(design.Ink2))
		}
		ui.Text(label).Style(s.FontSize(design.SizeMD), s.FontWeight(500), s.TextColor(design.Ink))
	})
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// Quiet is a row of an icon and label that reads as a menu entry: full width,
// left aligned, hovering to a soft surface.
func Quiet(ic *ui.SVG, label string, trailing func()) ui.Element {
	b := ui.ButtonBase().Style(s.Height(32), s.Padding(0, 9, 0, 9), s.Gap(9), s.Radius(design.RadiusControl), s.Width(s.Fill), s.Cursor(s.CursorPointer))
	Hover(b, s.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Icon(ic).Style(s.FontSize(14.5), s.TextColor(design.Ink3))
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(design.Ink), s.Grow(1))
		if trailing != nil {
			trailing()
		}
	})
	b.Label(label)
	return b
}

// Tag pairs a status label with a matching tint.
func Tag(label string, fg, bg s.Color) ui.Element {
	e := ui.Row().Style(s.Height(21), s.Padding(0, 7, 0, 7), s.Radius(design.RadiusChip), s.Background(bg), s.Align(s.Center))
	e.Children(func() {
		ui.Text(label).Style(s.FontSize(design.SizeSM), s.FontWeight(500), s.TextColor(fg), s.SingleLine(true))
	})
	return e
}

// StatusTag maps a semantic state to one of the palette's tints.
func StatusTag(label, kind string) ui.Element {
	var fg, bg s.Color
	switch kind {
	case "green", "completed", "added", "success":
		fg, bg = design.GreenInk, design.GreenTint
	case "red", "failed", "deleted", "danger":
		fg, bg = design.RedInk, design.RedTint
	case "orange", "warning", "modified":
		fg, bg = design.OrangeInk, design.OrangeTint
	case "blue", "running", "info", "active":
		fg, bg = design.Link, design.InfoTint
	case "purple":
		fg, bg = design.Purple, design.PurpleTint
	case "teal":
		fg, bg = design.Teal, design.TealTint
	default:
		fg, bg = design.Ink2, design.Inset
	}
	return Tag(label, fg, bg)
}

// ToolChip is the compact "code edit / tool call" chip: a monospaced file
// name with green additions and red deletions beside it.
func ToolChip(name string, adds, dels int, onClick func()) ui.Element {
	b := ui.Row().Style(s.Height(23), s.Padding(0, 8, 0, 8), s.Gap(6), s.Radius(design.RadiusChip), s.Background(design.Surface), s.Align(s.Center))
	b = design.Shadow(b, 1)
	if onClick != nil {

		b.Style(s.Cursor(s.CursorPointer))
		b.OnClick(onClick)
	}
	b.Children(func() {
		ui.Text(name).Style(s.Font(design.Mono), s.FontSize(11), s.TextColor(design.Ink), s.SingleLine(true))
		if adds > 0 {
			ui.Textf("+%d", adds).Style(s.Font(design.Mono), s.FontSize(10.5), s.FontWeight(600), s.TextColor(design.Green))
		}
		if dels > 0 {
			ui.Textf("-%d", dels).Style(s.Font(design.Mono), s.FontSize(10.5), s.FontWeight(600), s.TextColor(design.Red))
		}
	})
	b.Label(name)
	return b
}

// Pill is a static chip: an icon and a short label on a soft surface.
func Pill(ic *ui.SVG, label string) ui.Element {
	el := ui.Row().Style(s.Gap(5), s.Padding(3, 8), s.Radius(design.RadiusChip), s.Background(design.Inset), s.Align(s.Center))
	el.Children(func() {

		if ic != nil {
			ui.Icon(ic).Style(s.FontSize(11.5), s.TextColor(design.Ink3))
		}
		ui.Text(label).Style(s.FontSize(design.SizeSM), s.TextColor(design.Ink2), s.SingleLine(true))
	})
	return el
}

// Meta displays monospace metadata beside a tool label:
// a duration, the command that ran, a line count.
func Meta(label string) ui.Element {
	e := ui.Row().Style(s.Height(18), s.Padding(0, 6, 0, 6), s.Radius(5), s.Background(design.Field), s.Align(s.Center))
	e.Children(func() {
		ui.Text(label).Style(s.Font(design.Mono), s.FontSize(10), s.TextColor(design.Ink3), s.SingleLine(true))
	})
	return e
}

// Chip is a compact context control.
func Chip(ic *ui.SVG, label string, onClick func()) ui.Element {
	b := ui.ButtonBase().Style(s.Height(26), s.Padding(0, 8, 0, 8), s.Gap(6), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer))
	Hover(b, s.Transparent, design.Hover, design.Hover2)
	b.Children(func() {

		if ic != nil {
			ui.Icon(ic).Style(s.FontSize(13), s.TextColor(design.Ink3))
		}
		ui.Text(label).Style(s.FontSize(design.SizeMD), s.FontWeight(500), s.TextColor(design.Ink), s.SingleLine(true))
	})
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// Key is a key cap, for shortcuts shown beside a menu row.
func Key(label string) ui.Element {
	e := ui.Row().Style(s.Height(20), s.Padding(0, 5, 0, 5), s.Radius(design.RadiusXS), s.BorderWidth(1), s.BorderColor(design.LineStrong), s.Background(design.Inset), s.Align(s.Center))
	e.Children(func() {
		ui.Text(label).Style(s.Font(design.Mono), s.FontSize(design.SizeXS), s.TextColor(design.Ink2))
	})
	return e
}

// SectionLabel is the small uppercase-ish caption of a sidebar section.
func SectionLabel(label string) ui.Element {
	return ui.Text(label).Style(s.FontSize(design.SizeSM), s.FontWeight(600), s.TextColor(design.Ink2), s.LetterSpacing(.08))
}

// SectionCaption is a numbered component header:
// "05  Tool Chips  Code edits and tool calls as compact chips."
func SectionCaption(number, title, description string) ui.Element {
	return ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
		ui.Text(number).Style(s.Font(design.Mono), s.FontSize(design.SizeSM), s.FontWeight(600), s.TextColor(design.Ink3))
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(design.Ink))
		if description != "" {
			ui.Text(description).Style(s.FontSize(11.5), s.TextColor(design.Ink2), s.SingleLine(true))
		}
	})
}

// PrimaryButton uses the high-contrast foreground for the current appearance.
func PrimaryButton(label string, onClick func()) ui.Element {
	b := ui.ButtonBase().Style(s.Height(32), s.Padding(0, 14, 0, 14), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer))
	Hover(b, design.Accent, design.AccentHover, design.AccentPressed).Style(s.Pressed(s.Scale(.96)))

	b.Children(func() {
		ui.Text(label).Style(s.FontSize(design.SizeMD), s.FontWeight(500), s.TextColor(design.OnAccent))
	})
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// SecondaryButton is an outlined control on white.
func SecondaryButton(label string, onClick func()) ui.Element {
	b := ui.ButtonBase().Style(s.Height(32), s.Padding(0, 12, 0, 12), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer))
	Hover(b, design.Surface, design.Hover, design.Hover2)

	b.Style(s.BorderWidth(1), s.BorderColor(design.LineStrong))
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(design.SizeMD), s.FontWeight(500), s.TextColor(design.Ink))
	})
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// QuietButton is a text-only control with no resting surface.
func QuietButton(label string, onClick func()) ui.Element {
	b := ui.ButtonBase().Style(s.Height(32), s.Padding(0, 10, 0, 10), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer))
	Hover(b, s.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(design.SizeMD), s.FontWeight(500), s.TextColor(design.Ink2))
	})
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// PillButton is the fully rounded small action used in approval cards.
func PillButton(label string, primary bool, onClick func()) ui.Element {
	b := ui.ButtonBase().Style(s.Height(28), s.Padding(0, 13, 0, 13), s.Radius(design.RadiusPill), s.Cursor(s.CursorPointer))
	if primary {
		Hover(b, design.Accent, design.AccentHover, design.AccentPressed).Style(s.Pressed(s.Scale(.96)))
		b.Children(func() {
			ui.Text(label).Style(s.FontSize(design.SizeMD), s.FontWeight(500), s.TextColor(design.OnAccent))
		})
	} else {
		Hover(b, design.Inset, design.Hover, design.Hover2)
		b.Children(func() {
			ui.Text(label).Style(s.FontSize(design.SizeMD), s.FontWeight(500), s.TextColor(design.Ink2))
		})
	}
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// Segmented is the small "Rounded | Pill" style switch under a component.
func Segmented(options []string, active int, onPick func(int)) ui.Element {
	row := ui.Row().Style(s.Gap(2), s.Padding(2), s.Radius(design.RadiusPill), s.Background(design.Inset), s.Align(s.Center))
	row.Children(func() {
		for i, label := range options {
			i, label := i, label
			b := ui.ButtonBase().Style(s.Height(22), s.Padding(0, 10, 0, 10), s.Radius(design.RadiusPill), s.Cursor(s.CursorPointer))
			if i == active {

				b.Style(s.Background(design.Surface))
				design.Shadow(b, 1)
			} else {

				b.Style(s.Background(s.Transparent))
			}
			b.Children(func() {
				color := design.Ink3
				if i == active {
					color = design.Ink
				}
				ui.Text(label).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(color))
			})
			b.Label(label)
			if onPick != nil {
				b.OnClick(func() { onPick(i) })
			}
		}
	})
	return row
}

// TaskRow presents a task with
// a status icon, a label, muted metadata and a tinted status tag.
func TaskRow(done bool, label, meta, tag, tagKind string, onClick func()) ui.Element {
	b := ui.Row().Style(s.Height(36), s.Padding(0, 11, 0, 11), s.Gap(10), s.Radius(design.RadiusPill), s.Background(design.Surface), s.Align(s.Center))
	b = design.Shadow(b, 1)
	if onClick != nil {

		b.Style(s.Cursor(s.CursorPointer))
		b.OnClick(onClick)
	}
	b.Children(func() {
		ic := CircleDot
		color := design.Ink3
		if done {
			ic, color = Check, design.Green
		}
		badge := ui.Box().Style(s.Width(20), s.Height(20), s.Radius(999), s.Background(color), s.Align(s.Center), s.Justify(s.Center))
		badge.Children(func() {
			ui.Icon(ic).Style(s.FontSize(11), s.TextColor(design.OnAccent))
		})
		ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(design.Ink), s.Grow(1), s.SingleLine(true))
		if meta != "" {
			ui.Text(meta).Style(s.FontSize(11.5), s.TextColor(design.Ink3), s.SingleLine(true))
		}
		if tag != "" {
			StatusTag(tag, tagKind)
		}
		ui.Icon(ChevronDown).Style(s.FontSize(11), s.TextColor(design.Ink3))
	})
	b.Label(label)
	return b
}

// SendButton is the round action at the composer's right corner: an arrow
// that turns into a stop square while the agent works.
func SendButton(enabled, stop bool, onClick func()) ui.Element {
	b := ui.ButtonBase().Style(s.Width(32), s.Height(32), s.Radius(design.RadiusPill), s.Cursor(s.CursorPointer))
	if enabled || stop {
		Hover(b, design.Accent, design.AccentHover, design.AccentPressed).Style(s.Pressed(s.Scale(.96)))
	} else {

		b.Style(s.Background(design.Hover2))
	}

	b.Children(func() {
		ic := ArrowUp
		color := design.OnAccent
		if stop {
			ic = Stop
		}
		if !enabled && !stop {
			color = design.Ink3
		}
		ui.Icon(ic).Style(s.FontSize(16), s.TextColor(color))
	})
	b.Label("发送")
	b.Disabled(!enabled && !stop)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// StatusDot is a 8 DIP dot with the 1.1s records-pulse animation.
func StatusDot(color s.Color, pulse bool) ui.Element {
	d := ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.Background(color))
	if pulse {

		p := activityPhase(activityClock(false), 1100*time.Millisecond, ui.EaseInOut)
		wave := func() float32 { return 1 - abs(2*p.Get()-1) }
		d.Style(s.Opacity(func() float32 { return .35 + .65*wave() }), s.Scale(func() float32 { return .8 + .2*wave() }))

	}
	return d
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// Dots is the three-dot working indicator from the loader set.
func Dots() ui.Element {
	row := ui.Row().Style(s.Gap(3), s.Align(s.Center))
	row.Children(func() {
		loop := activityPhase(activityClock(false), 1100*time.Millisecond, ui.EaseInOut)
		for i := 0; i < 3; i++ {
			phase := float32(i) * 0.16
			d := ui.Box().Style(s.Width(4.5), s.Height(4.5), s.Radius(999), s.Background(design.Ink3))

			d.Style(s.Opacity(func() float32 { return .25 + .75*(1-abs(2*mod(loop.Get()+phase, 1)-1)) }))

		}
	})
	return row
}

func mod(a, m float32) float32 {
	for a >= m {
		a -= m
	}
	return a
}

// Pressable adds the pointer cursor and click handler to an arbitrary element.
func Pressable(e ui.Element, label string, onClick func()) ui.Element {

	e.Style(s.Cursor(s.CursorPointer))
	if label != "" {
		e.Label(label)
	}
	if onClick != nil {
		e.OnClick(onClick)
	}
	return e
}
