package agent

import (
	"my-codex/internal/design"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) appearanceTile(ap appearance) {
	active := a.themeMode == ap.value
	border, ink := design.LineStrong, design.Ink2
	if active {
		border, ink = design.Accent, design.Ink
	}
	tile := ui.ButtonBase().Style(s.Width(0), s.Grow(1), s.Direction(s.Vertical), s.Radius(design.RadiusControl),
		s.Cursor(s.CursorPointer), s.Padding(5), s.Gap(4), s.BorderWidth(1), s.BorderColor(border))
	hoverSurface(tile, s.Transparent, design.Hover, design.Hover2)
	tile.Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(100), s.Radius(design.RadiusChip), s.Overflow(s.Clip)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				if ap.value == "system" {
					// Use one window across both halves so the layout lines up.
					miniWindow(p, r, false)
					p.Clip(ui.Rect{X: r.X + r.W/2, Y: r.Y, W: r.W / 2, H: r.H}, 0, func() { miniWindow(p, r, true) })
					return
				}
				miniWindow(p, r, ap.value == "dark")
			})
		ui.Row().Style(s.Height(26), s.Gap(7), s.Align(s.Center)).Children(func() {
			dot := ui.Box().Style(s.Width(12), s.Height(12), s.Radius(999))
			if active {
				dot.Style(s.BorderWidth(4), s.BorderColor(design.Accent))
			} else {
				dot.Style(s.BorderWidth(1), s.BorderColor(design.Focus))
			}
			ui.Text(ap.label).Style(s.FontSize(design.SizeSM), s.FontWeight(500), s.TextColor(ink))
		})
	})
	tile.Label(ap.label).AccessSelected(active).Tooltip(ap.hint)
	tile.OnClick(a.action(func() { a.setThemeMode(ap.value) }))
}

// miniWindow mirrors the rounded workspace between the project list and tool rail.
func miniWindow(p *ui.Painter, r ui.Rect, dark bool) {
	c := design.Look(dark)
	fill := func(x, y, w, h, radius float32, color s.Color) {
		p.Fill(ui.Rect{X: r.X + x, Y: r.Y + y, W: w, H: h}, color, radius)
	}
	side, rail := r.W*.24, float32(14)
	main := r.W - side - rail
	p.Fill(r, c.Page, design.RadiusChip)
	fill(side, 0, main, r.H, 6, c.Surface)
	for i, color := range []s.Color{s.Hex("#ff6058"), s.Hex("#ffbd44"), s.Hex("#28c840")} {
		fill(6+float32(i)*6, 6, 4, 4, 2, color)
	}
	fill(5, 18, side-10, 10, 3, c.AccentTint)
	for i, width := range []float32{.62, .48, .55} {
		fill(8, 36+float32(i)*10, side*width, 3, 1.5, c.Ink3.Alpha(.42))
		fill(r.W-9, 10+float32(i)*11, 5, 5, 1.5, c.Ink3.Alpha(.65))
	}
	fill(side+5, 4, main*.32, 9, 3, c.AccentTint)
	fill(side, 16, main, 1, 0, c.Line)
	fill(side+12, 30, main*.37, 5, 2.5, c.Ink2)
	fill(side+12, 43, main*.76, 3, 1.5, c.Ink3.Alpha(.5))
	fill(side+12, 51, main*.56, 3, 1.5, c.Ink3.Alpha(.5))
	fill(side+10, r.H-30, main-20, 20, 5, c.Field)
	fill(side+main-26, r.H-25, 10, 10, 5, c.Accent)
}
