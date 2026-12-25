package kit

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"my-codex/internal/design"
)

var thinkingStar = icon(`<path fill="currentColor" stroke="none" d="M12 2C13.5 9 15 10.5 22 12C15 13.5 13.5 15 12 22C10.5 15 9 13.5 2 12C9 10.5 10.5 9 12 2Z"/>`)

// Flow sweeps a soft highlight left to right while the element is visible.
func Flow(e ui.Element) ui.Element {
	phase := e.Timeline("flow", ui.TimelineOptions{Repeat: ui.RepeatForever}).Tween(ui.Tween{From: 0, To: 1, Duration: 1400 * time.Millisecond, Ease: ui.Linear})
	return e.Draw(func(p *ui.Painter, r ui.Rect) {
		if p.Preferences().ReduceMotion {
			return
		}
		band := max(float32(28), r.W*.3)
		p.Clip(r, design.RadiusChip, func() {
			p.FillGradient(ui.Rect{X: r.X - band + phase*(r.W+band), Y: r.Y, W: band, H: r.H}, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
				{Color: ui.Transparent, At: 0}, {Color: design.Accent.Alpha(.12), At: .5}, {Color: ui.Transparent, At: 1},
			}}, 0)
		})
	})
}

// StatusMark is the icon that carries a row's state: the color it is given
// when the row is idle — the same ink as its text — and a slow breath while
// something is running. It replaces the separate dot, so the mark that names
// the row is the mark that says how it is doing.
func StatusMark(c *ui.Context, ic *ui.SVG, size float32, color ui.Color, busy bool) ui.Element {
	e := ui.Icon(c, ic).FontSize(size).TextColor(color)
	if !busy || c.Preferences().ReduceMotion {
		return e
	}
	p := e.Loop("pulse", 1100*time.Millisecond, ui.EaseInOut)
	e.Opacity(0.72 + 0.28*(1-abs(2*p-1)))
	return e
}

// LoadingState shows a pixel grid, text shimmer and elapsed time.
func LoadingState(c *ui.Context, label string, started time.Time) {
	loadingState(c, label, started, false)
}

// ThinkingState shows a twinkling star while the model prepares its next step.
func ThinkingState(c *ui.Context, label string, started time.Time) {
	loadingState(c, label, started, true)
}

func loadingState(c *ui.Context, label string, started time.Time, thinking bool) {
	row := ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(8, 0).Role(ui.RoleStatus).Label(label)
	phase := row.Timeline("loading", ui.TimelineOptions{Repeat: ui.RepeatForever, NonMotion: true}).Tween(ui.Tween{From: 0, To: 1, Duration: 1400 * time.Millisecond, Ease: ui.Linear})
	if started.IsZero() {
		started = *ui.Local(row, "started", func() time.Time { return c.Now() })
	}
	elapsed := max(0, c.Now().Sub(started).Seconds())
	row.Children(func() {
		if thinking {
			star := ui.Icon(c, thinkingStar).FontSize(15).TextColor(design.Ink3)
			if !c.Preferences().ReduceMotion {
				glow := .35 + .65*(1-abs(2*phase-1))
				star.Opacity(glow)
			}
		} else {
			ui.Box(c).Size(15, 15).Draw(func(p *ui.Painter, r ui.Rect) {
				for i := range 9 {
					wave := (1 + float32(math.Sin(float64(phase*2*math.Pi-float32(i%3+i/3)*.8)))) / 2
					p.Fill(ui.Rect{X: r.X + float32(i%3)*5.5, Y: r.Y + float32(i/3)*5.5, W: 4, H: 4}, design.Ink.Alpha(.15+.85*wave), 1)
				}
			})
		}
		chars := []rune(label)
		spans := make([]ui.Span, 0, len(chars))
		for i, ch := range chars {
			intensity := max(float32(0), 1-float32(math.Abs(float64(float32(i)/float32(max(1, len(chars)-1))-(phase*1.6-.3))))/.3)
			spans = append(spans, ui.Span{Text: string(ch), Color: design.Ink2.Mix(design.Ink, intensity)})
		}
		ui.RichText(c, spans...).FontSize(12.5).SingleLine()
		ui.Text(c, fmt.Sprintf("%.1fs", elapsed)).Font(design.Mono).FontSize(design.SizeXS).TextColor(design.Ink2)
	})
}
