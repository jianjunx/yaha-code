package agent

import (
	"my-codex/internal/design"

	"github.com/egoist/mygo/ui"
)

// appearanceTile is one preview: a small window, its label and a radio dot.
func (a *App) appearanceTile(c *ui.Context, ap appearance) {
	active := a.themeMode == ap.value
	tile := ui.ButtonBase(c).Height(118).Grow(1).Column().Radius(design.RadiusControl).
		Cursor(ui.CursorPointer).Padding(5, 5, 6, 5)
	hoverSurface(tile, ui.Transparent, design.Hover, design.Hover2)
	tile.Children(func() {
		preview := ui.Row(c).FillWidth().Grow(1).Radius(design.RadiusChip).
			Clip().Padding(5).Gap(0)
		preview.Border(1, design.Line)
		preview.Children(func() {
			if ap.value == "system" {
				a.halfPreview(c, false)
				a.halfPreview(c, true)
				return
			}
			a.miniWindow(c, ap.value == "dark")
		})
		ui.Row(c).Height(26).Padding(0, 2, 0, 2).Gap(7).AlignItems(ui.Center).Children(func() {
			dot := ui.Box(c).Size(12, 12).Radius(999)
			if active {
				dot.Border(4, design.Accent)
			} else {
				dot.Border(1, design.LineStrong)
			}
			ui.Text(c, ap.label).FontSize(12).FontWeight(500).TextColor(design.Ink).
				SingleLine().Ellipsis("…")
		})
	})
	if active {
		tile.Border(1, design.Accent)
	} else {
		tile.Border(1, ui.Transparent)
	}
	tile.Label(ap.label)
	tile.Tooltip(ap.hint)
	tile.OnClick(func() { a.setThemeMode(ap.value) })
}

// miniWindow is the miniature of the app: a sidebar beside a reading column
// with a card, drawn in one mode's palette.
func (a *App) miniWindow(c *ui.Context, dark bool) {
	p := design.Look(dark)
	win := ui.Row(c).Fill().Gap(4).Background(p.Ground).Padding(5).Children(func() {
		ui.Box(c).Width(38).FillHeight().Radius(3).Background(p.Surface)
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			ui.Box(c).Height(14).FillWidth().Radius(3).Background(p.Surface)
			ui.Row(c).Gap(3).Children(func() {
				ui.Box(c).Height(9).Grow(1).Radius(3).Background(p.Inset)
				ui.Box(c).Height(9).Width(22).Radius(3).Background(p.Accent)
			})
			ui.Box(c).Height(9).WidthPercent(62).Radius(3).Background(p.Inset)
		})
	})
	win.Label("预览")
}

// halfPreview is half of the "follow the system" tile: one mode's ground and
// a sheet of its surface, so the tile shows both.
func (a *App) halfPreview(c *ui.Context, dark bool) {
	p := design.Look(dark)
	ui.Column(c).Grow(1).FillHeight().Background(p.Ground).Padding(6, 5).Gap(4).Children(func() {
		sheet := ui.Box(c).Height(12).FillWidth().Radius(3).Background(p.Surface).Border(1, p.Line)
		sheet.Label("纸")
		ui.Box(c).Height(6).WidthPercent(72).Radius(3).Background(p.LineStrong)
		ui.Box(c).Height(6).WidthPercent(48).Radius(3).Background(p.LineStrong)
	})
}
