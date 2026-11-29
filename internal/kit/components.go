package kit

import (
	"time"

	"my-codex/internal/design"

	"github.com/egoist/mygo/ui"
)

// hover paints an element's background from the pointer state. Beautiful
// UI's controls glide between hover, rest and pressed in 150ms with an
// ease-out curve rather than switching instantly.
func hover(e ui.Element, rest, hov, act ui.Color) ui.Element {
	bg := rest
	switch {
	case e.Pressed():
		bg = act
	case e.Hovered():
		bg = hov
	}
	e.Background(bg)
	return e.Transition(ui.ElementTransition{
		Colors:    true,
		Duration:  design.Base * time.Millisecond,
		Ease:      ui.CubicBezier(0, 0, .2, 1),
		Animation: nil,
	})
}

// Hairline is a 1 DIP rule, the thinnest line Beautiful UI draws.
func Hairline(c *ui.Context) ui.Element {
	return ui.Box(c).Height(1).FillWidth().Background(design.Line)
}

// SoftRule is the lighter variant, for the inside of a card.
func SoftRule(c *ui.Context) ui.Element {
	return ui.Box(c).Height(1).FillWidth().Background(design.LineSoft)
}

// Striped paints Beautiful UI's signature page ground: a near-white fill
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
			p.Transform(ui.Rotation(45), cx, cy, func() {
				for x := -half; x <= half; x += step {
					p.Fill(ui.Rect{X: cx + x, Y: cy - half, W: 1, H: 2 * half}, design.Stripe, 0)
				}
			})
		})
	})
}

// VRule is a 1 DIP vertical hairline the height of a toolbar's content.
func VRule(c *ui.Context, height float32) ui.Element {
	return ui.Box(c).Width(1).Height(height).Background(design.Line).Margin(3, 0, 3, 0)
}

// Card is a resting surface: white, hairline, and a layered shadow that
// only just lifts it off the page.
func Card(c *ui.Context, radius float32) ui.Element {
	e := ui.Column(c).Radius(radius).Background(design.Surface)
	return design.Shadow(e, 2)
}

// Showcase is the canvas card a component sits on in Beautiful UI's
// catalog: slightly gray, rounded like a window, with a hairline.
func Showcase(c *ui.Context) ui.Element {
	return ui.Column(c).Radius(design.RadiusWindow).Background(design.Canvas).
		Border(1, design.Line).Clip()
}

// IconButton is a 28 DIP square control holding one icon.
func IconButton(c *ui.Context, ic *ui.SVG, tip string, onClick func()) ui.Element {
	return IconButtonSized(c, ic, 28, 14, design.Ink3, tip, onClick)
}

// IconButtonSized is IconButton with explicit metrics, for toolbars.
func IconButtonSized(c *ui.Context, ic *ui.SVG, box, glyph float32, color ui.Color, tip string, onClick func()) ui.Element {
	b := ui.ButtonBase(c).Size(box, box).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
	hover(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		glyphColor := color
		if b.Hovered() {
			glyphColor = design.Ink
		}
		ui.Icon(c, ic).FontSize(glyph).TextColor(glyphColor).
			Transition(ui.ElementTransition{Colors: true, Duration: design.Base * time.Millisecond})
	})
	if tip != "" {
		b.Tooltip(tip)
	}
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// Ghost is a button with an optional icon and a label.
func Ghost(c *ui.Context, ic *ui.SVG, label string, onClick func()) ui.Element {
	b := ui.ButtonBase(c).Height(32).PaddingX(10).Gap(7).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
	hover(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		if ic != nil {
			ui.Icon(c, ic).FontSize(14).TextColor(design.Ink2)
		}
		ui.Text(c, label).FontSize(design.SizeMD).FontWeight(500).TextColor(design.Ink)
	})
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// Quiet is a row of an icon and label that reads as a menu entry: full width,
// left aligned, hovering to a soft surface.
func Quiet(c *ui.Context, ic *ui.SVG, label string, trailing func()) ui.Element {
	b := ui.ButtonBase(c).Height(32).PaddingX(9).Gap(9).Radius(design.RadiusControl).FillWidth().Cursor(ui.CursorPointer)
	hover(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Icon(c, ic).FontSize(14.5).TextColor(design.Ink3)
		ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(design.Ink).Grow(1)
		if trailing != nil {
			trailing()
		}
	})
	b.Label(label)
	return b
}

// Tag is a small tinted status label, the way Beautiful UI colors tags:
// an 18% wash of the hue behind darker ink of the same hue.
func Tag(c *ui.Context, label string, fg, bg ui.Color) ui.Element {
	e := ui.Row(c).Height(21).PaddingX(7).Radius(design.RadiusChip).Background(bg).AlignItems(ui.Center)
	e.Children(func() {
		ui.Text(c, label).FontSize(design.SizeSM).FontWeight(500).TextColor(fg).SingleLine()
	})
	return e
}

// StatusTag maps a semantic state to one of the palette's tints.
func StatusTag(c *ui.Context, label, kind string) ui.Element {
	var fg, bg ui.Color
	switch kind {
	case "green", "completed", "added", "success":
		fg, bg = design.Green, design.GreenTint
	case "red", "failed", "deleted", "danger":
		fg, bg = design.Red, design.RedTint
	case "orange", "warning", "modified":
		fg, bg = design.Orange, design.OrangeTint
	case "blue", "running", "info", "active":
		fg, bg = design.AccentInk, design.AccentTint
	case "purple":
		fg, bg = design.Purple, design.PurpleTint
	case "teal":
		fg, bg = design.Teal, design.TealTint
	default:
		fg, bg = design.Ink2, design.Inset
	}
	return Tag(c, label, fg, bg)
}

// ToolChip is the compact "code edit / tool call" chip: a monospaced file
// name with green additions and red deletions beside it.
func ToolChip(c *ui.Context, name string, adds, dels int, onClick func()) ui.Element {
	b := ui.Row(c).Height(23).PaddingX(8).Gap(6).Radius(design.RadiusChip).
		Background(design.Surface).AlignItems(ui.Center)
	b = design.Shadow(b, 1)
	if onClick != nil {
		b.Cursor(ui.CursorPointer)
		b.OnClick(onClick)
	}
	b.Children(func() {
		ui.Text(c, name).Font(design.Mono).FontSize(11).TextColor(design.Ink).SingleLine()
		if adds > 0 {
			ui.Textf(c, "+%d", adds).Font(design.Mono).FontSize(10.5).
				FontWeight(600).TextColor(design.Green)
		}
		if dels > 0 {
			ui.Textf(c, "-%d", dels).Font(design.Mono).FontSize(10.5).
				FontWeight(600).TextColor(design.Red)
		}
	})
	b.Label(name)
	return b
}

// Pill is a static chip: an icon and a short label on a soft surface.
func Pill(c *ui.Context, ic *ui.SVG, label string) ui.Element {
	el := ui.Row(c).Gap(5).Padding(3, 8).Radius(design.RadiusChip).Background(design.Inset).AlignItems(ui.Center)
	el.Children(func() {
		if ic != nil {
			ui.Icon(c, ic).FontSize(11.5).TextColor(design.Ink3)
		}
		ui.Text(c, label).FontSize(design.SizeSM).TextColor(design.Ink2).SingleLine()
	})
	return el
}

// Meta is the muted monospace pill Beautiful UI puts beside a tool label:
// a duration, the command that ran, a line count.
func Meta(c *ui.Context, label string) ui.Element {
	e := ui.Row(c).Height(18).PaddingX(6).Radius(5).Background(design.Field).AlignItems(ui.Center)
	e.Children(func() {
		ui.Text(c, label).Font(design.Mono).FontSize(10).TextColor(design.Ink3).SingleLine()
	})
	return e
}

// Chip is an interactive rounded control, the context row above the
// composer. Beautiful UI uses 6–8 DIP corners rather than a full pill.
func Chip(c *ui.Context, ic *ui.SVG, label string, onClick func()) ui.Element {
	b := ui.ButtonBase(c).Height(26).PaddingX(8).Gap(6).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
	hover(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		if ic != nil {
			ui.Icon(c, ic).FontSize(13).TextColor(design.Ink3)
		}
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(design.Ink).SingleLine()
	})
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// Key is a key cap, for shortcuts shown beside a menu row.
func Key(c *ui.Context, label string) ui.Element {
	e := ui.Row(c).Padding(1, 6).Radius(design.RadiusChip).Border(1, design.Line).
		Background(design.Surface).AlignItems(ui.Center)
	e.Children(func() {
		ui.Text(c, label).Font(design.Mono).FontSize(10.5).TextColor(design.Ink3)
	})
	return e
}

// SectionLabel is the small uppercase-ish caption of a sidebar section.
func SectionLabel(c *ui.Context, label string) ui.Element {
	return ui.Text(c, label).FontSize(design.SizeSM).FontWeight(600).
		TextColor(design.Ink2).LetterSpacing(.08)
}

// SectionCaption is the numbered header of a Beautiful UI component:
// "05  Tool Chips  Code edits and tool calls as compact chips."
func SectionCaption(c *ui.Context, number, title, description string) ui.Element {
	return ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
		ui.Text(c, number).Font(design.Mono).FontSize(design.SizeSM).
			FontWeight(600).TextColor(design.Ink3)
		ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(design.Ink)
		if description != "" {
			ui.Text(c, description).FontSize(11.5).TextColor(design.Ink2).SingleLine()
		}
	})
}

// PrimaryButton is the blue action: 32 DIP tall, 8 DIP corners, white
// label, and a small press scale like Beautiful UI's active state.
func PrimaryButton(c *ui.Context, label string, onClick func()) ui.Element {
	b := ui.ButtonBase(c).Height(32).PaddingX(14).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
	bg := design.Accent
	if b.Pressed() {
		bg = design.AccentPressed
		b.Scale(.96, .96)
	} else if b.Hovered() {
		bg = design.AccentHover
	}
	b.Background(bg)
	b.Transition(ui.ElementTransition{Colors: true, Duration: design.Base * time.Millisecond})
	b.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(design.OnAccent)
	})
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// SecondaryButton is an outlined control on white.
func SecondaryButton(c *ui.Context, label string, onClick func()) ui.Element {
	b := ui.ButtonBase(c).Height(32).PaddingX(12).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
	hover(b, design.Surface, design.Hover, design.Hover2)
	b.Border(1, design.LineStrong)
	b.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(design.Ink)
	})
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// QuietButton is a text-only control with no resting surface.
func QuietButton(c *ui.Context, label string, onClick func()) ui.Element {
	b := ui.ButtonBase(c).Height(32).PaddingX(10).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
	hover(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(design.Ink2)
	})
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// PillButton is the fully rounded small action used in approval cards.
func PillButton(c *ui.Context, label string, primary bool, onClick func()) ui.Element {
	b := ui.ButtonBase(c).Height(28).PaddingX(13).Radius(design.RadiusPill).Cursor(ui.CursorPointer)
	if primary {
		bg := design.Accent
		if b.Pressed() {
			bg = design.AccentPressed
			b.Scale(.96, .96)
		} else if b.Hovered() {
			bg = design.AccentHover
		}
		b.Background(bg)
		b.Children(func() {
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(design.OnAccent)
		})
	} else {
		hover(b, design.Inset, design.Hover, design.Hover2)
		b.Children(func() {
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(design.Ink2)
		})
	}
	b.Label(label)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// Segmented is the small "Rounded | Pill" style switch under a component.
func Segmented(c *ui.Context, options []string, active int, onPick func(int)) ui.Element {
	row := ui.Row(c).Gap(2).Padding(2).Radius(design.RadiusPill).Background(design.Inset).AlignItems(ui.Center)
	row.Children(func() {
		for i, label := range options {
			i, label := i, label
			b := ui.ButtonBase(c).Height(22).PaddingX(10).Radius(design.RadiusPill).Cursor(ui.CursorPointer)
			if i == active {
				b.Background(design.Surface)
				design.Shadow(b, 1)
			} else {
				b.Background(ui.Transparent)
			}
			b.Children(func() {
				color := design.Ink3
				if i == active {
					color = design.Ink
				}
				ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(color)
			})
			b.Label(label)
			if onPick != nil {
				b.OnClick(func() { onPick(i) })
			}
		}
	})
	return row
}

// TaskRow is Beautiful UI's "capsule" task row: a white rounded strip with
// a status icon, a label, muted metadata and a tinted status tag.
func TaskRow(c *ui.Context, done bool, label, meta, tag, tagKind string, onClick func()) ui.Element {
	b := ui.Row(c).Height(36).PaddingX(11).Gap(10).Radius(design.RadiusPill).
		Background(design.Surface).AlignItems(ui.Center)
	b = design.Shadow(b, 1)
	if onClick != nil {
		b.Cursor(ui.CursorPointer)
		b.OnClick(onClick)
	}
	b.Children(func() {
		ic := CircleDot
		color := design.Ink3
		if done {
			ic, color = Check, design.Green
		}
		badge := ui.Box(c).Size(20, 20).Radius(999).Background(color).AlignItems(ui.Center).Justify(ui.Center)
		badge.Children(func() {
			ui.Icon(c, ic).FontSize(11).TextColor(design.OnAccent)
		})
		ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(design.Ink).Grow(1).SingleLine()
		if meta != "" {
			ui.Text(c, meta).FontSize(11.5).TextColor(design.Ink3).SingleLine()
		}
		if tag != "" {
			StatusTag(c, tag, tagKind)
		}
		ui.Icon(c, ChevronDown).FontSize(11).TextColor(design.Ink3)
	})
	b.Label(label)
	return b
}

// SendButton is the round action at the composer's right corner: an arrow
// that turns into a stop square while the agent works.
func SendButton(c *ui.Context, enabled, stop bool, onClick func()) ui.Element {
	b := ui.ButtonBase(c).Size(30, 30).Radius(999).Cursor(ui.CursorPointer)
	if enabled || stop {
		bg := design.Accent
		if b.Pressed() {
			bg = design.AccentPressed
			b.Scale(.96, .96)
		} else if b.Hovered() {
			bg = design.AccentHover
		}
		b.Background(bg)
	} else {
		b.Background(design.Hover2)
	}
	b.Transition(ui.ElementTransition{Colors: true, Duration: design.Base * time.Millisecond})
	b.Children(func() {
		ic := ArrowUp
		color := design.OnAccent
		if stop {
			ic = Stop
		}
		if !enabled && !stop {
			color = design.Ink3
		}
		ui.Icon(c, ic).FontSize(14).TextColor(color)
	})
	b.Label("发送")
	b.Disabled(!enabled && !stop)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// StatusDot is a 8 DIP dot with the 1.1s records-pulse animation.
func StatusDot(c *ui.Context, color ui.Color, pulse bool) ui.Element {
	d := ui.Box(c).Size(8, 8).Radius(999).Background(color)
	if pulse {
		p := d.Loop("pulse", 1100*time.Millisecond, ui.EaseInOut)
		d.Opacity(0.35 + 0.65*(1-abs(2*p-1)))
		d.Scale(0.8+0.2*(1-abs(2*p-1)), 0.8+0.2*(1-abs(2*p-1)))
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
func Dots(c *ui.Context) ui.Element {
	row := ui.Row(c).Gap(3).AlignItems(ui.Center)
	row.Children(func() {
		for i := 0; i < 3; i++ {
			phase := float32(i) * 0.16
			d := ui.Box(c).Size(4.5, 4.5).Radius(999).Background(design.Ink3)
			p := d.Loop("dots", 1100*time.Millisecond, ui.EaseInOut)
			p = mod(p+phase, 1)
			a := float32(0.25)
			if p < 0.5 {
				a = 0.25 + 0.75*(p/0.5)
			} else {
				a = 0.25 + 0.75*((1-p)/0.5)
			}
			d.Opacity(a)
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
	e.Cursor(ui.CursorPointer)
	if label != "" {
		e.Label(label)
	}
	if onClick != nil {
		e.OnClick(onClick)
	}
	return e
}
