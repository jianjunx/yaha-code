package kit

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"my-codex/internal/design"
)

var thinkingStar = icon(`<path fill="currentColor" stroke="none" d="M12 2C13.5 9 15 10.5 22 12C15 13.5 13.5 15 12 22C10.5 15 9 13.5 2 12C9 10.5 10.5 9 12 2Z"/>`)

// Flow sweeps a soft highlight left to right while the element is visible.
func Flow(e ui.Element) ui.Element {
	phase := ui.Loop(1400*time.Millisecond, ui.Linear)
	ui.Effect(func() { phase.Get(); e.Repaint() })
	return e.Draw(func(p *ui.Painter, r ui.Rect) {
		if p.Preferences().ReduceMotion {
			return
		}
		band := max(float32(28), r.W*.3)
		p.Clip(r, design.RadiusChip, func() {
			p.FillGradient(ui.Rect{X: r.X - band + phase.Peek()*(r.W+band), Y: r.Y, W: band, H: r.H}, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
				{Color: s.Transparent, At: 0}, {Color: design.Accent.Alpha(.12), At: .5}, {Color: s.Transparent, At: 1},
			}}, 0)
		})
	})
}

// StatusMark is the icon that carries a row's state: the color it is given
// when the row is idle — the same ink as its text — and a slow breath while
// something is running. It replaces the separate dot, so the mark that names
// the row is the mark that says how it is doing.
func StatusMark(ic *ui.SVG, size float32, color s.Color, busy bool) ui.Element {
	c := ui.Current()
	e := ui.Icon(ic).Style(s.FontSize(size), s.TextColor(color))
	if !busy {
		return e
	}

	p := ui.Loop(1100*time.Millisecond, ui.EaseInOut)

	e.Style(s.Opacity(func() float32 {
		if c.Preferences().ReduceMotion {
			return 1
		}
		return 0.72 + 0.28*(1-abs(2*p.Get()-1))
	}))
	return e
}

// LoadingState shows a pixel grid, text shimmer and elapsed time.
func LoadingState(label string, started time.Time) {
	loadingState(label, started, false)
}

// ThinkingState shows a twinkling star while the model prepares its next step.
func ThinkingState(label string, started time.Time) {
	loadingState(label, started, true)
}

func loadingState(label string, started time.Time, thinking bool) {
	c := ui.Current()
	row := ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(8, 0)).Role(ui.RoleStatus).Label(label)

	phase := ui.Loop(1400*time.Millisecond, ui.Linear)
	if started.IsZero() {
		started = c.Now()
	}
	elapsed := func() float64 { phase.Get(); return max(0, c.Now().Sub(started).Seconds()) }
	row.Children(func() {
		if thinking {
			star := ui.Icon(thinkingStar).Style(s.FontSize(15), s.TextColor(design.Ink3))
			glow := func() float32 {
				if c.Preferences().ReduceMotion {
					return 1
				}
				return .35 + .65*(1-abs(2*phase.Get()-1))
			}

			star.Style(s.Opacity(glow))
		} else {
			dots := ui.Box().Style(s.Width(15), s.Height(15)).Draw(func(p *ui.Painter, r ui.Rect) {
				for i := range 9 {
					wave := (1 + float32(math.Sin(float64(phase.Peek()*2*math.Pi-float32(i%3+i/3)*.8)))) / 2
					p.Fill(ui.Rect{X: r.X + float32(i%3)*5.5, Y: r.Y + float32(i/3)*5.5, W: 4, H: 4}, design.Ink.Alpha(.15+.85*wave), 1)
				}
			})
			ui.Effect(func() { phase.Get(); dots.Repaint() })
		}
		chars := []rune(label)
		spans := func() []ui.Span {
			phase := phase.Get()
			spans := make([]ui.Span, 0, len(chars))
			for i, ch := range chars {
				intensity := max(float32(0), 1-float32(math.Abs(float64(float32(i)/float32(max(1, len(chars)-1))-(phase*1.6-.3))))/.3)
				spans = append(spans, ui.Span{Text: string(ch), Style: s.TextColor(design.Ink2.Mix(design.Ink, intensity))})
			}
			return spans
		}
		ui.Spans(spans).Style(s.FontSize(12.5), s.SingleLine(true))
		ui.Text(func() string { return fmt.Sprintf("%.1fs", elapsed()) }).Style(s.Font(design.Mono), s.FontSize(design.SizeXS), s.TextColor(design.Ink2))
	})
}
