package agent

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/ui"
)

func (a *App) sidebar(c *ui.Context, bar ui.TitleBar) {
	col := ui.Column(c).Width(244).FillHeight().Background(design.Surface).
		BorderWidth(0, 1, 0, 0).BorderColor(design.Line).
		Transition(ui.ElementTransition{Size: true, Animation: &design.EaseOutStrong})
	col.DragWindow()
	col.Children(func() {
		// The window controls float above the sidebar; leave room for them.
		ui.Row(c).Height(maxf(bar.Bottom+13, 34)).FillWidth()
		a.sideActions(c)

		// Sessions header.
		ui.Row(c).Padding(10, 2, 6, 12).AlignItems(ui.Center).Children(func() {
			kit.SectionLabel(c, "会话").Grow(1)
			if a.searching {
				kit.IconButtonSized(c, kit.X, 20, 11, design.Muted, "关闭搜索", func() {
					a.searching = false
					a.search = ""
				})
			} else {
				a.filterButton(c)
				kit.IconButtonSized(c, kit.Search, 20, 11.5, design.Ink3, "搜索会话  ⌘K", func() {
					a.searching = true
				})
				a.sideMoreMenu(c)
			}
		})

		if a.searching {
			field := ui.TextInput(c, &a.search).Placeholder("搜索会话…").FontSize(12).Height(26).
				PaddingX(8).Radius(design.RadiusControl).Background(design.Inset).
				Border(1, design.Line)
			field.Margin(0, 8, 8, 8).AutoFocus()
		}

		ui.Scroll(c).Grow(1).Padding(0, 8, 12, 8).Children(func() {
			a.sessionList(c)
		})

		a.sidebarFooter(c)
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
			ui.Text(c, "新会话").FontSize(12.5).FontWeight(500).TextColor(design.Ink).Grow(1)
			kit.Key(c, "⌘N")
		})
		newBtn.Label("新会话")
		newBtn.OnClick(a.newThread)
		ui.Box(c).Height(8)
	})
}

// sideMoreMenu holds what the sidebar's top row used to: the working
// directory, a new session, and the settings page.
func (a *App) sideMoreMenu(c *ui.Context) {
	btn := kit.IconButtonSized(c, kit.More, 20, 12, design.Ink3, "更多", nil)
	btn.PopoverMenu(func(m *ui.Menu) {
		if m.Item("新会话").Shortcut(ui.Cmd, ui.KeyN).Chosen() {
			a.newThread()
		}
		m.Separator()
		if m.Item("切换工作目录…").Chosen() {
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
		m.Separator()
		if m.Item("设置…").Shortcut(ui.Cmd, ui.KeyComma).Chosen() {
			a.showPage(PageCustomizations)
		}
	})
}

// filterButton narrows the list to running sessions or to this folder.
func (a *App) filterButton(c *ui.Context) {
	b := kit.IconButtonSized(c, kit.Filter, 22, 12.5, design.Muted, "筛选", nil)
	if a.onlyActive || a.onlyHere {
		b.Background(design.AccentTint)
		b.Tooltip("筛选已启用")
	}
	b.PopoverMenu(func(m *ui.Menu) {
		if m.Item("只看运行中").Checked(a.onlyActive).Chosen() {
			a.onlyActive = !a.onlyActive
		}
		if m.Item("只看当前仓库").Checked(a.onlyHere).Chosen() {
			a.onlyHere = !a.onlyHere
		}
		if a.onlyActive || a.onlyHere {
			m.Separator()
			if m.Item("清除筛选").Chosen() {
				a.onlyActive = false
				a.onlyHere = false
			}
		}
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
		Ease:     ui.CubicBezier(0, 0, .2, 1),
	})
}

type projectGroup struct {
	path  string
	name  string
	items []string
}

// sessionList draws the sessions grouped by project, then the archived
// threads. Rows are single lines: the list is a navigation index, not a
// dashboard, so only the title earns space.
func (a *App) sessionList(c *ui.Context) {
	groups := a.groups()
	for _, g := range groups {
		group := g
		folded := a.folded[group.path]
		head := ui.ButtonBase(c).Height(26).Padding(0, 6).Gap(6).Radius(design.RadiusChip).
			FillWidth().Cursor(ui.CursorPointer).Key("group:" + group.path)
		hoverSurface(head, ui.Transparent, design.Hover, design.Hover2)
		head.Children(func() {
			chev := ui.Icon(c, kit.ChevronRight).FontSize(9.5).TextColor(design.Ink3)
			if !folded {
				chev.Rotate(90)
			}
			ui.Text(c, group.name).FontSize(12).FontWeight(500).TextColor(design.Ink2).
				SingleLine().Ellipsis("…").Grow(1)
			ui.Text(c, fmt.Sprint(len(group.items))).Font(design.Mono).
				FontSize(9.8).TextColor(design.Faint)
		})
		head.OnClick(func() { a.folded[group.path] = !folded })
		head.Tooltip(group.path)

		ui.Column(c).Key("group-body:" + group.path).Gap(1).Children(func() {
			if folded {
				return
			}
			for _, id := range group.items {
				a.sessionRow(c, id, 20)
			}
			ui.Box(c).Height(8)
		})
	}

	if len(a.archived) > 0 {
		row := ui.ButtonBase(c).Height(28).Padding(0, 6).Gap(6).Radius(design.RadiusChip).
			FillWidth().Cursor(ui.CursorPointer)
		hoverSurface(row, ui.Transparent, design.Hover, design.Hover2)
		row.Children(func() {
			ui.Icon(c, kit.Archive).FontSize(12.5).TextColor(design.Ink3)
			ui.Text(c, "Done").FontSize(12.5).TextColor(design.Ink2).Grow(1)
			ui.Text(c, fmt.Sprint(len(a.archived))).Font(design.Mono).FontSize(9.8).TextColor(design.Faint)
			chev := ui.Icon(c, kit.ChevronRight).FontSize(10).TextColor(design.Ink3)
			if a.showDone {
				chev.Rotate(90)
			}
		})
		row.OnClick(func() { a.showDone = !a.showDone })
		if a.showDone {
			for _, info := range a.archived {
				a.archivedRow(c, info)
			}
		}
	}

	if len(groups) == 0 && len(a.archived) == 0 && a.conn == ConnReady {
		msg := "还没有会话，从上方开始。"
		if a.search != "" {
			msg = "没有匹配的会话。"
		} else if a.onlyActive || a.onlyHere {
			msg = "筛选之后没有会话。"
		}
		ui.Text(c, msg).FontSize(11.5).TextColor(design.Faint).Padding(6, 6)
	}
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
		if a.onlyActive && !s.Active {
			continue
		}
		if a.onlyHere && s.Info.CWD != a.workdir() {
			continue
		}
		path := s.Info.CWD
		name := s.Info.ProjectName()
		if path == "" {
			path, name = "~", "Codex"
		}
		i, ok := idx[path]
		if !ok {
			i = len(groups)
			idx[path] = i
			groups = append(groups, projectGroup{path: path, name: name})
		}
		groups[i].items = append(groups[i].items, id)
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
		if rel := relativeTime(s.Info.UpdatedAt); rel != "" {
			ui.Text(c, rel).FontSize(9.8).TextColor(design.Faint).SingleLine()
		}
	})
	b.Label(s.Info.DisplayName())
	b.OnClick(func() { a.openThread(id) })
	if s.Active {
		b.Tooltip("正在运行")
	}
	a.sessionMenu(c, b, s)
}

// sessionMenu gives a row the actions the server supports: rename, archive,
// copy the id, and stop a running turn.
func (a *App) sessionMenu(c *ui.Context, row ui.Element, s *Session) {
	id := s.Info.ID
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("重命名").Chosen() {
			a.renaming = id
			a.renameDraft = s.Info.DisplayName()
		}
		if m.Item("复制会话 ID").Chosen() {
			if err := a.clipboard(id); err != nil {
				a.setNotice("复制失败：" + err.Error())
			} else {
				a.setNotice("已复制会话 ID")
			}
		}
		if s.Active && m.Item("中断这一轮").Chosen() {
			a.current = s
			a.interrupt()
		}
		m.Separator()
		if m.Item("归档").Chosen() {
			a.archiveThread(id, true)
		}
	})
}

// renameRow is the inline field a row becomes while it is being renamed.
func (a *App) renameRow(c *ui.Context, id string, indent float32) {
	ui.Row(c).Key("rename:"+id).Height(30).FillWidth().Padding(4, 8, 4, indent).Children(func() {
		field := ui.TextInput(c, &a.renameDraft).FontSize(12.5).Height(26).PaddingX(8).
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

func (a *App) archivedRow(c *ui.Context, info codex.SessionInfo) {
	b := ui.ButtonBase(c).Height(26).Radius(design.RadiusChip).FillWidth().
		Padding(0, 7, 0, 34).Gap(6).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Text(c, info.DisplayName()).FontSize(12.2).TextColor(design.Muted).SingleLine().Grow(1)
	})
	b.OnClick(func() { a.openThread(info.ID) })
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
			gear.PopoverMenu(func(m *ui.Menu) {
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
					a.showPage(PageCustomizations)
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
