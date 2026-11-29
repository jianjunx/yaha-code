package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// queueFind waits for typing to pause, then searches. Every keystroke bumps
// the generation, so a reply for an older query is dropped on arrival.
func (a *App) queueFind() {
	a.findSeq++
	seq := a.findSeq
	time.AfterFunc(280*time.Millisecond, func() {
		a.update(func() {
			if seq == a.findSeq {
				a.runFind()
			}
		})
	})
}

// runFind searches the working folder in the background.
func (a *App) runFind() {
	q := strings.TrimSpace(a.findQuery)
	a.findSeq++
	seq := a.findSeq
	if q == "" {
		a.findRes = workspace.Result{}
		a.findBusy = false
		return
	}
	root := a.workdir()
	opts := a.findOpts
	a.findBusy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		res := workspace.Search(ctx, root, q, opts, 500)
		a.update(func() {
			if seq != a.findSeq {
				return
			}
			a.findBusy = false
			a.findRes = res
		})
	}()
}

// findBody is the search panel: the field and its options, the summary, and
// the hits grouped by file. A hit opens the file at its line.
func (a *App) findBody(c *ui.Context) {
	ui.Column(c).Grow(1).Children(func() {
		ui.Column(c).Padding(8, 9).Gap(6).Children(func() {
			a.findField(c)
			a.findOptions(c)
			if a.findOpts.Include != "" || a.findOpts.Exclude != "" || a.findFiltersOpen {
				a.findFilters(c)
			}
			if a.findReplaceOpen {
				a.findReplaceRow(c)
			}
		})
		kit.SoftRule(c)
		a.findSummary(c)
		ui.Scroll(c).Grow(1).Padding(2, 4, 8, 4).Children(func() {
			a.findResults(c)
		})
	})
}

// findField is the query box: search glyph, input, clear.
func (a *App) findField(c *ui.Context) {
	row := ui.Row(c).Height(34).Padding(0, 8).Gap(7).Radius(design.RadiusControl).
		AlignItems(ui.Center).Background(design.Surface).Border(1, design.LineStrong)
	row = design.Shadow(row, 1)
	row.Children(func() {
		ui.Icon(c, kit.Search).FontSize(13).TextColor(design.Ink3)
		field := ui.TextInputBase(c, &a.findQuery).FontSize(12.5).Placeholder("在仓库中搜索…").
			Grow(1).Height(26).TextColor(design.Text).PlaceholderColor(design.Ink3)
		field.AutoFocus()
		field.OnChange(func() {
			a.findSeq++
			a.queueFind()
		})
		field.OnTextKey(func(k ui.TextKey) bool {
			switch k.Key {
			case ui.KeyEnter:
				a.findQuery = k.Text()
				a.runFind()
				return true
			case ui.KeyEscape:
				k.SetText("")
				a.clearFind()
				return true
			}
			return false
		})
		if a.findQuery != "" {
			kit.IconButtonSized(c, kit.X, 18, 9, design.Ink3, "清空", a.clearFind)
		}
	})
}

// clearFind empties the field and forgets the results, including a search
// that is still in flight: without that, its reply is dropped by the
// generation check and the panel spins forever.
func (a *App) clearFind() {
	a.findSeq++
	a.findQuery = ""
	a.findRes = workspace.Result{}
	a.findBusy = false
}

// findOptions is the row of toggles, the filter toggle and the replace
// toggle, as the one the editor's search shows.
func (a *App) findOptions(c *ui.Context) {
	ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
		a.findToggle(c, kit.CaseSensitive, "区分大小写", &a.findOpts.CaseSensitive)
		a.findWordToggle(c)
		a.findRegexToggle(c)
		ui.Spacer(c).Grow(1)
		b := kit.IconButtonSized(c, kit.Filter, 22, 11.5, design.Ink3, "包含与排除", func() {
			a.findFiltersOpen = !a.findFiltersOpen
		})
		if a.findFiltersOpen || a.findOpts.Include != "" || a.findOpts.Exclude != "" {
			b.Background(design.Field)
		}
		b = kit.IconButtonSized(c, kit.ChevronsLeftRight, 22, 11.5, design.Ink3, "替换", func() {
			a.findReplaceOpen = !a.findReplaceOpen
		})
		if a.findReplaceOpen {
			b.Background(design.Field)
		}
	})
}

func (a *App) findToggle(c *ui.Context, ic *ui.SVG, tip string, on *bool) {
	b := ui.ButtonBase(c).Size(22, 22).Radius(design.RadiusChip).Cursor(ui.CursorPointer)
	if *on {
		b.Background(design.AccentTint)
	} else {
		hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink3
		if *on {
			color = design.AccentInk
		}
		ui.Icon(c, ic).FontSize(12).TextColor(color)
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(func() {
		*on = !*on
		a.runFind()
	})
}

func (a *App) findWordToggle(c *ui.Context) {
	b := ui.ButtonBase(c).Size(22, 22).Radius(design.RadiusChip).Cursor(ui.CursorPointer)
	if a.findOpts.WholeWord {
		b.Background(design.AccentTint)
	} else {
		hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink3
		if a.findOpts.WholeWord {
			color = design.AccentInk
		}
		ui.Text(c, "ab").Font(design.Mono).FontSize(10.5).FontWeight(500).TextColor(color)
		ui.Box(c).Height(1).Width(11).Background(color).Margin(0, 0, 0, 0)
	})
	b.Label("全字匹配")
	b.Tooltip("全字匹配")
	b.OnClick(func() {
		a.findOpts.WholeWord = !a.findOpts.WholeWord
		a.runFind()
	})
}

func (a *App) findRegexToggle(c *ui.Context) {
	b := ui.ButtonBase(c).Size(22, 22).Radius(design.RadiusChip).Cursor(ui.CursorPointer)
	if a.findOpts.Regex {
		b.Background(design.AccentTint)
	} else {
		hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink3
		if a.findOpts.Regex {
			color = design.AccentInk
		}
		ui.Text(c, ".*").Font(design.Mono).FontSize(11).TextColor(color)
	})
	b.Label("正则表达式")
	b.Tooltip("正则表达式")
	b.OnClick(func() {
		a.findOpts.Regex = !a.findOpts.Regex
		a.runFind()
	})
}

// findFilters is the include and exclude row.
func (a *App) findFilters(c *ui.Context) {
	ui.Column(c).Gap(4).Children(func() {
		a.filterField(c, "包含：*.go, src/**", &a.findOpts.Include)
		a.filterField(c, "排除：dist, *.min.js", &a.findOpts.Exclude)
	})
}

func (a *App) filterField(c *ui.Context, placeholder string, value *string) {
	f := ui.TextInputBase(c, value).FontSize(11).Height(26).PaddingX(8).
		Radius(design.RadiusChip).Background(design.Inset).Border(1, design.Line).
		Placeholder(placeholder).PlaceholderColor(design.Ink3).TextColor(design.Text)
	f.OnChange(func() {
		a.findSeq++
		a.queueFind()
	})
	f.OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEnter {
			a.runFind()
			return true
		}
		return false
	})
}

// findReplaceRow is the replacement text and the button that applies it.
func (a *App) findReplaceRow(c *ui.Context) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		box := ui.Row(c).Grow(1).Height(28).PaddingX(8).Radius(design.RadiusChip).
			AlignItems(ui.Center).Background(design.Inset).Border(1, design.Line)
		box.Children(func() {
			ui.Text(c, "→").Font(design.Mono).FontSize(11).TextColor(design.Ink3)
			ui.TextInputBase(c, &a.findReplace).FontSize(11.5).Grow(1).Height(24).
				Placeholder("替换为…").PlaceholderColor(design.Ink3).TextColor(design.Text)
		})
		btn := kit.QuietButton(c, "全部替换", a.replaceAll)
		btn.Disabled(strings.TrimSpace(a.findQuery) == "" || a.findBusy)
	})
}

func (a *App) findSummary(c *ui.Context) {
	ui.Row(c).Height(28).Padding(0, 11, 0, 11).Gap(6).AlignItems(ui.Center).Children(func() {
		switch {
		case a.findBusy:
			ui.Spinner(c).FontSize(10).TextColor(design.Faint)
			ui.Text(c, "正在搜索…").FontSize(10.5).TextColor(design.Muted)
		case a.findRes.Err != "":
			ui.Icon(c, kit.Alert).FontSize(11).TextColor(design.Red)
			ui.Text(c, a.findRes.Err).FontSize(10.5).TextColor(design.Red).SingleLine().Grow(1)
		case a.findRes.Query != "":
			text := fmt.Sprintf("%d 个结果 · %d 个文件", len(a.findRes.Hits), a.findRes.Files)
			if a.findRes.Truncated {
				text += " · 已截断"
			}
			ui.Text(c, text).FontSize(10.5).TextColor(design.Muted).Grow(1)
			ui.Text(c, fmt.Sprintf("%dms", a.findRes.Took.Milliseconds())).
				Font(design.Mono).FontSize(10).TextColor(design.Faint)
		default:
			ui.Text(c, "边输入边搜索这个仓库").FontSize(11).TextColor(design.Faint)
		}
	})
}

// findResults draws one group per file, collapsible by its header.
func (a *App) findResults(c *ui.Context) {
	if len(a.findRes.Hits) == 0 {
		if a.findRes.Query != "" && !a.findBusy {
			ui.Column(c).Padding(16, 12).Gap(4).Children(func() {
				ui.Text(c, "没有匹配的内容").FontSize(11.5).TextColor(design.Muted)
				ui.Text(c, "试试更短的关键词，或者关掉大小写、全字匹配。").FontSize(10.5).TextColor(design.Faint)
			})
		}
		return
	}
	type group struct {
		path string
		hits []workspace.Hit
	}
	var groups []group
	idx := map[string]int{}
	for _, hit := range a.findRes.Hits {
		i, ok := idx[hit.Path]
		if !ok {
			i = len(groups)
			idx[hit.Path] = i
			groups = append(groups, group{path: hit.Path})
		}
		groups[i].hits = append(groups[i].hits, hit)
	}
	for _, g := range groups {
		group := g
		folded := a.findFolded[group.path]
		head := ui.ButtonBase(c).Height(26).FillWidth().Radius(design.RadiusChip).
			Padding(0, 5).Gap(5).Cursor(ui.CursorPointer).AlignItems(ui.Center)
		hoverSurface(head, ui.Transparent, design.Hover, design.Hover2)
		head.Children(func() {
			chev := ui.Icon(c, kit.ChevronRight).FontSize(9.5).TextColor(design.Faint)
			if !folded {
				chev.Rotate(90)
			}
			ui.Icon(c, fileIcon(group.path)).FontSize(11.5).TextColor(design.AccentInk)
			ui.Text(c, group.path).Font(design.Mono).FontSize(10.6).
				FontWeight(500).TextColor(design.Text).SingleLine().Ellipsis("…").Grow(1)
			kit.Tag(c, fmt.Sprint(len(group.hits)), design.Ink3, design.Inset)
		})
		head.Tooltip(workspace.Rel(a.workdir(), group.path))
		head.OnClick(func() { a.findFolded[group.path] = !folded })
		head.PopoverMenu(func(m *ui.Menu) {
			if m.Item("打开文件").Chosen() {
				a.openFileTab(a.absPath(group.path), group.hits[0].Line)
			}
			if m.Item("加入输入框").Chosen() {
				a.mention(a.absPath(group.path))
			}
			if m.Item("复制路径").Chosen() {
				if err := a.clipboard(workspace.Rel(a.workdir(), a.absPath(group.path))); err != nil {
					a.setNotice("复制失败：" + err.Error())
				} else {
					a.setNotice("已复制路径")
				}
			}
		})
		if folded {
			continue
		}
		for _, hit := range group.hits {
			a.findHit(c, hit)
		}
		ui.Box(c).Height(5)
	}
}

func (a *App) findHit(c *ui.Context, h workspace.Hit) {
	row := ui.ButtonBase(c).Height(24).FillWidth().Radius(design.RadiusControl).
		Padding(0, 7, 0, 9).Gap(8).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	hoverSurface(row, ui.Transparent, design.Hover, design.Hover2)
	text := strings.TrimRight(h.Text, " \t")
	text = strings.ReplaceAll(text, "\t", "  ")
	if len([]rune(text)) > 160 {
		text = string([]rune(text)[:160]) + "…"
	}
	row.Children(func() {
		ui.Textf(c, "%d", h.Line).Font(design.Mono).FontSize(10).
			TextColor(design.Ink3).Width(26).TextAlign(ui.End)
		a.hitLine(c, text)
	})
	row.Label(fmt.Sprintf("%s:%d", h.Path, h.Line))
	row.Tooltip(fmt.Sprintf("%s:%d", h.Path, h.Line))
	row.OnClick(func() { a.openFileTab(a.absPath(h.Path), h.Line) })
}

// hitLine prints the matching line with its match tinted, so a row of
// results says why it is there. The word comes from the result, not from
// the field, so a row still highlights while the next query is typed.
func (a *App) hitLine(c *ui.Context, text string) {
	trimmed := strings.TrimLeft(text, " ")
	indent := len(text) - len(trimmed)
	low := strings.ToLower(trimmed)
	needle := strings.ToLower(strings.TrimSpace(a.findRes.Query))
	i := -1
	if needle != "" && !a.findOpts.Regex {
		i = strings.Index(low, needle)
	}
	if i < 0 || a.findOpts.Regex {
		ui.Text(c, strings.TrimSpace(text)).Font(design.Mono).FontSize(10.5).
			TextColor(design.Muted).NoWrap().Grow(1)
		return
	}
	pre := trimmed[:i]
	match := trimmed[i : i+len(needle)]
	post := trimmed[i+len(needle):]
	if indent > 0 {
		pre = strings.Repeat(" ", indent) + pre
	}
	ui.Row(c).Gap(0).Grow(1).Children(func() {
		if pre != "" {
			ui.Text(c, pre).Font(design.Mono).FontSize(10.5).TextColor(design.Muted).NoWrap()
		}
		ui.Text(c, match).Font(design.Mono).FontSize(10.5).TextColor(design.AccentInk).
			Background(design.AccentTint).NoWrap()
		if post != "" {
			ui.Text(c, post).Font(design.Mono).FontSize(10.5).TextColor(design.Muted).NoWrap()
		}
	})
}

// replaceAll rewrites every match in the repository, with the same filters
// the search used. The search's own results stop at 500 hits, so they can
// say what it will do but not how much.
func (a *App) replaceAll() {
	q := strings.TrimSpace(a.findQuery)
	if q == "" {
		return
	}
	replacement := a.findReplace
	opts := a.findOpts
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:    mygo.MessageWarning,
			Title:   "全部替换",
			Message: fmt.Sprintf("把 “%s” 替换为 “%s”？", q, replacement),
			Detail: "这个仓库里所有匹配的地方都会改写，按当前的包含 / 排除过滤；" +
				"搜索结果最多显示 500 条，实际改写的可能更多。替换会直接写入磁盘，无法撤销。",
			Buttons: []string{"取消", "替换"},
			// The second button is the one that acts.
			DefaultButton:      0,
			CancelButton:       0,
			DestructiveButtons: []int{1},
		})
		if err != nil || res.Button != 1 {
			return
		}
		a.update(func() { a.findBusy = true })
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		out := workspace.Replace(ctx, a.workdir(), q, replacement, opts)
		a.update(func() {
			a.findBusy = false
			if out.Err != "" && out.Count == 0 {
				a.setNotice("替换失败：" + out.Err)
				return
			}
			notice := fmt.Sprintf("已替换 %d 处，共 %d 个文件", out.Count, out.Files)
			if out.Failed > 0 {
				notice += fmt.Sprintf("，%d 个没能写入", out.Failed)
			}
			if out.Err != "" {
				notice += "（" + out.Err + "）"
			}
			a.setNotice(notice)
			for _, rel := range out.Paths {
				a.reloadOpenFile(filepath.Join(a.workdir(), rel))
			}
			a.refreshGit()
			a.runFind()
		})
	}()
}

// reloadOpenFile reads a file again when an operation outside the viewer
// changed it.
func (a *App) reloadOpenFile(path string) {
	for i := range a.tabs {
		t := &a.tabs[i]
		if t.Kind != TabFile || t.Path != path {
			continue
		}
		t.Loading = true
		t.Err = ""
		t.Body = ""
		a.loadFile(t)
	}
}
