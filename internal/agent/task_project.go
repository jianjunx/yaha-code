package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) defaultTaskProject() string {
	for _, group := range a.groups() {
		if filepath.IsAbs(group.path) {
			if info, err := os.Stat(group.path); err == nil && info.IsDir() {
				return group.path
			}
		}
	}
	return a.cwd
}

func (a *App) taskProjects() []string {
	var paths []string
	add := func(path string) {
		if filepath.IsAbs(path) {
			path = projectKey(path)
			if !a.removed[path] && !slices.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}
	for _, group := range a.groups() {
		add(group.path)
	}
	add(a.cwd)
	var saved []string
	for path := range a.projectTabs {
		saved = append(saved, path)
	}
	slices.Sort(saved)
	for _, path := range saved {
		add(path)
	}
	return paths
}

func (a *App) selectTaskProject(path string) {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		a.setNotice("这个目录打不开：" + path)
		return
	}
	a.taskProjectOpen = false
	a.changeProject(path, a.refreshTaskGit)
}

func (a *App) refreshTaskGit() {
	if a.page == PageHome && (!a.gitBusy || a.gitWorkdir != a.workdir()) {
		a.refreshGit()
	}
}

func (a *App) taskProjectBar() {
	ui.Row().Style(s.Width(s.Fill), s.Padding(12, 12, 0, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
		project := a.taskContextButton(kit.Folder, filepath.Base(a.cwd), "选择项目")
		project.OnClick(a.action(func() {
			a.taskProjectOpen = !a.taskProjectOpen
			a.taskProjectQuery = ""
		}))
		a.taskProjectPicker(project)
		a.taskAgentChip()
	})
}

// taskAgentChip picks the engine the task runs on. It sits after the project
// because, like the project, it is a choice about the task rather than about
// the conversation: all engines share one window and one sidebar.
func (a *App) taskAgentChip() {
	label := "选择 Agent"
	if a.agentReady(a.agent) {
		label = agentLabel(a.agent)
	}
	// The logo is as inked as the name beside it, like every other engine
	// mark in the window: the shape says which engine, the color says
	// nothing extra.
	b := a.taskContextButtonTint(engineIcon(a.agent), design.Ink, label, "选择 Agent")
	b.OnClick(a.action(func() {
		a.agentPickerOpen = !a.agentPickerOpen
		if a.agentPickerOpen {
			a.checkEngineUpdates()
		}
	}))

	ui.PopoverBase(b, popoverSignal(&a.agentPickerOpen), func(panel ui.Element) {
		panel.Style(s.Width(320), s.MaxWidth(s.Percent(94)), s.Padding(6))
		design.Popover(panel)
		ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
			for _, kind := range engineKinds {
				a.engineRow(kind)
			}
		})
	}, ui.Placement{Offset: 6})
}

func (a *App) composerBranchChip() {
	if a.gitWorkdir != a.workdir() || !a.git.Repo {
		return
	}
	label := a.git.Branch
	if label == "" {
		label = "分离 HEAD"
	}
	b := composerMenuButton().Label("选择任务分支").Style(s.MaxWidth(160), s.Shrink(1))
	b.Children(func() {
		ui.Icon(kit.GitBranch).Style(s.FontSize(13), s.TextColor(design.Ink2), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(design.SizeSM), s.TextColor(design.Ink2), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1))
		ui.Icon(kit.ChevronDown).Style(s.FontSize(10), s.TextColor(design.Faint), s.NoShrink(true))
	})
	b.Tooltip("当前分支："+label).Disabled(a.gitCheckoutBusy).PopoverMenuButton(func(m *ui.Menu) {
		for _, branch := range a.branches {
			m.Item(branch).Checked(branch == a.git.Branch).OnClick(a.action(func() {
				a.checkout(branch)
			}))
		}
		if len(a.remotes) > 0 {
			m.Separator()
			for _, branch := range a.remotes {
				m.Item(branch).OnClick(a.action(func() {
					a.checkout(branch)
				}))
			}
		}
	}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideTop}})
}

func (a *App) taskContextButton(icon *ui.SVG, title, label string) ui.Element {
	return a.taskContextButtonTint(icon, design.Ink2, title, label)
}

// taskContextButtonTint is the same chip with a say in the mark's color, for
// a logo that is part of what it names.
func (a *App) taskContextButtonTint(icon *ui.SVG, tint s.Color, title, label string) ui.Element {
	b := ui.ButtonBase().Style(s.Height(28), s.MaxWidth(s.Percent(48)), s.Padding(0, 10, 0, 10), s.Gap(6), s.Align(s.Center), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer))
	hoverSurface(b, design.Field, design.Hover, design.Hover2)
	b.Label(label).Children(func() {
		ui.Icon(icon).Style(s.FontSize(13), s.TextColor(tint), s.NoShrink(true))
		ui.Text(title).Style(s.FontSize(design.SizeSM), s.FontWeight(500), s.TextColor(design.Ink), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1))
		ui.Icon(kit.ChevronDown).Style(s.FontSize(10), s.TextColor(design.Ink2), s.NoShrink(true))
	})
	return b
}

func (a *App) taskProjectPicker(anchor ui.Element) {
	ui.PopoverBase(anchor, popoverSignal(&a.taskProjectOpen), func(panel ui.Element) {
		panel.Style(s.Width(300), s.MaxWidth(s.Percent(94)), s.Padding(6))
		design.Popover(panel)
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			querySignal := a.inputSignal(&a.taskProjectQuery)
			filledInput(ui.TextInputBase(querySignal).Placeholder("搜索项目").Element).Label("搜索项目").
				Style(s.FontSize(13), s.Height(32), s.Padding(0, 9, 0, 9), s.TextColor(design.Text), s.PlaceholderColor(design.Ink3), s.Width(s.Fill)).AutoFocus()
			ui.ScrollView().Style(s.MaxHeight(230)).Children(func() {
				ui.Column().Style(s.Width(s.Fill)).Children(func() {
					ui.Dynamic(func() {
						query := strings.ToLower(strings.TrimSpace(querySignal.Get()))

						for _, path := range a.taskProjects() {
							if !strings.Contains(strings.ToLower(path), query) {
								continue
							}
							name := filepath.Base(path)
							selected := path == projectKey(a.cwd)
							b := ui.ButtonBase().Key(path).Style(s.Height(30), s.Width(s.Fill), s.Padding(0, 8, 0, 8), s.Gap(7), s.Align(s.Center), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer))
							hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
							b.Label(name).Tooltip(path).AccessSelected(selected).OnClick(a.action(func() { a.selectTaskProject(path) }))
							b.Children(func() {
								ui.Icon(kit.Folder).Style(s.FontSize(13), s.TextColor(design.Ink3))
								ui.Text(name).Style(s.FontSize(12.5), s.TextColor(design.Ink), s.Grow(1), s.SingleLine(true), s.Ellipsis("…"))
								if selected {
									ui.Icon(kit.Check).Style(s.FontSize(12), s.TextColor(design.Ink))
								}
							})
						}
					})
				})
			})
			kit.SoftRule()
			kit.QuietButton("＋ 新建项目", a.action(func() {
				a.taskProjectOpen = false
				a.pickProjectFolder(a.selectTaskProject)
			})).Style(s.Width(s.Fill), s.Padding(0, 8, 0, 8), s.Justify(s.Start))
		})
	}, ui.Placement{Offset: 6})
}

// Keep the open state in sync when Escape or a click outside dismisses a panel.
func popoverSignal(open *bool) *ui.Signal[bool] {
	sig := ui.NewSignal(*open)
	ui.Watch(sig.Get, func(next, prev bool) { *open = next })
	return sig
}
