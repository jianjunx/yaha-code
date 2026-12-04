package agent

import (
	"fmt"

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

// railWidth is the strip of views at the window's edge; the panel beside
// it is as wide as the divider was last left.
const railWidth float32 = 42

const (
	panelActionIconSize float32 = 16
	panelFileIconSize   float32 = 18
	panelChevronSize    float32 = 12
)

// panelMin is the narrowest the panel goes when the window runs out of room,
// and chatMin the room the conversation keeps before the panel gives way.
const (
	panelMin float32 = 240
	chatMin  float32 = 300
)

// sideWidth is the room the strip takes from the page.
func (a *App) sideWidth(c *ui.Context) float32 {
	if a.panel == PanelNone {
		return railWidth
	}
	return railWidth + a.panelWidth(c)
}

// panelWidth is the width the panel really gets: the one the divider was
// left at, unless the window cannot hold it and still leave the rail and a
// readable conversation. Narrowing the window then squeezes the panel, while
// the width it remembers stays put, so widening it brings the panel back.
func (a *App) panelWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	return panelWidthFor(a.panelW, w-a.sideW)
}

// panelWidthFor is the same maths for a page with avail DIPs to share
// between the conversation and the right column.
func panelWidthFor(want, avail float32) float32 {
	if avail > 0 {
		want = minf(want, avail-railWidth-chatMin)
	}
	return maxf(want, panelMin)
}

// sidePanels is the right edge: the tool panel and the rail beside it,
// both under the tab strip. The window's corner button lives at the end of
// that strip, so it stays put whether a view is open or not.
func (a *App) sidePanels(c *ui.Context) {
	w := a.sideWidth(c)
	col := ui.Column(c).Key("project-panel:" + projectKey(a.cwd)).Width(w).MinWidth(w).MaxWidth(w).Shrink(0).FillHeight().
		Background(design.Surface)
	col.Children(func() {
		row := ui.Row(c).Grow(1).AlignItems(ui.Stretch)
		row.Children(func() {
			if a.panel != PanelNone {
				a.panelCard(c)
			}
			a.railCard(c)
		})
	})
}

// sideToggle opens the tool panel, or folds it back into the rail.
func (a *App) sideToggle(c *ui.Context) {
	open := a.panel != PanelNone
	tip := "展开面板"
	if open {
		tip = "收起面板"
	}
	b := kit.IconButtonSized(c, kit.PanelRight, 26, 14, design.Ink3, tip, a.toggleSidePanel)
	if open {
		b.Background(design.Field)
	}
}

// toggleSidePanel folds the panel away, and brings back the last one.
func (a *App) toggleSidePanel() {
	a.closeGitQuick()
	if a.panel != PanelNone {
		a.lastPanel = a.panel
		a.panel = PanelNone
		a.saveState()
		return
	}
	if a.lastPanel == PanelNone {
		a.lastPanel = PanelExplorer
	}
	a.panel = a.lastPanel
	a.saveState()
	a.syncPanel()
}

// railCard is the strip of views at the window's edge.
func (a *App) railCard(c *ui.Context) {
	card := ui.Column(c).Width(railWidth).MinWidth(railWidth).MaxWidth(railWidth).Shrink(0).FillHeight().
		Background(design.Page).PaddingY(8).AlignItems(ui.Center).Gap(6)
	card.Children(func() {
		a.railView(c, kit.Files, "资源管理器  ⌘B", PanelExplorer)
		a.railView(c, kit.Search, "搜索  ⇧⌘F", PanelSearch)
		a.railView(c, kit.GitBranch, "源代码管理", PanelGit)
		ui.Spacer(c).Grow(1)
		ui.Box(c).Width(18).Height(1).Background(design.Line).Margin(0, 0, 7, 0)
		a.railAction(c, kit.Terminal, "终端  ⌘`", a.termOpen, a.toggleTerminal)
		a.usageButton(c)
		a.railAction(c, kit.Settings, "设置  ⌘,", a.settingsOpen, a.toggleSettings)
	})
}

// railView is one view button, painted with its panel when that is open,
// and a count of changed files on the Git one, as an editor shows.
func (a *App) railView(c *ui.Context, ic *ui.SVG, tip string, p Panel) {
	active := a.panel == p
	b := ui.ButtonBase(c).Size(30, 30).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
	if active {
		hoverSurface(b, design.AccentTint, design.AccentTint, design.Hover2)
	} else {
		hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink2
		if active {
			color = design.AccentInk
		}
		ui.Icon(c, ic).FontSize(15.5).TextColor(color)
		if p == PanelGit {
			if n := a.changeCount(); n > 0 {
				label := fmt.Sprint(n)
				if n > 99 {
					label = "99+"
				}
				badge := ui.Row(c).Absolute().Right(-1).Bottom(-1).Height(14).
					MinWidth(14).PaddingX(3).Radius(999).Background(design.Accent).
					AlignItems(ui.Center).Justify(ui.Center)
				badge.Children(func() {
					ui.Text(c, label).FontSize(8.5).FontWeight(700).
						TextColor(design.OnAccent).SingleLine()
				})
			}
		}
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(func() { a.togglePanel(p) })
}

// changeCount is how many files Git reports changed, staged or not.
func (a *App) changeCount() int {
	return len(a.git.Staged) + len(a.git.Changed) + len(a.git.Untracked)
}

// railAction is a button that does something rather than open a panel.
func (a *App) railAction(c *ui.Context, ic *ui.SVG, tip string, on bool, fn func()) {
	b := ui.ButtonBase(c).Size(30, 30).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
	if on {
		hoverSurface(b, design.AccentTint, design.AccentTint, design.Hover2)
	} else {
		hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink2
		if on {
			color = design.AccentInk
		}
		ui.Icon(c, ic).FontSize(15.5).TextColor(color)
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(fn)
}

// panelCard is the tool beside the rail: the same surface as the rail, so
// the two read as one column, with a hairline on each side separating it
// from the page and from the rail.
func (a *App) panelCard(c *ui.Context) {
	card := ui.Column(c).Width(a.panelWidth(c)).MinWidth(a.panelWidth(c)).MaxWidth(a.panelWidth(c)).Shrink(0).FillHeight().
		Background(design.Surface).BorderWidth(0, 1, 0, 1).BorderColor(design.Line)
	if !a.resizing {
		card.Transition(ui.ElementTransition{
			Animation: &design.EaseOutStrong,
			Size:      true,
			Enter:     &ui.Motion{X: 10, Opacity: 0, Scale: .98},
			Exit:      &ui.Motion{X: 8, Opacity: 0},
		})
	}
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
		// The status panel reads the repository again from here, as an
		// editor's source control toolbar does.
		if a.panel == PanelGit {
			kit.IconButtonSized(c, kit.Refresh, 24, 14, design.Ink3, "刷新", a.refreshGit)
		}
		menu := kit.IconButtonSized(c, kit.More, 24, panelActionIconSize, design.Ink3, "面板操作", nil)
		menu.Label("面板操作")
		menu.PopoverMenuButton(func(m *ui.Menu) {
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
					a.saveState()
				}
				if m.Item("折叠全部").Chosen() {
					a.collapseAll()
				}
				m.Separator()
				if m.Item("切换项目…").Chosen() {
					a.pickFolder()
				}
			case PanelSearch:
				if m.Item("重新搜索").Chosen() {
					a.runFind()
				}
				if m.Item("显示替换").Checked(a.findReplaceOpen).Chosen() {
					a.findReplaceOpen = !a.findReplaceOpen
					a.findFocus = a.findReplaceOpen
				}
				if m.Item("包含与排除").Checked(a.findFiltersOpen).Chosen() {
					a.findFiltersOpen = !a.findFiltersOpen
				}
				m.Separator()
				if m.Item("全部替换…").Chosen() {
					a.replaceAll()
				}
			case PanelGit:
				a.gitMenu(m)
			}
			m.Separator()
			if m.Item("收起面板").Chosen() {
				a.toggleSidePanel()
			}
		}, ui.PopoverMenuButtonOptions{
			At:   ui.AnchorBottomEnd,
			Self: ui.AnchorTopEnd,
			Item: func(item ui.Element) { item.FontSize(12.5) },
		})
	})
}

// togglePanel opens a view, or closes it when it is already open.
func (a *App) togglePanel(p Panel) {
	a.closeGitQuick()
	if a.panel == p {
		a.panel = PanelNone
		a.saveState()
		return
	}
	a.panel = p
	a.lastPanel = p
	a.saveState()
	a.syncPanel()
}

// panelName is how a panel is written in state.json, and panelFrom reads
// one back. An unknown name is no panel.
func panelName(p Panel) string {
	switch p {
	case PanelExplorer:
		return "files"
	case PanelSearch:
		return "search"
	case PanelGit:
		return "git"
	}
	return "none"
}

func panelFrom(name string) Panel {
	switch name {
	case "files":
		return PanelExplorer
	case "search":
		return PanelSearch
	case "git":
		return PanelGit
	}
	return PanelNone
}

// syncPanel loads what the freshly opened panel needs.
func (a *App) syncPanel() {
	switch a.panel {
	case PanelExplorer:
		a.ensureTree(a.workdir())
		a.ensureExpanded()
	case PanelGit:
		a.refreshGit()
	}
}

// workdir is the folder the page belongs to: the project the window is
// in. Conversations from another folder move the window there when they
// are opened, so everything on screen always belongs to one project.
func (a *App) workdir() string {
	return a.cwd
}
