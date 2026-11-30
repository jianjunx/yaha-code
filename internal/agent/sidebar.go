package agent

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/ui"
)

func (a *App) sidebar(c *ui.Context, bar ui.TitleBar) {
	col := ui.Column(c).Width(a.sideW).MinWidth(a.sideW).MaxWidth(a.sideW).Shrink(0).
		FillHeight().Background(design.Surface).
		BorderWidth(0, 1, 0, 0).BorderColor(design.Line)
	if !a.resizing {
		// Collapsing the sidebar glides; a drag follows the pointer.
		col.Transition(ui.ElementTransition{Size: true, Animation: &design.EaseOutStrong})
	}
	col.DragWindow()
	col.Children(func() {
		// The window controls float above the sidebar; leave room for them.
		ui.Row(c).Height(maxf(bar.Bottom+13, 34)).FillWidth()
		a.sideActions(c)

		// Sessions header. Searching takes the row over instead of adding a
		// field under it, so the list below stays where it is.
		if a.searching {
			ui.Row(c).Padding(5, 8, 5, 8).AlignItems(ui.Center).Children(func() {
				a.searchField(c)
			})
		} else {
			ui.Row(c).Padding(10, 2, 6, 12).AlignItems(ui.Center).Children(func() {
				kit.SectionLabel(c, "项目").Grow(1)
				kit.IconButtonSized(c, kit.Search, 20, 11.5, design.Ink3, "搜索任务  ⌘K", func() {
					a.searching = true
				})
				kit.IconButtonSized(c, kit.Plus, 20, 12.5, design.Ink3, "新建任务  ⌘N", a.newThread)
			})
		}

		ui.Scroll(c).Grow(1).Padding(0, 8, 12, 8).Children(func() {
			a.sessionList(c)
		})

		a.sidebarFooter(c)
	})
}

// searchField is the sidebar's search, in the header row's place: a field
// that fills the row, with the × that puts 项目 back riding inside its right
// end. The field keeps no vertical padding of its own — a box barely taller
// than its line leaves the input no room to center in, and the text would
// sit on the floor.
func (a *App) searchField(c *ui.Context) {
	ui.Row(c).Grow(1).Height(26).Children(func() {
		field := ui.TextInput(c, &a.search).Placeholder("搜索任务…").FontSize(12).
			Grow(1).Height(26).Padding(0, 26, 0, 8).
			Radius(design.RadiusControl).Background(design.Inset).Border(1, design.Line)
		field.AutoFocus()
		// Over the field's right end, in the room its padding keeps free.
		x := kit.IconButtonSized(c, kit.X, 20, 10, design.Muted, "关闭搜索", func() {
			a.searching = false
			a.search = ""
		})
		x.Absolute().Right(5).Top(3)
	})
}

// sideActions is the new-session button, the first thing in the sidebar: a
// filled pastille, so it reads as a button rather than a card.
func (a *App) sideActions(c *ui.Context) {
	ui.Column(c).PaddingX(8).Gap(1).Children(func() {
		newBtn := ui.ButtonBase(c).Height(30).PaddingX(8).Gap(8).Radius(design.RadiusControl).
			FillWidth().Cursor(ui.CursorPointer).Background(design.Field)
		hoverSurface(newBtn, design.Field, design.Hover2, design.Hover2)
		newBtn.Children(func() {
			ui.Icon(c, kit.Plus).FontSize(13.5).TextColor(design.Accent)
			ui.Text(c, "新建任务").FontSize(12.5).FontWeight(500).TextColor(design.Ink).Grow(1)
			kit.Key(c, "⌘N")
		})
		newBtn.Label("新建任务")
		newBtn.OnClick(a.newThread)
		ui.Box(c).Height(8)
	})
}

// projectPickerItems is the folder switch: the recent directories, radio'd
// on the current one. It lives in the account's menu now — the sidebar's top
// row belongs to search and the new task button.
func (a *App) projectPickerItems(m *ui.Menu) {
	if m.Item("切换项目…").Chosen() {
		a.pickFolder()
	}
	for _, dir := range a.recentDirs() {
		d := dir
		item := m.Item(filepath.Base(d)).Radio(d == a.workdir())
		item.Subtitle(shortPath(filepath.Dir(d)))
		if item.Chosen() {
			a.switchWorkspace(d)
		}
	}
}

// hoverSurface is Beautiful UI's gliding row state: 150ms ease-out between
// rest, hover and pressed, with no hard border.
func hoverSurface(e ui.Element, rest, hov, act ui.Color) {
	bg := rest
	switch {
	case e.Pressed():
		bg = act
	case e.Hovered():
		bg = hov
	}
	e.Background(bg)
	e.Transition(ui.ElementTransition{
		Colors:   true,
		Duration: design.Base * time.Millisecond,
		Ease:     ui.CubicBezier(0, 0, .2, 1),
	})
}

// recentLimit is how many conversations 最近 lists while open.
const recentLimit = 10

// groupLimit is how many conversations a project lists before the rest wait
// behind 更多: the sidebar is an index, and a project with a hundred tasks
// should not push every other project off the screen.
const groupLimit = 5

type projectGroup struct {
	path  string
	name  string
	items []string
}

// sessionList draws the projects, then 最近: the conversations of every
// project, newest first, folded away until asked for. Rows are single
// lines: the list is a navigation index, not a dashboard.
func (a *App) sessionList(c *ui.Context) {
	groups := a.groups()
	for _, g := range groups {
		group := g
		folded := a.folded[group.path]
		pinned := a.projectPinned(group.path)
		head := ui.ButtonBase(c).Height(26).Padding(0, 6).Gap(6).Radius(design.RadiusChip).
			FillWidth().Cursor(ui.CursorPointer).Key("group:" + group.path)
		hoverSurface(head, ui.Transparent, design.Hover, design.Hover2)
		head.Children(func() {
			// The folder is the fold: open while its conversations show,
			// closed when they are put away.
			folder := kit.FolderClosed
			if !folded {
				folder = kit.FolderOpen
			}
			ui.Icon(c, folder).FontSize(13.5).TextColor(design.Ink3)
			ui.Text(c, group.name).FontSize(12).FontWeight(500).TextColor(design.Ink2).
				SingleLine().Ellipsis("…").Grow(1)
			if pinned {
				ui.Icon(c, kit.Pin).FontSize(10.5).TextColor(design.Ink3)
			}
			ui.Text(c, fmt.Sprint(len(group.items))).Font(design.Mono).
				FontSize(9.8).TextColor(design.Faint)
		})
		head.OnClick(func() { a.folded[group.path] = !folded })
		head.Tooltip(group.path)
		a.projectMenu(head, group, pinned)

		ui.Column(c).Key("group-body:" + group.path).Gap(1).Children(func() {
			if folded {
				return
			}
			items := group.items
			open := a.groupExpanded[group.path]
			shown := items
			if !open && len(items) > groupLimit {
				shown = items[:groupLimit]
			}
			for _, id := range shown {
				a.sessionRow(c, id, 20)
			}
			if len(items) > groupLimit {
				a.groupMoreRow(c, group.path, len(items)-groupLimit, open)
			}
			ui.Box(c).Height(8)
		})
	}

	a.recentSection(c)

	if len(groups) == 0 && !a.recentOpen && a.conn == ConnReady {
		msg := "还没有任务，从上方开始。"
		if a.search != "" {
			msg = "没有匹配的任务。"
		}
		ui.Text(c, msg).FontSize(11.5).TextColor(design.Faint).Padding(6, 6)
	}
}

// groupMoreRow is the one row a long project grows at its end: the first
// groupLimit conversations are the index, and the rest sit behind it. It says
// how many are waiting, and turns into 收起 once they are out.
func (a *App) groupMoreRow(c *ui.Context, path string, hidden int, open bool) {
	b := ui.ButtonBase(c).Height(24).Padding(0, 7, 0, 20).Gap(5).Radius(design.RadiusChip).
		FillWidth().Cursor(ui.CursorPointer).AlignItems(ui.Center).Key("group-more:" + path)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	label := fmt.Sprintf("更多 %d 个", hidden)
	if open {
		label = "收起"
	}
	b.Children(func() {
		chev := ui.Icon(c, kit.ChevronRight).FontSize(9.5).TextColor(design.Ink3)
		if open {
			chev.Rotate(90)
		}
		ui.Text(c, label).FontSize(11.8).TextColor(design.Ink3)
	})
	b.OnClick(func() { a.groupExpanded[path] = !open })
}

// projectMenu is a project row's right-click menu: pin it, look at the
// folder, archive its conversations, or take it out of the sidebar.
func (a *App) projectMenu(head ui.Element, g projectGroup, pinned bool) {
	head.PopoverMenu(func(m *ui.Menu) {
		label := "置顶项目"
		if pinned {
			label = "取消置顶"
		}
		if m.Item(label).Chosen() {
			if pinned {
				a.unpinProject(g.path)
			} else {
				a.pinProject(g.path)
			}
			a.saveState()
		}
		if m.Item("在 Finder 中打开").Chosen() {
			a.revealInFinder(g.path)
		}
		m.Separator()
		if m.Item("归档聊天").Chosen() {
			a.archiveProject(g)
		}
		if m.Item("移除项目").Danger().Chosen() {
			a.removeProject(g.path)
		}
	})
}

// recentSection is 最近: the last conversations of every project, with the
// archived ones behind the same row.
func (a *App) recentSection(c *ui.Context) {
	// The badge counts everything; the list shows the newest few.
	all := a.recentThreads(0)
	rows := all
	if len(rows) > recentLimit {
		rows = rows[:recentLimit]
	}
	row := ui.ButtonBase(c).Height(28).Padding(0, 6).Gap(6).Radius(design.RadiusChip).
		FillWidth().Cursor(ui.CursorPointer).Key("recent")
	hoverSurface(row, ui.Transparent, design.Hover, design.Hover2)
	row.Children(func() {
		ui.Icon(c, kit.Clock).FontSize(12.5).TextColor(design.Ink3)
		ui.Text(c, "最近").FontSize(12.5).TextColor(design.Ink2).Grow(1)
		ui.Text(c, fmt.Sprint(len(all))).Font(design.Mono).FontSize(9.8).TextColor(design.Faint)
		chev := ui.Icon(c, kit.ChevronRight).FontSize(10).TextColor(design.Ink3)
		if a.recentOpen {
			chev.Rotate(90)
		}
	})
	row.Label("最近")
	row.OnClick(func() {
		a.recentOpen = !a.recentOpen
		a.saveState()
	})
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("显示已归档任务").Checked(a.recentArchived).Chosen() {
			a.recentArchived = !a.recentArchived
			a.saveState()
		}
	})
	if !a.recentOpen {
		return
	}
	ui.Column(c).Gap(1).Children(func() {
		if len(rows) == 0 {
			ui.Text(c, "最近没有任务。").FontSize(11.2).TextColor(design.Faint).Padding(4, 20)
			return
		}
		for _, info := range rows {
			a.recentRow(c, info)
		}
		ui.Box(c).Height(8)
	})
}

// recentRow is one line of 最近: the conversation, and the project it
// belongs to at the right.
func (a *App) recentRow(c *ui.Context, info codex.SessionInfo) {
	if a.renaming == info.ID {
		a.renameRow(c, info.ID, 20)
		return
	}
	b := ui.ButtonBase(c).Height(26).Radius(design.RadiusChip).FillWidth().
		Padding(0, 6, 0, 20).Gap(6).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Text(c, info.DisplayName()).FontSize(12.2).TextColor(design.Ink2).
			SingleLine().Ellipsis("…").Grow(1)
		if dir := filepath.Base(info.CWD); dir != "" && dir != "." {
			ui.Text(c, dir).FontSize(9.6).TextColor(design.Faint).SingleLine()
		}
	})
	b.Label(info.DisplayName())
	b.OnClick(func() { a.openThread(info.ID) })
	a.threadMenu(b, info.ID, info.DisplayName(), false, info.Archived)
}

func (a *App) groups() []projectGroup {
	var groups []projectGroup
	idx := map[string]int{}
	for _, id := range a.order {
		s := a.sessions[id]
		if s == nil || s.Info.ID == "" {
			continue
		}
		if a.search != "" && !matchSession(s.Info, a.search) {
			continue
		}
		path := s.Info.CWD
		name := s.Info.ProjectName()
		if path == "" {
			path, name = "~", "Codex"
		}
		if a.removed[path] {
			continue
		}
		i, ok := idx[path]
		if !ok {
			i = len(groups)
			idx[path] = i
			groups = append(groups, projectGroup{path: path, name: name})
		}
		groups[i].items = append(groups[i].items, id)
	}
	// Pinned conversations sit at the top of their project.
	for i := range groups {
		items := groups[i].items
		sort.SliceStable(items, func(x, y int) bool {
			return a.pinned[items[x]] && !a.pinned[items[y]]
		})
	}
	// Pinned projects come first, in the order they were pinned.
	if len(a.pinnedProjects) > 0 {
		ordered := make([]projectGroup, 0, len(groups))
		taken := make([]bool, len(groups))
		for _, p := range a.pinnedProjects {
			for i, g := range groups {
				if !taken[i] && g.path == p {
					ordered = append(ordered, g)
					taken[i] = true
				}
			}
		}
		for i, g := range groups {
			if !taken[i] {
				ordered = append(ordered, g)
			}
		}
		groups = ordered
	}
	return groups
}

func matchSession(s interface{ DisplayName() string }, q string) bool {
	return strings.Contains(strings.ToLower(s.DisplayName()), strings.ToLower(q))
}

func (a *App) sessionRow(c *ui.Context, id string, indent float32) {
	s := a.sessions[id]
	if s == nil {
		return
	}
	if a.renaming == id {
		a.renameRow(c, id, indent)
		return
	}
	active := false
	if t := a.activeTab(); t != nil && t.S != nil && t.S.Info.ID == id {
		active = true
	}
	b := ui.ButtonBase(c).Key("session:"+id).Height(28).Radius(design.RadiusChip).FillWidth().
		Padding(0, 7, 0, indent).Gap(6).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	rest := ui.Transparent
	if active {
		rest = design.Field
	}
	hoverSurface(b, rest, design.Hover, design.Hover2)
	b.Children(func() {
		if s.Active {
			kit.StatusDot(c, design.Accent, true)
		}
		weight := 400
		color := design.Ink
		if active {
			weight = 600
		}
		ui.Text(c, s.Info.DisplayName()).FontSize(12.4).FontWeight(weight).TextColor(color).
			SingleLine().Ellipsis("…").Grow(1)
		// The row's right end is the conversation's own: a pin, and the
		// menu. A pinned one keeps its pin in sight; the rest show both
		// only under the pointer, so the list stays a list of names.
		pinned := a.pinned[id]
		if b.Hovered() {
			pinColor := design.Ink3
			pinTip := "置顶聊天"
			if pinned {
				pinColor, pinTip = design.AccentInk, "取消置顶"
			}
			pin := kit.IconButtonSized(c, kit.Pin, 18, 11, pinColor, pinTip, func() {
				a.guardClick()
				a.togglePin(id)
			})
			pin.Label(pinTip)
			// The ⋯ opens on the press, so the row must not also open the
			// conversation under it: guard here, ask above.
			more := kit.IconButtonSized(c, kit.More, 18, 11.5, design.Ink3, "任务操作", a.guardClick)
			more.Label("任务操作")
			more.PopoverMenuButton(a.threadActions(id, s.Info.DisplayName(), s.Active, false),
				ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd,
					Item: func(it ui.Element) { it.FontSize(12.5) }})
			return
		}
		if pinned {
			ui.Icon(c, kit.Pin).FontSize(10).TextColor(design.Ink3)
		}
	})
	b.Label(s.Info.DisplayName())
	b.OnClick(func() {
		if a.clickGuarded() {
			return
		}
		a.openThread(id)
	})
	if s.Active {
		b.Tooltip("正在运行")
	}
	a.threadMenu(b, s.Info.ID, s.Info.DisplayName(), s.Active, false)
}

// renameRow is the inline field a row becomes while it is being renamed.
func (a *App) renameRow(c *ui.Context, id string, indent float32) {
	ui.Row(c).Key("rename:"+id).Height(30).FillWidth().Padding(4, 8, 4, indent).Children(func() {
		field := ui.TextInput(c, &a.renameDraft).FontSize(12.5).Height(26).Padding(0, 8, 0, 8).
			Radius(design.RadiusControl).Background(design.Surface).Border(1, design.LineStrong)
		field.AutoFocus()
		field.OnTextKey(func(k ui.TextKey) bool {
			switch k.Key {
			case ui.KeyEnter:
				name := strings.TrimSpace(k.Text())
				a.renaming = ""
				a.renameThread(id, name)
				return true
			case ui.KeyEscape:
				a.renaming = ""
				return true
			}
			return false
		})
	})
}

func (a *App) sidebarFooter(c *ui.Context) {
	ui.Column(c).Padding(6, 8, 8, 8).Gap(2).Children(func() {
		kit.Hairline(c).Margin(0, 2, 7, 2)
		switch a.conn {
		case ConnConnecting:
			ui.Row(c).Gap(7).PaddingX(6).Height(26).AlignItems(ui.Center).Children(func() {
				ui.Progress(c, -1).Width(12)
				ui.Text(c, "正在连接 Codex…").FontSize(11.5).TextColor(design.Muted)
			})
		case ConnFailed:
			col := ui.Column(c).Gap(2).Padding(2, 6, 4, 6)
			col.Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(6, 6).Radius(999).Background(design.Red)
					ui.Text(c, "未连接 Codex").FontSize(11.5).TextColor(design.Text)
				})
				ui.Text(c, shortErr(a.errText)).FontSize(10.5).TextColor(design.Muted).MaxLines(2)
			})
			col.Tooltip(a.errText)
		}

		row := ui.Row(c).Gap(8).Padding(4, 6).Radius(design.RadiusControl).AlignItems(ui.Center)
		hoverSurface(row, ui.Transparent, design.Hover, design.Hover2)
		row.Children(func() {
			av := ui.Box(c).Size(22, 22).Radius(999).Background(design.Accent).AlignItems(ui.Center).Justify(ui.Center)
			av.Children(func() {
				ui.Text(c, initialsOf(a.account.Email)).FontSize(9.5).FontWeight(600).TextColor(design.OnAccent)
			})
			info := ui.Column(c).Gap(1).Grow(1)
			info.Children(func() {
				name := a.account.Email
				if name == "" {
					name = "未登录"
				}
				ui.Text(c, name).FontSize(11.2).TextColor(design.Ink).SingleLine().Ellipsis("…")
				if a.plan() != "" {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Text(c, a.plan()).FontSize(9.6).TextColor(design.Ink3)
						ui.Text(c, "·").FontSize(9.6).TextColor(design.Faint)
						ui.Text(c, shortModel(a.model)).FontSize(9.6).TextColor(design.Ink3).SingleLine()
					})
				}
			})
			// The top bar lost its appearance switch, so the account's own
			// menu carries it, next to the settings page.
			gear := kit.IconButtonSized(c, kit.Settings, 22, 12, design.Faint, "设置与外观", nil)
			gear.PopoverMenuButton(func(m *ui.Menu) {
				a.projectPickerItems(m)
				m.Separator()
				for _, ap := range appearances {
					item := m.Item(ap.label).Radio(a.themeMode == ap.value)
					if ap.hint != "" {
						item.Subtitle(ap.hint)
					}
					if item.Chosen() {
						a.setThemeMode(ap.value)
					}
				}
				m.Separator()
				if m.Item("设置…").Shortcut(ui.Cmd, ui.KeyComma).Chosen() {
					a.openSettings(0)
				}
			})
		})
	})
}

func (a *App) plan() string {
	if a.account.PlanType == "" {
		return ""
	}
	p := a.account.PlanType
	return strings.ToUpper(p[:1]) + p[1:]
}

func (a *App) toggleSidebar() {
	a.collapsed = !a.collapsed
	a.saveState()
}

func relativeTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 48*time.Hour:
		return "昨天"
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d 周前", int(d.Hours()/(24*7)))
	default:
		return fmt.Sprintf("%d 个月前", int(d.Hours()/(24*30)))
	}
}

func shortModel(id string) string {
	if id == "" {
		return "Codex"
	}
	if i := strings.Index(id, "-"); i > 0 {
		// gpt-6.1-terra -> GPT-6.1 Terra
		parts := strings.Split(id, "-")
		for i, p := range parts {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
		return strings.Join(parts, " ")
	}
	return id
}

func shortErr(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i > 0 {
		s = s[:i]
	}
	if len(s) > 90 {
		s = s[:90] + "…"
	}
	return s
}

func initialsOf(s string) string {
	if i := strings.IndexByte(s, '@'); i > 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "CX"
	}
	if len(s) >= 2 {
		return strings.ToUpper(s[:2])
	}
	return strings.ToUpper(s)
}

func maxf(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func minf(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}
