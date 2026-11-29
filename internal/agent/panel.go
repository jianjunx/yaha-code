package agent

import (
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/ui"
)

// Panel is which tool the right-hand strip shows.
type Panel int

const (
	PanelNone Panel = iota
	PanelExplorer
	PanelSearch
	PanelGit
)

// The right strip's metrics: a rail of views and the panel beside it.
const (
	railWidth  float32 = 42
	panelWidth float32 = 306
)

// sideWidth is the room the strip takes from the page.
func (a *App) sideWidth() float32 {
	w := railWidth
	if a.panel != PanelNone {
		w += panelWidth + 8
	}
	return w
}

// sidePanels is the right edge: the activity rail flush to the window, and
// the tool panel floating beside it when a view is open.
func (a *App) sidePanels(c *ui.Context, bar ui.TitleBar) {
	row := ui.Row(c).Width(a.sideWidth()).MinWidth(a.sideWidth()).MaxWidth(a.sideWidth()).Shrink(0).FillHeight().
		Padding(maxf(bar.Bottom, 34)+11, 0, 0, 0).Gap(8).AlignItems(ui.Stretch)
	row.Children(func() {
		if a.panel != PanelNone {
			a.panelCard(c)
		}
		a.railCard(c)
	})
}

// railCard is the floating strip of views at the window's edge.
func (a *App) railCard(c *ui.Context) {
	card := ui.Column(c).Width(railWidth).MinWidth(railWidth).MaxWidth(railWidth).Shrink(0).FillHeight().
		Background(design.Surface).BorderWidth(0, 0, 0, 1).BorderColor(design.Line).
		PaddingY(8).AlignItems(ui.Center).Gap(2)
	card.Children(func() {
		a.railView(c, kit.Files, "资源管理器  ⌘B", PanelExplorer)
		a.railView(c, kit.Search, "搜索  ⇧⌘F", PanelSearch)
		a.railView(c, kit.GitBranch, "源代码管理", PanelGit)
		ui.Spacer(c).Grow(1)
		ui.Box(c).Width(18).Height(1).Background(design.Line).Margin(0, 0, 7, 0)
		a.railAction(c, kit.Terminal, "终端  ⌘J", a.termOpen, a.toggleTerminal)
	})
}

// railView is one view button, painted with its panel when that is open.
func (a *App) railView(c *ui.Context, ic *ui.SVG, tip string, p Panel) {
	active := a.panel == p
	b := ui.ButtonBase(c).Size(30, 30).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
	if active {
		b.Background(design.Elevated)
		design.Shadow(b, 1)
	} else {
		hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink2
		if active {
			color = design.Ink
		}
		ui.Icon(c, ic).FontSize(15.5).TextColor(color)
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(func() { a.togglePanel(p) })
}

// railAction is a button that does something rather than open a panel.
func (a *App) railAction(c *ui.Context, ic *ui.SVG, tip string, on bool, fn func()) {
	b := ui.ButtonBase(c).Size(30, 30).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
	if on {
		b.Background(design.Elevated)
		design.Shadow(b, 1)
	} else {
		hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink2
		if on {
			color = design.Ink
		}
		ui.Icon(c, ic).FontSize(15.5).TextColor(color)
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(fn)
}

// panelCard is the tool beside the rail.
func (a *App) panelCard(c *ui.Context) {
	card := ui.Column(c).Width(panelWidth).MinWidth(panelWidth).MaxWidth(panelWidth).Shrink(0).FillHeight().
		Margin(0, 0, 8, 0).Radius(design.RadiusCard).Background(design.Surface).Border(1, design.Line).Clip()
	card = design.Shadow(card, 2)
	card.Transition(ui.ElementTransition{
		Animation: &design.EaseOutStrong,
		Size:      true,
		Enter:     &ui.Motion{X: 10, Opacity: 0, Scale: .98},
		Exit:      &ui.Motion{X: 8, Opacity: 0},
	})
	card.Children(func() {
		a.panelHeader(c)
		switch a.panel {
		case PanelExplorer:
			a.explorerBody(c)
		case PanelSearch:
			a.findBody(c)
		case PanelGit:
			a.gitBody(c)
		}
	})
}

// panelHeader is the panel's one quiet line: its name and a menu. The rail
// beside it already closes the panel, so there is no second close button.
func (a *App) panelHeader(c *ui.Context) {
	title := ""
	switch a.panel {
	case PanelExplorer:
		title = "资源管理器"
	case PanelSearch:
		title = "搜索"
	case PanelGit:
		title = "源代码管理"
	}
	ui.Row(c).Height(34).Padding(0, 8, 0, 12).Gap(2).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(12.2).FontWeight(600).TextColor(design.Ink).
			PaddingX(4).Grow(1).SingleLine()
		menu := kit.IconButtonSized(c, kit.More, 22, 13, design.Ink3, "面板操作", nil)
		menu.PopoverMenu(func(m *ui.Menu) {
			switch a.panel {
			case PanelExplorer:
				if m.Item("刷新").Chosen() {
					a.refreshTree(a.workdir())
				}
				if m.Item("在 Finder 中显示").Chosen() {
					a.revealInFinder(a.workdir())
				}
				m.Separator()
				if m.Item("显示隐藏文件").Checked(a.showHidden).Chosen() {
					a.showHidden = !a.showHidden
				}
				if m.Item("折叠全部").Chosen() {
					a.collapseAll()
				}
				m.Separator()
				if m.Item("切换工作目录…").Chosen() {
					a.pickFolder()
				}
			case PanelSearch:
				if m.Item("重新搜索").Chosen() {
					a.runFind()
				}
			case PanelGit:
				if m.Item("刷新").Chosen() {
					a.refreshGit()
				}
			}
			m.Separator()
			if m.Item("收起面板").Chosen() {
				a.panel = PanelNone
			}
		})
	})
}

// togglePanel opens a view, or closes it when it is already open.
func (a *App) togglePanel(p Panel) {
	if a.panel == p {
		a.panel = PanelNone
		return
	}
	a.panel = p
	a.syncPanel()
}

// syncPanel loads what the freshly opened panel needs.
func (a *App) syncPanel() {
	switch a.panel {
	case PanelExplorer:
		a.ensureTree(a.workdir())
	case PanelGit:
		a.refreshGit()
	}
}

// workdir is the folder the page belongs to: the open thread's, else the
// window's.
func (a *App) workdir() string {
	if a.current != nil && a.current.Info.CWD != "" {
		return a.current.Info.CWD
	}
	return a.cwd
}
