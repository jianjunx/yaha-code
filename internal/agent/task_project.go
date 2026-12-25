package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"my-codex/internal/design"
	"my-codex/internal/kit"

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

func (a *App) taskProjectBar(c *ui.Context) {
	ui.Row(c).FillWidth().Padding(12, 12, 0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		project := a.taskContextButton(c, kit.Folder, filepath.Base(a.cwd), "选择项目")
		project.OnClick(func() {
			a.taskProjectOpen = !a.taskProjectOpen
			a.taskProjectQuery = ""
		})
		a.taskProjectPicker(c, project)
		a.taskAgentChip(c)
	})
}

// taskAgentChip picks the engine the task runs on. It sits after the project
// because, like the project, it is a choice about the task rather than about
// the conversation: all engines share one window and one sidebar.
func (a *App) taskAgentChip(c *ui.Context) {
	label := "选择 Agent"
	if a.agentReady(a.agent) {
		label = agentLabel(a.agent)
	}
	// The logo is as inked as the name beside it, like every other engine
	// mark in the window: the shape says which engine, the color says
	// nothing extra.
	b := a.taskContextButtonTint(c, engineIcon(a.agent), design.Ink, label, "选择 Agent")
	b.OnClick(func() {
		a.agentPickerOpen = !a.agentPickerOpen
		if a.agentPickerOpen {
			a.checkEngineUpdates()
		}
	})
	ui.PopoverBase(c, b, &a.agentPickerOpen, func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorBottomStart, ui.AnchorTopStart).Margin(6, 0, 0, 0).
			Width(320).MaxWidthPercent(94).Padding(6)
		design.Popover(panel)
		ui.Column(c).FillWidth().Gap(1).Children(func() {
			for _, kind := range engineKinds {
				c.Key(string(kind))
				a.engineRow(c, kind)
			}
		})
	})
}

func (a *App) composerBranchChip(c *ui.Context) {
	if a.gitWorkdir != a.workdir() || !a.git.Repo {
		return
	}
	label := a.git.Branch
	if label == "" {
		label = "分离 HEAD"
	}
	b := composerMenuButton(c).Label("选择任务分支").MaxWidth(160).Shrink(1)
	b.Children(func() {
		ui.Icon(c, kit.GitBranch).FontSize(13).TextColor(design.Ink2).Shrink(0)
		ui.Text(c, label).FontSize(design.SizeSM).TextColor(design.Ink2).SingleLine().Ellipsis("…").Shrink(1)
		ui.Icon(c, kit.ChevronDown).FontSize(10).TextColor(design.Faint).Shrink(0)
	})
	b.Tooltip("当前分支："+label).Disabled(a.gitCheckoutBusy).PopoverMenuButton(func(m *ui.Menu) {
		for _, branch := range a.branches {
			if m.Item(branch).Checked(branch == a.git.Branch).Chosen() {
				a.checkout(branch)
			}
		}
		if len(a.remotes) > 0 {
			m.Separator()
			for _, branch := range a.remotes {
				if m.Item(branch).Chosen() {
					a.checkout(branch)
				}
			}
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorTopStart, Self: ui.AnchorBottomStart})
}

func (a *App) taskContextButton(c *ui.Context, icon *ui.SVG, title, label string) ui.Element {
	return a.taskContextButtonTint(c, icon, design.Ink2, title, label)
}

// taskContextButtonTint is the same chip with a say in the mark's color, for
// a logo that is part of what it names.
func (a *App) taskContextButtonTint(c *ui.Context, icon *ui.SVG, tint ui.Color, title, label string) ui.Element {
	b := ui.ButtonBase(c).Height(28).MaxWidthPercent(48).PaddingX(10).Gap(6).
		AlignItems(ui.Center).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
	hoverSurface(b, design.Field, design.Hover, design.Hover2)
	b.Label(label).Children(func() {
		ui.Icon(c, icon).FontSize(13).TextColor(tint).Shrink(0)
		ui.Text(c, title).FontSize(design.SizeSM).FontWeight(500).TextColor(design.Ink).SingleLine().Ellipsis("…").Shrink(1)
		ui.Icon(c, kit.ChevronDown).FontSize(10).TextColor(design.Ink2).Shrink(0)
	})
	return b
}

func (a *App) taskProjectPicker(c *ui.Context, anchor ui.Element) {
	ui.PopoverBase(c, anchor, &a.taskProjectOpen, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomStart, ui.AnchorTopStart).Margin(6, 0, 0, 0).
			Width(300).MaxWidthPercent(94).Padding(6)
		design.Popover(panel)
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			filledInput(ui.TextInputBase(c, &a.taskProjectQuery)).Placeholder("搜索项目").Label("搜索项目").
				FontSize(13).Height(32).PaddingX(9).TextColor(design.Text).PlaceholderColor(design.Ink3).
				AutoFocus().FillWidth()
			ui.Scroll(c).MaxHeight(230).Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					query := strings.ToLower(strings.TrimSpace(a.taskProjectQuery))
					for _, path := range a.taskProjects() {
						if !strings.Contains(strings.ToLower(path), query) {
							continue
						}
						name := filepath.Base(path)
						selected := path == projectKey(a.cwd)
						b := ui.ButtonBase(c).Key(path).Height(30).FillWidth().PaddingX(8).Gap(7).
							AlignItems(ui.Center).Radius(design.RadiusControl).Cursor(ui.CursorPointer)
						hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
						b.Label(name).Tooltip(path).AccessSelected(selected).OnClick(func() { a.selectTaskProject(path) })
						b.Children(func() {
							ui.Icon(c, kit.Folder).FontSize(13).TextColor(design.Ink3)
							ui.Text(c, name).FontSize(12.5).TextColor(design.Ink).Grow(1).SingleLine().Ellipsis("…")
							if selected {
								ui.Icon(c, kit.Check).FontSize(12).TextColor(design.Ink)
							}
						})
					}
				})
			})
			kit.SoftRule(c)
			kit.QuietButton(c, "＋ 新建项目", func() {
				a.taskProjectOpen = false
				a.pickProjectFolder(a.selectTaskProject)
			}).FillWidth().PaddingX(8).Justify(ui.Start)
		})
	})
}
