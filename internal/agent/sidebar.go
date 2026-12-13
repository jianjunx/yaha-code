package agent

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/ui"
)

const defaultSidebarWidth float32 = 284

func (a *App) sidebar(c *ui.Context, bar ui.TitleBar) {
	col := ui.Column(c).Width(a.sideW).MinWidth(a.sideW).MaxWidth(a.sideW).Shrink(0).
		FillHeight().Background(design.Page)
	if !a.resizing {
		// Collapsing the sidebar glides; a drag follows the pointer.
		col.Transition(ui.ElementTransition{Size: true, Animation: &design.EaseOutStrong})
	}
	col.DragWindow()
	col.Children(func() {
		// The window controls float above the sidebar; leave room for them.
		ui.Row(c).Height(maxf(bar.Bottom+13, 34)).FillWidth().PaddingX(8).
			AlignItems(ui.Center).Justify(ui.End).Children(func() {
			kit.IconButtonSized(c, kit.PanelLeft, 26, 16, design.Ink2, "收起侧栏", a.toggleSidebar).Label("收起侧栏")
		})
		ui.Row(c).Height(36).PaddingX(14).Gap(8).Margin(0, 0, 10, 0).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(24).Height(24).Radius(7).Background(design.Accent).Center().Children(func() {
				ui.Icon(c, kit.Terminal).FontSize(16).TextColor(design.OnAccent)
			})
			ui.Text(c, "Yaha！").FontSize(16).FontWeight(600).TextColor(design.Ink)
		})
		a.sideActions(c)

		// Sessions header. Searching takes the row over instead of adding a
		// field under it, so the list below stays where it is.
		if a.searching {
			ui.Row(c).Padding(2, 8, 2, 8).AlignItems(ui.Center).Children(func() {
				a.searchField(c)
			})
		} else {
			ui.Row(c).Padding(6, 8, 6, 14).AlignItems(ui.Center).Children(func() {
				kit.SectionLabel(c, "项目").Grow(1)
				kit.IconButtonSized(c, kit.Search, 24, 13, design.Ink3, shortcutLabel("搜索任务  ⌘K"), func() {
					a.searching = true
				})
			})
		}

		ui.Scroll(c).Grow(1).ScrollbarStyle(design.PaneScrollbar).Padding(0, 8, 12, 8).Children(func() {
			a.sessionList(c)
		})

		a.sidebarFooter(c)
	})
}

// searchField replaces the sidebar header and keeps the close button inside the field.
func (a *App) searchField(c *ui.Context) {
	filledInput(ui.Row(c).Grow(1).Height(32).PaddingX(9).AlignItems(ui.Center)).Children(func() {
		ui.TextInputBase(c, &a.search).Placeholder("搜索任务…").FontSize(13).
			Grow(1).Height(26).TextColor(design.Text).PlaceholderColor(design.Ink3).AutoFocus()
		kit.IconButtonSized(c, kit.X, 22, 12, design.Muted, "关闭搜索", func() {
			a.searching = false
			a.search = ""
		})
	})
}

// sideActions is the new-session button, the first thing in the sidebar: a
// filled pastille, so it reads as a button rather than a card.
func (a *App) sideActions(c *ui.Context) {
	ui.Column(c).PaddingX(8).Gap(1).Children(func() {
		newBtn := ui.ButtonBase(c).Height(32).PaddingX(8).Gap(8).Radius(design.RadiusControl).
			FillWidth().Cursor(ui.CursorPointer).Border(1, design.LineStrong)
		hoverSurface(newBtn, design.Surface, design.Hover, design.Hover2)
		newBtn.Children(func() {
			ui.Icon(c, kit.Plus).FontSize(13.5).TextColor(design.Accent)
			ui.Text(c, "新建任务").FontSize(12.5).FontWeight(500).TextColor(design.Ink).Grow(1)
			kit.Key(c, shortcutLabel("⌘N"))
		})
		newBtn.Label("新建任务")
		newBtn.OnClick(a.newThread)
		ui.Box(c).Height(8)
	})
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
		Ease:     design.CurveOut,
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
	const projectInset, folderWidth, folderGap = 6, 14, 8
	groups := a.groups()
	for _, g := range groups {
		group := g
		folded := a.folded[group.path]
		pinned := a.projectPinned(group.path)
		head := ui.ButtonBase(c).Height(28).Padding(0, projectInset).Gap(folderGap).Radius(design.RadiusChip).
			FillWidth().Cursor(ui.CursorPointer).Key("group:" + group.path).Label(group.name)
		hoverSurface(head, ui.Transparent, design.Hover, design.Hover2)
		menu := a.projectActions(group, pinned)
		menuOpen := ui.Local(head, "project-menu-open", func() bool { return false })
		head.Children(func() {
			// The folder is the fold: open while its conversations show,
			// closed when they are put away.
			folder := kit.FolderClosed
			if !folded {
				folder = kit.FolderOpen
			}
			ui.Icon(c, folder).Width(folderWidth).Shrink(0).FontSize(14).TextColor(design.Ink3)
			ui.Text(c, group.name).FontSize(12.5).FontWeight(600).TextColor(design.Ink).
				SingleLine().Ellipsis("…").Grow(1)
			if pinned {
				ui.Icon(c, kit.Pin).FontSize(10.5).TextColor(design.Ink3)
			}
			if head.Hovered() || head.FocusWithin() || *menuOpen {
				add := kit.IconButtonSized(c, kit.Plus, 22, 14, design.Ink2, "新建对话", func() {
					a.guardClick()
					a.changeProject(group.path, a.resetThread)
				})
				add.Label("新建对话")
				more := kit.IconButtonSized(c, kit.More, 22, 15, design.Ink2, "项目操作", a.guardClick)
				more.Label("项目操作")
				more.PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{
					At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Open: menuOpen,
				})
			}
		})
		head.OnClick(func() {
			if !a.clickGuarded() {
				a.folded[group.path] = !folded
				a.saveState()
			}
		})
		head.Tooltip(group.path)
		head.PopoverMenu(menu)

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
				a.sessionRow(c, id, projectInset+folderWidth+folderGap)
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
		FillWidth().Cursor(ui.CursorPointer).AlignItems(ui.Center).Justify(ui.Start).Key("group-more:" + path)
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
	b.OnClick(func() { a.groupExpanded[path] = !open; a.saveState() })
}

func (a *App) projectActions(g projectGroup, pinned bool) func(*ui.Menu) {
	return func(m *ui.Menu) {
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
		if m.Item(revealFileLabel()).Chosen() {
			a.revealFile(g.path)
		}
		m.Separator()
		if m.Item("归档聊天").Chosen() {
			a.archiveProject(g)
		}
		if m.Item("移除项目").Danger().Chosen() {
			a.removeProject(g.path)
		}
	}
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

func (a *App) sessionRow(c *ui.Context, id string, indent float32) {
	s := a.sessions[id]
	if s == nil {
		return
	}
	if a.renaming == id {
		a.renameRow(c, id, indent)
		return
	}
	active := a.current == s
	b := ui.ButtonBase(c).Key("session:"+id).Height(30).Radius(design.RadiusControl).FillWidth().
		Padding(0, 7, 0, indent).Gap(6).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	if active {
		// Reserve the marker inside the existing indent so titles stay aligned.
		b.Padding(0, 7, 0, indent-9).Background(design.AccentTint)
	} else {
		hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		weight := 400
		color := design.Ink
		if active {
			ui.Box(c).Width(3).Height(14).Radius(2).Background(design.Accent).Shrink(0)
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
				tint = design.Accent
			}
			kit.StatusMark(c, engineIcon(kind), 14, tint, busy).Shrink(0).Label(tip).Tooltip(tip)
		}
		ui.Text(c, s.Info.DisplayName()).FontSize(13).FontWeight(weight).TextColor(color).
			SingleLine().Ellipsis("…").Grow(1)
		// The row's right end is the conversation's own: a pin, and the
		// menu. Keep the menu anchor mounted while the pointer is over the menu.
		pinned := a.pinned[id]
		menuOpen := ui.Local(b, "task-menu-open", func() bool { return false })
		if b.Hovered() || *menuOpen {
			pinColor := design.Ink2
			pinTip := "置顶聊天"
			if pinned {
				pinColor, pinTip = design.AccentInk, "取消置顶"
			}
			pin := kit.IconButtonSized(c, kit.Pin, 24, 15, pinColor, pinTip, func() {
				a.guardClick()
				a.togglePin(id)
			})
			pin.Label(pinTip)
			// The ⋯ opens on the press, so the row must not also open the
			// conversation under it: guard here, ask above.
			more := kit.IconButtonSized(c, kit.More, 24, 16, design.Ink2, "任务操作", a.guardClick)
			more.Label("任务操作")
			more.PopoverMenuButton(a.threadActions(id, s.Info.DisplayName(), s.Active, false),
				ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Open: menuOpen,
					Item: func(it ui.Element) { it.FontSize(12.5) }})
			return
		}
		if pinned {
			ui.Icon(c, kit.Pin).FontSize(15).TextColor(design.Ink2)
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
	ui.Row(c).Key("rename:"+id).Height(30).FillWidth().Padding(4, 8, 4, indent-8).Children(func() {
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
	if a.conn != ConnConnecting && a.conn != ConnFailed {
		return
	}
	ui.Column(c).Padding(6, 8, 8, 8).Gap(2).Children(func() {
		kit.Hairline(c).Margin(0, 2, 7, 2)
		switch a.conn {
		case ConnConnecting:
			ui.Row(c).Gap(7).PaddingX(6).Height(26).AlignItems(ui.Center).Children(func() {
				ui.Progress(c, -1).Width(12)
				ui.Text(c, "正在连接 Agent…").FontSize(11.5).TextColor(design.Muted)
			})
		case ConnFailed:
			col := ui.Column(c).Gap(2).Padding(2, 6, 4, 6)
			col.Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, kit.Alert).FontSize(11).TextColor(design.Red)
					ui.Text(c, "未连接 Agent").FontSize(11.5).TextColor(design.Text)
				})
				ui.Text(c, shortErr(a.errText)).FontSize(10.5).TextColor(design.Muted).MaxLines(2)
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
