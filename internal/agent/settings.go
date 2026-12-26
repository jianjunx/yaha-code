package agent

import (
	"my-codex/internal/design"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// appearanceTile is one preview: a small window, its label and a radio dot.
func (a *App) appearanceTile(ap appearance) {
	active := a.themeMode == ap.value
	tile := ui.ButtonBase().Style(s.Height(118), s.Grow(1), s.Direction(s.Vertical), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer), s.Padding(5, 5, 6, 5))
	hoverSurface(tile, s.Transparent, design.Hover, design.Hover2)
	tile.Children(func() {
		preview := ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Radius(design.RadiusChip), s.Overflow(s.Clip), s.Padding(5), s.Gap(0))

		preview.Style(s.BorderWidth(1), s.BorderColor(design.Line))
		preview.Children(func() {
			if ap.value == "system" {
				a.halfPreview(false)
				a.halfPreview(true)
				return
			}
			a.miniWindow(ap.value == "dark")
		})
		ui.Row().Style(s.Height(26), s.Padding(0, 2, 0, 2), s.Gap(7), s.Align(s.Center)).Children(func() {
			dot := ui.Box().Style(s.Width(12), s.Height(12), s.Radius(999))
			if active {
				dot.Style(s.BorderWidth(4), s.BorderColor(design.Accent))
			} else {
				dot.Style(s.BorderWidth(1), s.BorderColor(design.Focus))
			}
			ui.Text(ap.label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(design.Ink), s.SingleLine(true), s.Ellipsis("…"))
		})
	})
	if active {
		tile.Style(s.BorderWidth(1), s.BorderColor(design.Accent))
	} else {
		tile.Style(s.BorderWidth(1), s.BorderColor(s.Transparent))
	}
	tile.Label(ap.label)
	tile.Tooltip(ap.hint)
	tile.OnClick(a.action(func() { a.setThemeMode(ap.value) }))
}

// miniWindow is the miniature of the app: a sidebar beside a reading column
// with a card, drawn in one mode's palette.
func (a *App) miniWindow(dark bool) {
	p := design.Look(dark)

	win := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(4), s.Background(p.Ground), s.Padding(5)).Children(func() {
		ui.Box().Style(s.Width(38), s.Height(s.Fill), s.Radius(3), s.Background(p.Surface))
		ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
			ui.Box().Style(s.Height(14), s.Width(s.Fill), s.Radius(3), s.Background(p.Surface))
			ui.Row().Style(s.Gap(3)).Children(func() {
				ui.Box().Style(s.Height(9), s.Grow(1), s.Radius(3), s.Background(p.Inset))

				ui.Box().Style(s.Height(9), s.Width(22), s.Radius(3), s.Background(p.Accent))
			})

			ui.Box().Style(s.Height(9), s.Width(s.Percent(62)), s.Radius(3), s.Background(p.Inset))
		})
	})
	win.Label("预览")
}

// halfPreview is half of the "follow the system" tile: one mode's ground and
// a sheet of its surface, so the tile shows both.
func (a *App) halfPreview(dark bool) {
	p := design.Look(dark)

	ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Background(p.Ground), s.Padding(6, 5), s.Gap(4)).Children(func() {
		sheet := ui.Box().Style(s.Height(12), s.Width(s.Fill), s.Radius(3), s.Background(p.Surface), s.BorderWidth(1), s.BorderColor(p.Line))
		sheet.Label("纸")

		ui.Box().Style(s.Height(6), s.Width(s.Percent(72)), s.Radius(3), s.Background(p.LineStrong))

		ui.Box().Style(s.Height(6), s.Width(s.Percent(48)), s.Radius(3), s.Background(p.LineStrong))
	})
}
