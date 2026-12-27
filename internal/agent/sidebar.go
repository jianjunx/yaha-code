package agent

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"my-codex/internal/agentapi"
	"my-codex/internal/brand"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	defaultSidebarWidth float32 = 284
	sidebarOpacity              = 0.96
)

// All panes sample the same window-local animation at the frame's timestamp.
// Animate the fraction so a width drag still tracks the pointer exactly.
func (a *App) sidebarFold() float32 {
	if a.sidebarAnimation != nil {
		return a.sidebarAnimation.Peek()
	}
	if a.collapsed {
		return 1
	}
	return 0
}

func (a *App) sidebarWidth() float32 { return a.sideW * (1 - a.sidebarFold()) }

// One button follows the sidebar edge into the tab bar. Keep it alive so
// a second click can reverse an in-flight animation without losing focus.
func (a *App) sidebarToggle(bar ui.TitleBar, width *ui.Signal[float32]) {
	label := "收起侧栏"
	if a.collapsed {
		label = "展开侧栏"
	}
	fold := a.sidebarFold()
	left := func() float32 { return (width.Get()-tabButton-8)*(1-fold) + (bar.Left+8)*fold }

	kit.IconButtonSized(kit.PanelLeft, tabButton, 16, design.Ink2, label, a.action(a.toggleSidebar)).Key("sidebar-toggle").
		Style(style.Position(style.Absolute), style.Left(left), style.Top(tabButtonTop(bar))).Label(label)
}

func (a *App) sidebar(bar ui.TitleBar, width *ui.Signal[float32]) {
	col := ui.Column().Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Width(width))
	col.OnScroll(func(ev ui.ScrollEvent) bool { return a.blockCrossPaneScroll(scrollSidebar, ev) })
	col.DragWindow()
	col.Children(func() {
		ui.Box().Style(style.Height(barHeight(bar)), style.NoShrink(true))
		ui.Row().Style(style.Height(36), style.Padding(0, 16, 0, 16), style.Gap(10), style.Margin(0, 0, 12, 0), style.Align(style.Center)).Children(func() {
			brand.Icon(26).Style(style.NoShrink(true)).Label("应用图标")
			ui.Text("Yaha！").Style(style.FontSize(16), style.FontWeight(600), style.TextColor(design.Ink))
		})
		a.sideActions()

		a.live.sidebarSearch.show(a.sidebarSessions)
		a.sidebarFooter()
	})
}

func (a *App) openSidebarSearch() {
	if !a.searching {
		a.searching = true
		a.live.sidebarSearch.refresh()
	}
}

func (a *App) sidebarSessions() {
	// Sessions header. Searching takes the row over instead of adding a
	// field under it, so the list below stays where it is.

	var search *ui.Signal[string]
	if a.searching {
		focus := a.inputs[&a.search] == nil && !a.settingsOpen
		search = a.inputSignal(&a.search)
		ui.Row().Style(style.Padding(2, 8, 2, 8), style.Align(style.Center)).Children(func() {
			a.searchField(search, focus)
		})
	} else {
		ui.Row().Style(style.Padding(6, 8, 6, 14), style.Align(style.Center)).Children(func() {
			kit.SectionLabel("项目").Style(style.Grow(1))
			kit.IconButtonSized(kit.Search, 24, 16, design.Ink3, shortcutLabel("搜索任务  ⌘K"), a.openSidebarSearch).Label("搜索任务")
		})
	}

	ui.ScrollView().TrackScroll(scrollState(&a.sidebarScroll)).Style(style.Grow(1), style.Padding(0, 8, 12, 8)).ScrollbarStyle(design.PaneScrollbar).Children(func() {
		if search == nil {
			a.sessionList()
			return
		}
		ui.DynamicOn(search.Get, func(query string) { a.search = query; a.sessionList() })
	})
}

// searchField replaces the sidebar header and keeps the close button inside the field.
func (a *App) searchField(search *ui.Signal[string], focus bool) {
	filledInput(ui.Row().Style(style.Grow(1), style.Height(32), style.Padding(0, 9, 0, 9), style.Align(style.Center))).Children(func() {
		field := ui.TextInputBase(search).Placeholder("搜索任务…").Style(style.FontSize(13), style.Grow(1), style.Height(26), style.TextColor(design.Text), style.PlaceholderColor(design.Ink3))
		if focus {
			field.AutoFocus()
		}
		kit.IconButtonSized(kit.X, 22, 14, design.Muted, "关闭搜索", a.live.sidebarSearch.action(func() {
			a.searching = false
			a.search = ""
		})).Label("关闭搜索")
	})
}

// sideActions keeps the new task shortcut above the project list.
func (a *App) sideActions() {
	ui.Column().Style(style.Padding(0, 8, 0, 8), style.Gap(1)).Children(func() {
		newBtn := ui.ButtonBase().Style(style.Height(36), style.Padding(0, 10, 0, 10), style.Gap(8), style.Radius(design.RadiusControl), style.Width(style.Fill), style.Cursor(style.CursorPointer), style.BorderWidth(1), style.BorderColor(design.LineStrong))
		hoverSurface(newBtn, design.Elevated, design.Hover, design.Hover2)
		newBtn.Children(func() {
			ui.Icon(kit.Plus).Style(style.FontSize(16), style.TextColor(design.Accent))
			ui.Text("新建任务").Style(style.FontSize(design.SizeMD), style.FontWeight(500), style.TextColor(design.Ink), style.Grow(1))
			kit.Key(shortcutLabel("⌘N"))
		})
		newBtn.Label("新建任务")
		newBtn.OnClick(a.action(a.newThread))
		ui.Box().Style(style.Height(8))
	})
}

func hoverSurface(e ui.Element, rest, hov, act style.Color) {
	kit.Hover(e, rest, hov, act)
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
func (a *App) sessionList() {
	a.live.threads.show(a.sessionGroups)
}

func (a *App) sessionGroups() {
	groups := a.groups()
	for _, group := range groups {
		a.sessionSection(func(save func()) { a.projectSection(group, save) })
	}
	a.sessionSection(func(save func()) {
		a.recentSection(save)
		if len(groups) == 0 && !a.recentOpen && a.conn == ConnReady {
			msg := "还没有任务，从上方开始。"
			if a.search != "" {
				msg = "没有匹配的任务。"
			}
			ui.Text(msg).Style(style.FontSize(design.SizeSM), style.TextColor(design.Ink2), style.Padding(6, 6))
		}
	})
}

// A fold only replaces the section that owns it. New or reordered sessions
// still refresh the whole index through live.threads.
func (a *App) sessionSection(draw func(save func())) {
	var section region
	save := section.action(a.saveState)
	section.show(func() { draw(save) })
}

func (a *App) projectSection(group projectGroup, save func()) {
	const projectInset, folderWidth, folderGap = 6, 14, 8
	folded := a.folded[group.path]
	pinned := a.projectPinned(group.path)
	head := ui.ButtonBase().Style(style.Height(28), style.Padding(0, projectInset), style.Gap(folderGap), style.Radius(design.RadiusChip), style.Width(style.Fill), style.Cursor(style.CursorPointer)).Key("group:" + group.path).Label(group.name)
	hoverSurface(head, style.Transparent, design.Hover, design.Hover2)
	menu := a.projectActions(group, pinned)

	menuOpen := ui.NewSignal(false)
	hover := ui.NewSignal(false)
	head.OnHover(hover.Set)
	head.Children(func() {
		// The folder is the fold: open while its conversations show,
		// closed when they are put away.
		folder := kit.FolderClosed
		if !folded {
			folder = kit.FolderOpen
		}
		ui.Icon(folder).Style(style.Width(folderWidth), style.NoShrink(true), style.FontSize(14), style.TextColor(design.Ink3))
		ui.Text(group.name).Style(style.FontSize(design.SizeMD), style.FontWeight(600), style.TextColor(design.Ink), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1))
		if pinned {
			ui.Icon(kit.Pin).Style(style.FontSize(10.5), style.TextColor(design.Ink3))
		}

		ui.Show(func() bool { return hover.Get() || head.FocusWithin() || menuOpen.Get() }, func() {
			add := kit.IconButtonSized(kit.Plus, 22, 14, design.Ink2, "新建对话", a.action(func() {
				a.guardClick()
				a.changeProject(group.path, a.resetThread)
			}))
			add.Label("新建对话")
			more := kit.IconButtonSized(kit.More, 22, 14, design.Ink2, "项目操作", a.guardClick)
			more.Label("项目操作")
			more.PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{
				Placement: ui.Placement{Align: style.End}, Open: menuOpen,
			})
		})
	})
	head.OnClick(func() {
		if !a.clickGuarded() {
			a.folded[group.path] = !folded
			save()
		}
	})
	head.Tooltip(group.path)
	head.PopoverMenu(menu)

	ui.Column().Key("group-body:" + group.path).Style(style.Gap(1)).Children(func() {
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
			a.sessionRow(id, projectInset+folderWidth+folderGap)
		}
		if len(items) > groupLimit {
			a.groupMoreRow(group.path, len(items)-groupLimit, open, save)
		}
		ui.Box().Style(style.Height(8))
	})
}

// groupMoreRow is the one row a long project grows at its end: the first
// groupLimit conversations are the index, and the rest sit behind it. It says
// how many are waiting, and turns into 收起 once they are out.
func (a *App) groupMoreRow(path string, hidden int, open bool, save func()) {
	b := ui.ButtonBase().Style(style.Height(24), style.Padding(0, 7, 0, 20), style.Gap(5), style.Radius(design.RadiusChip), style.Width(style.Fill), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Start)).Key("group-more:" + path)
	hoverSurface(b, style.Transparent, design.Hover, design.Hover2)
	label := fmt.Sprintf("更多 %d 个", hidden)
	if open {
		label = "收起"
	}
	b.Children(func() {
		chev := ui.Icon(kit.ChevronRight).Style(style.FontSize(9.5), style.TextColor(design.Ink3))
		if open {
			chev.Style(style.Rotate(90))
		}
		ui.Text(label).Style(style.FontSize(design.SizeSM), style.TextColor(design.Ink2))
	})
	b.OnClick(func() { a.groupExpanded[path] = !open; save() })
}

func (a *App) projectActions(g projectGroup, pinned bool) func(*ui.Menu) {
	return func(m *ui.Menu) {
		label := "置顶项目"
		if pinned {
			label = "取消置顶"
		}
		m.Item(label).OnClick(a.live.threads.action(func() {
			if pinned {
				a.unpinProject(g.path)
			} else {
				a.pinProject(g.path)
			}
			a.saveState()
		}))
		m.Item(revealFileLabel()).OnClick(func() {
			a.revealFile(g.path)
		})
		m.Separator()
		m.Item("归档聊天").OnClick(a.action(func() {
			a.archiveProject(g)
		}))
		m.Item("移除项目").Danger().OnClick(a.action(func() {
			a.removeProject(g.path)
		}))
	}
}

// recentSection is 最近: the last conversations of every project, with the
// archived ones behind the same row.
func (a *App) recentSection(save func()) {
	// The badge counts everything; the list shows the newest few.
	all := a.recentThreads(0)
	rows := all
	if len(rows) > recentLimit {
		rows = rows[:recentLimit]
	}
	row := ui.ButtonBase().Style(style.Height(28), style.Padding(0, 6), style.Gap(6), style.Radius(design.RadiusChip), style.Width(style.Fill), style.Cursor(style.CursorPointer)).Key("recent")
	hoverSurface(row, style.Transparent, design.Hover, design.Hover2)
	row.Children(func() {
		ui.Icon(kit.Clock).Style(style.FontSize(12.5), style.TextColor(design.Ink3))
		ui.Text("最近").Style(style.FontSize(12.5), style.TextColor(design.Ink2), style.Grow(1))
		ui.Text(fmt.Sprint(len(all))).Style(style.Font(design.Mono), style.FontSize(9.8), style.TextColor(design.Faint))
		chev := ui.Icon(kit.ChevronRight).Style(style.FontSize(10), style.TextColor(design.Ink3))
		if a.recentOpen {
			chev.Style(style.Rotate(90))
		}
	})
	row.Label("最近")
	row.OnClick(func() {
		a.recentOpen = !a.recentOpen
		save()
	})
	row.PopoverMenu(func(m *ui.Menu) {
		m.Item("显示已归档任务").Checked(a.recentArchived).OnClick(func() {
			a.recentArchived = !a.recentArchived
			save()
		})
	})
	if !a.recentOpen {
		return
	}
	ui.Column().Style(style.Gap(1)).Children(func() {
		if len(rows) == 0 {
			ui.Text("最近没有任务。").Style(style.FontSize(11.2), style.TextColor(design.Faint), style.Padding(4, 20))
			return
		}
		for _, info := range rows {
			a.recentRow(info)
		}
		ui.Box().Style(style.Height(8))
	})
}

// recentRow is one line of 最近: the conversation, and the project it
// belongs to at the right.
func (a *App) recentRow(info codex.SessionInfo) {
	if a.renaming == info.ID {
		a.renameRow(info.ID, 20)
		return
	}
	b := ui.ButtonBase().Style(style.Height(26), style.Radius(design.RadiusChip), style.Width(style.Fill), style.Padding(0, 6, 0, 20), style.Gap(6), style.Cursor(style.CursorPointer), style.Align(style.Center))
	hoverSurface(b, style.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Text(info.DisplayName()).Style(style.FontSize(12.2), style.TextColor(design.Ink2), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1))
		if dir := filepath.Base(info.CWD); dir != "" && dir != "." {
			ui.Text(dir).Style(style.FontSize(9.6), style.TextColor(design.Faint), style.SingleLine(true))
		}
	})
	b.Label(info.DisplayName())
	b.OnClick(a.action(func() { a.openThread(info.ID) }))
	a.threadMenu(b, info.ID, info.DisplayName(), false, info.Archived)
}

func (a *App) groups() []projectGroup {
	var groups []projectGroup
	// A few projects at most usually; the map grows where a sidebar has
	// more, rather than reserving room for every conversation each frame.
	idx := make(map[string]int, min(len(a.order), 32))
	for _, id := range a.order {
		s := a.sessions[id]
		if s == nil || s.Info.ID == "" {
			continue
		}
		if a.search != "" && !matchSession(s.Info, a.search) {
			continue
		}
		path := s.Info.CWD
		if path == "" {
			path = "~"
		}
		if a.removed[path] {
			continue
		}
		i, ok := idx[path]
		if !ok {
			name := s.Info.ProjectName()
			if s.Info.CWD == "" {
				name = "Codex"
			}
			i = len(groups)
			idx[path] = i
			groups = append(groups, projectGroup{path: path, name: name})
		}
		groups[i].items = append(groups[i].items, id)
	}
	// Pinned conversations sit at the top of their project, in the order
	// they already have: a stable partition, as the sort this once was,
	// without its temporary slice and comparisons per frame.
	for i := range groups {
		items := groups[i].items
		pinned := 0
		for j := 0; j < len(items); j++ {
			if !a.pinned[items[j]] {
				continue
			}
			// Turn the run of unpinned rows before it one place right.
			id := items[j]
			copy(items[pinned+1:j+1], items[pinned:j])
			items[pinned] = id
			pinned++
		}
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

// matchSession reports whether a conversation's name contains the search
// text, ignoring case without building a lowercased copy of either: the
// sidebar asks for every row on every frame while a search is typed.
func matchSession(s interface{ DisplayName() string }, q string) bool {
	return foldContains(s.DisplayName(), q)
}

// foldContains reports whether s contains q under Unicode's simple case
// fold; both are walked rune by rune, so neither is copied.
func foldContains(s, q string) bool {
	if q == "" {
		return true
	}
	for i := range s {
		if foldHasPrefix(s[i:], q) {
			return true
		}
	}
	return false
}

func foldHasPrefix(s, q string) bool {
	for _, want := range q {
		if s == "" {
			return false
		}
		r, size := utf8.DecodeRuneInString(s)
		if !foldSame(r, want) {
			return false
		}
		s = s[size:]
	}
	return true
}

// foldSame reports whether two runes are one letter in either case, by
// walking the cycle Unicode's simple fold puts them in.
func foldSame(r, want rune) bool {
	if r == want {
		return true
	}
	for f := unicode.SimpleFold(want); f != want; f = unicode.SimpleFold(f) {
		if f == r {
			return true
		}
	}
	return false
}

func (a *App) sessionRow(id string, indent float32) {
	s := a.sessions[id]
	if s == nil {
		return
	}
	if a.renaming == id {
		a.renameRow(id, indent)
		return
	}
	active := a.current == s
	b := ui.ButtonBase().Key("session:"+id).Style(style.Height(32), style.Radius(design.RadiusControl), style.Width(style.Fill), style.Padding(0, 7, 0, indent), style.Gap(6), style.Cursor(style.CursorPointer), style.Align(style.Center))
	if active {
		b.Style(style.Background(design.AccentTint))
	} else {
		hoverSurface(b, style.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		weight := 400
		color := design.Ink
		if active {
			weight = 600
			color = design.AccentInk
		}
		// The title's first mark is the engine behind it, so a list shared
		// by two engines says which one a row will run on.
		if kind := agentapi.Kind(s.Info.Agent); kind != agentapi.KindNone {
			tip := agentLabel(kind) + " 会话"
			// The engine's mark wears the title's own ink, and turns accent
			// and breathes while this conversation is running: no separate
			// dot, and no second thing to read.
			tint, busy := color, s.Active
			if busy {
				tint = design.Info
			}
			kit.StatusMark(engineIcon(kind), 14, tint, busy).Style(style.NoShrink(true)).Label(tip).Tooltip(tip)
		}
		ui.Text(s.Info.DisplayName()).Style(style.FontSize(13), style.FontWeight(style.Weight(weight)), style.TextColor(color), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1))
		// The row's right end is the conversation's own: a pin, and the
		// menu. Keep the menu anchor mounted while the pointer is over the menu.
		pinned := a.pinned[id]

		menuOpen := ui.NewSignal(false)
		hover := ui.NewSignal(false)
		b.OnHover(hover.Set)

		ui.Show(func() bool { return hover.Get() || menuOpen.Get() }, func() {
			pinColor := design.Ink2
			pinTip := "置顶聊天"
			if pinned {
				pinColor, pinTip = design.AccentInk, "取消置顶"
			}
			pin := kit.IconButtonSized(kit.Pin, 24, 16, pinColor, pinTip, a.live.threads.action(func() {
				a.guardClick()
				a.togglePin(id)
			}))
			pin.Label(pinTip)
			// The ⋯ opens on the press, so the row must not also open the
			// conversation under it: guard here, ask above.
			more := kit.IconButtonSized(kit.More, 24, 16, design.Ink2, "任务操作", a.guardClick)
			more.Label("任务操作")
			more.PopoverMenuButton(a.threadActions(id, s.Info.DisplayName(), s.Active, false),
				ui.PopoverMenuButtonOptions{Placement: ui.Placement{Align: style.End}, Open: menuOpen,
					Item: style.FontSize(12.5)})
		}, func() {
			if pinned {
				ui.Icon(kit.Pin).Style(style.FontSize(16), style.TextColor(design.Ink2))
			}
		})
	})
	b.Label(s.Info.DisplayName())
	b.OnClick(a.action(func() {
		if a.clickGuarded() {
			return
		}
		a.openThread(id)
	}))
	if s.Active {
		b.Tooltip("正在运行")
	}
	a.threadMenu(b, s.Info.ID, s.Info.DisplayName(), s.Active, false)
}

// renameRow is the inline field a row becomes while it is being renamed.
func (a *App) renameRow(id string, indent float32) {
	ui.Row().Key("rename:"+id).Style(style.Height(32), style.Width(style.Fill), style.Padding(4, 8, 4, indent-8)).Children(func() {
		focus := a.inputs[&a.renameDraft] == nil && !a.settingsOpen
		field := ui.TextInput(a.inputSignal(&a.renameDraft))
		field.Style(style.FontSize(12.5), style.Height(26), style.Padding(0, 8, 0, 8), style.Radius(design.RadiusControl), style.Background(design.Surface), style.BorderWidth(1), style.BorderColor(design.LineStrong))
		if focus {
			field.AutoFocus()
		}
		field.OnTextKey(func(k ui.TextKey) bool {
			switch k.Key {
			case ui.KeyEnter:
				name := strings.TrimSpace(k.Text())
				a.renaming = ""
				a.live.threads.refresh()
				a.renameThread(id, name)
				return true
			case ui.KeyEscape:
				a.renaming = ""
				a.live.threads.refresh()
				return true
			}
			return false
		})
	})
}

func (a *App) sidebarFooter() {
	if a.conn != ConnConnecting && a.conn != ConnFailed {
		return
	}
	ui.Column().Style(style.Padding(6, 8, 8, 8), style.Gap(2)).Children(func() {
		kit.Hairline().Style(style.Margin(0, 2, 7, 2))

		switch a.conn {
		case ConnConnecting:
			ui.Row().Style(style.Gap(7), style.Padding(0, 6, 0, 6), style.Height(26), style.Align(style.Center)).Children(func() {
				ui.ProgressBar(-1).Style(style.Width(12))
				ui.Text("正在连接 Agent…").Style(style.FontSize(11.5), style.TextColor(design.Muted))
			})
		case ConnFailed:
			col := ui.Column().Style(style.Gap(2), style.Padding(2, 6, 4, 6))
			col.Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Icon(kit.Alert).Style(style.FontSize(11), style.TextColor(design.Red))
					ui.Text("未连接 Agent").Style(style.FontSize(11.5), style.TextColor(design.Text))
				})
				ui.Text(shortErr(a.errText)).Style(style.FontSize(10.5), style.TextColor(design.Muted), style.MaxLines(2))
			})
			col.Tooltip(a.errText)
		}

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
