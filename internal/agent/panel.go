package agent

import (
	"fmt"

	"my-codex/internal/agentapi"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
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
	railIconSize        float32 = 18
	panelActionIconSize float32 = 16
	panelFileIconSize   float32 = 16
	panelChevronSize    float32 = 12
)

// panelMin is the narrowest the panel goes when the window runs out of room,
// and chatMin the room the conversation keeps before the panel gives way.
const (
	panelMin float32 = 240
	chatMin  float32 = 300
)

// sideWidth is the room the strip takes from the page.
func (a *App) sideWidth() float32 {
	if a.panel == PanelNone {
		return railWidth
	}
	return railWidth + a.panelWidth()
}

// panelWidth is the width the panel really gets: the one the divider was
// left at, unless the window cannot hold it and still leave the rail and a
// readable conversation. Narrowing the window then squeezes the panel, while
// the width it remembers stays put, so widening it brings the panel back.
func (a *App) panelWidth() float32 {
	c := ui.Current()

	w := c.Size().Peek().Width
	return panelWidthFor(a.panelW, w-a.sidebarWidth())
}

// panelWidthFor is the same maths for a page with avail DIPs to share
// between the conversation and the right column.
func panelWidthFor(want, avail float32) float32 {
	if avail > 0 {
		want = minf(want, avail-railWidth-chatMin)
	}
	return maxf(want, panelMin)
}

// sidePanel slides the tool below the tabs while the rail stays fixed.
func (a *App) sidePanel(width func() float32) {
	open, swap := a.panelOpen, a.panelSwap
	visible := func() float32 { return width() * open.Get() }
	tool := a.panel
	closing := tool == PanelNone
	if closing {
		tool = a.lastPanel
	}
	ui.Column().Key("project-panel:"+projectKey(a.cwd)).Style(s.Width(visible), s.NoShrink(true), s.Overflow(s.Clip)).Disabled(closing).Children(func() {
		ui.Show(func() bool { return !closing || open.Get() > 0 }, func() {
			a.panelCard(tool, width, swap)
		})
	})
}

// sideToggle shares its title-bar baseline and inset with the sidebar toggle.
func (a *App) sideToggle(bar ui.TitleBar) {
	open := a.panel != PanelNone
	tip, ink := "展开面板", design.Ink2
	if open {
		tip, ink = "收起面板", design.AccentInk
	}
	header := ui.Column().Style(s.Width(s.Fill), s.Height(barHeight(bar)), s.NoShrink(true), s.Align(s.Center), s.Padding(tabButtonTop(bar), 0, 0, 0))
	header.DragWindow()
	header.Children(func() {
		button := kit.IconButtonSized(kit.PanelRight, tabButton, panelActionIconSize, ink, tip, a.action(a.toggleSidePanel)).Label(tip).AccessSelected(open)
		if open {
			hoverSurface(button, design.AccentTint, design.AccentTint, design.Hover2)
		}
	})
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

func railDivider() {
	ui.Box().Style(s.Width(18), s.Height(1), s.Background(design.Line), s.Margin(0, 0, 7, 0))
}

// railCard is the strip of views at the window's edge.
func (a *App) railCard(bar ui.TitleBar) {
	card := ui.Column().Style(s.Width(railWidth), s.MinWidth(railWidth), s.MaxWidth(railWidth), s.NoShrink(true), s.Height(s.Fill), s.Padding(0, 0, 8, 0), s.Align(s.Center), s.Gap(6))
	card.Children(func() {
		// The divider follows barHeight directly, without the rail's icon gap.
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			a.sideToggle(bar)
			railDivider()
		})
		a.railView(kit.Files, shortcutLabel("资源管理器  ⌘B"), PanelExplorer)
		a.railView(kit.Search, shortcutLabel("搜索  ⇧⌘F"), PanelSearch)
		ui.DynamicOn(func() int { a.live.git.read(); return a.changeCount() }, func(int) {
			a.railView(kit.GitBranch, "源代码管理", PanelGit)
		})
		ui.Spacer().Style(s.Grow(1))
		railDivider()
		ui.DynamicOn(func() bool { a.live.terminal.read(); return a.termOpen }, func(open bool) {
			a.railAction(kit.Terminal, "终端  ⌃`", open, a.toggleTerminal)
		})
		if a.agent == agentapi.KindCodex {
			a.live.usage.show(a.usageButton)
		}
		a.railAction(kit.Settings, shortcutLabel("设置  ⌘,"), a.settingsOpen, a.action(a.toggleSettings))
	})
}

// railView is one view button, painted with its panel when that is open,
// and a count of changed files on the Git one, as an editor shows.
func (a *App) railView(ic *ui.SVG, tip string, p Panel) {
	active := a.panel == p
	b := ui.ButtonBase().Style(s.Width(30), s.Height(30), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer))
	if active {
		hoverSurface(b, design.AccentTint, design.AccentTint, design.Hover2)
	} else {
		hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink2
		if active {
			color = design.AccentInk
		}
		ui.Icon(ic).Style(s.FontSize(railIconSize), s.TextColor(color))
		if p == PanelGit {
			if n := a.changeCount(); n > 0 {
				label := fmt.Sprint(n)
				if n > 99 {
					label = "99+"
				}
				badge := ui.Row().Style(s.Position(s.Absolute), s.Right(-1), s.Bottom(-1), s.Height(14), s.MinWidth(14), s.Padding(0, 3, 0, 3), s.Radius(999), s.Background(design.Accent), s.Align(s.Center), s.Justify(s.Center))
				badge.Children(func() {
					ui.Text(label).Style(s.FontSize(8.5), s.FontWeight(700), s.TextColor(design.OnAccent), s.SingleLine(true))
				})
			}
		}
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(a.action(func() { a.togglePanel(p) }))
}

// changeCount is how many files Git reports changed, staged or not.
func (a *App) changeCount() int {
	return len(a.git.Staged) + len(a.git.Changed) + len(a.git.Untracked)
}

// railAction is a button that does something rather than open a panel.
func (a *App) railAction(ic *ui.SVG, tip string, on bool, fn func()) {
	b := ui.ButtonBase().Style(s.Width(30), s.Height(30), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer))
	if on {
		hoverSurface(b, design.AccentTint, design.AccentTint, design.Hover2)
	} else {
		hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink2
		if on {
			color = design.AccentInk
		}
		ui.Icon(ic).Style(s.FontSize(railIconSize), s.TextColor(color))
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(fn)
}

// The main surface already draws the border alongside the rail.
func (a *App) panelCard(tool Panel, width func() float32, swap *ui.Animated) {
	card := ui.Column().Style(s.Width(width), s.MinWidth(width), s.MaxWidth(width), s.NoShrink(true), s.Height(s.Fill), s.Background(design.Surface), s.BorderColor(design.Line), s.BorderWidth(0, 0, 0, 1))
	card.OnScroll(func(ev ui.ScrollEvent) bool { return a.blockCrossPaneScroll(scrollTools, ev) })
	card.Style(s.Opacity(func() float32 { return .35 + .65*swap.Get() }), s.X(func() float32 { return 10 * (1 - swap.Get()) }))
	card.Children(func() {
		a.panelHeader(tool)
		switch tool {
		case PanelExplorer:
			a.explorerBody()
		case PanelSearch:
			a.findBody()
		case PanelGit:
			ui.DynamicOn(func() bool {
				a.live.git.read()
				return a.git.Repo && a.git.Root != ""
			}, func(ready bool) {
				if ready {
					a.gitBody()
				} else {
					a.live.git.show(a.gitBody)
				}
			})
		}
	})
}

// panelHeader is the panel's one quiet line: its name and a menu. The rail
// beside it already closes the panel, so there is no second close button.
func (a *App) panelHeader(tool Panel) {
	title := ""
	switch tool {
	case PanelExplorer:
		title = "资源管理器"
	case PanelSearch:
		title = "搜索"
	case PanelGit:
		title = "源代码管理"
	}
	ui.Row().Style(s.Height(34), s.Padding(0, 8, 0, 12), s.Gap(2), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.FontSize(12.2), s.FontWeight(600), s.TextColor(design.Ink), s.Padding(0, 4, 0, 4), s.Grow(1), s.SingleLine(true))
		menu := kit.IconButtonSized(kit.More, 24, panelActionIconSize, design.Ink3, "面板操作", nil)
		menu.Label("面板操作")
		menu.PopoverMenuButton(func(m *ui.Menu) {
			switch a.panel {
			case PanelExplorer:
				m.Item("刷新").OnClick(a.action(func() {
					a.refreshTree(a.workdir())
				}))
				m.Item(revealFileLabel()).OnClick(func() {
					a.revealFile(a.workdir())
				})
				m.Separator()
				m.Item("显示隐藏文件").Checked(a.showHidden).OnClick(a.live.tree.action(func() {
					a.showHidden = !a.showHidden
					a.saveState()
				}))
				m.Item("折叠全部").OnClick(a.collapseAll)
				m.Separator()
				m.Item("切换项目…").OnClick(a.action(func() {
					a.pickFolder()
				}))
			case PanelSearch:
				m.Item("重新搜索").OnClick(a.runFind)
				m.Item("显示替换").Checked(a.findReplaceOpen).OnClick(a.toggleFindReplace)
				m.Item("包含与排除").Checked(a.findFiltersOpen).OnClick(a.toggleFindFilters)
				m.Separator()
				m.Item("全部替换…").OnClick(a.replaceAll)
			case PanelGit:
				a.gitMenu(m)
			}
			m.Separator()
			m.Item("收起面板").OnClick(a.action(func() {
				a.toggleSidePanel()
			}))
		}, ui.PopoverMenuButtonOptions{
			Placement: ui.Placement{Align: s.End}, Item: s.FontSize(12.5)})
	})
}

// togglePanel opens a view, or closes it when it is already open.
func (a *App) togglePanel(p Panel) {
	a.closeGitQuick()
	if a.panel == p {
		a.lastPanel = p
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
	a.ensureWorkspaceWatch(a.workdir())
	switch a.panel {
	case PanelExplorer:
		a.ensureTree(a.workdir())
		a.ensureExpanded()
	case PanelGit:
		a.refreshGit()
	case PanelSearch:
		if a.findQuery != "" {
			a.runFind()
		}
	}
}

// workdir is the folder the page belongs to: the project the window is
// in. Conversations from another folder move the window there when they
// are opened, so everything on screen always belongs to one project.
func (a *App) workdir() string {
	return a.cwd
}
