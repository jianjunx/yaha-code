package kit

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"my-codex/internal/design"
)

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

// LoadingState follows Beautiful UI's pixel grid, text shimmer and elapsed time.
func LoadingState(c *ui.Context, label string, started time.Time) {
	row := ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(8, 0).Role(ui.RoleStatus).Label(label)
	phase := row.Timeline("loading", ui.TimelineOptions{Repeat: ui.RepeatForever, NonMotion: true}).Tween(ui.Tween{From: 0, To: 1, Duration: 1400 * time.Millisecond, Ease: ui.Linear})
	if started.IsZero() {
		started = *ui.Local(row, "started", func() time.Time { return c.Now() })
	}
	elapsed := max(0, c.Now().Sub(started).Seconds())
	row.Children(func() {
		ui.Box(c).Size(15, 15).Draw(func(p *ui.Painter, r ui.Rect) {
			for i := range 9 {
				wave := (1 + float32(math.Sin(float64(phase*2*math.Pi-float32(i%3+i/3)*.8)))) / 2
				p.Fill(ui.Rect{X: r.X + float32(i%3)*5.5, Y: r.Y + float32(i/3)*5.5, W: 4, H: 4}, design.Ink.Alpha(.15+.85*wave), 1)
			}
		})
		chars := []rune(label)
		spans := make([]ui.Span, 0, len(chars))
		for i, ch := range chars {
			intensity := max(float32(0), 1-float32(math.Abs(float64(float32(i)/float32(max(1, len(chars)-1))-(phase*1.6-.3))))/.3)
			spans = append(spans, ui.Span{Text: string(ch), Color: design.Ink3.Mix(design.Ink, intensity)})
		}
		ui.RichText(c, spans...).FontSize(12.5).SingleLine()
		ui.Text(c, fmt.Sprintf("%.1fs", elapsed)).Font(design.Mono).FontSize(11).TextColor(design.Ink3)
	})
}
