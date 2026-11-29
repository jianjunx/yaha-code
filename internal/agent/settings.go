package agent

import (
	"path/filepath"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/ui"
)

// customizations is the settings page: the appearance of the window, and a
// read-out of the choices the composer holds.
func (a *App) customizations(c *ui.Context) {
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Width(640).AlignSelf(ui.Center).Padding(30, 26, 40, 26).Gap(16).
			Children(func() {
				ui.Text(c, "Customizations").FontSize(21).FontWeight(600).
					TextColor(design.Ink).LetterSpacing(-.4)
				ui.Text(c, "外观、模型和权限，都记在这台机器上。").
					FontSize(12.5).TextColor(design.Ink2)

				a.appearanceSection(c)
				a.workspaceSection(c)
			})
	})
}

// appearanceSection is the three theme choices as preview tiles: each one
// draws a miniature of the window in its own palette, so the choice is made
// by looking rather than by reading.
func (a *App) appearanceSection(c *ui.Context) {
	card := ui.Column(c).Radius(design.RadiusCard).Background(design.Surface).
		Border(1, design.Line).Clip()
	card = design.Shadow(card, 1)
	card.Children(func() {
		ui.Row(c).Height(42).Padding(0, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, kit.CircleHalf).FontSize(13).TextColor(design.Ink3)
			ui.Text(c, "外观").FontSize(12.8).FontWeight(600).TextColor(design.Ink).Grow(1)
			kit.Key(c, "⇧⌘L")
		})
		kit.Hairline(c)
		ui.Row(c).Padding(14, 14, 16, 14).Gap(10).Children(func() {
			for _, ap := range appearances {
				a.appearanceTile(c, ap)
			}
		})
	})
}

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

// workspaceSection shows the folder this window works in.
func (a *App) workspaceSection(c *ui.Context) {
	card := ui.Column(c).Radius(design.RadiusCard).Background(design.Surface).
		Border(1, design.Line).Clip()
	card = design.Shadow(card, 1)
	card.Children(func() {
		ui.Row(c).Height(42).Padding(0, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, kit.Folder).FontSize(13).TextColor(design.Ink3)
			ui.Text(c, "工作区").FontSize(12.8).FontWeight(600).TextColor(design.Ink).Grow(1)
			kit.QuietButton(c, "切换…", a.pickFolder)
		})
		kit.Hairline(c)
		ui.Column(c).Padding(12, 14).Gap(3).Children(func() {
			ui.Text(c, filepath.Base(a.workdir())).FontSize(12.5).FontWeight(500).
				TextColor(design.Ink)
			ui.Text(c, a.workdir()).Font(design.Mono).FontSize(10.5).
				TextColor(design.Ink3).SingleLine().Ellipsis("…")
		})
	})
}
