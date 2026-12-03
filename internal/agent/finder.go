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
			if seq != a.findSeq || root != a.workdir() {
				return
			}
			a.findBusy = false
			a.findRes = res
		})
	}()
}

// findBody is the search panel: the two fields and their options, the
// summary, and the hits grouped by file. A hit opens the file at its line.
func (a *App) findBody(c *ui.Context) {
	ui.Column(c).Grow(1).Children(func() {
		ui.Column(c).Padding(8, 9).Gap(6).Children(func() {
			a.findFields(c)
		})
		kit.SoftRule(c)
		a.findSummary(c)
		ui.Scroll(c).TrackScroll(&a.findScroll).Grow(1).ScrollbarStyle(design.PaneScrollbar).Padding(2, 4, 8, 4).Children(func() {
			a.findResults(c)
		})
	})
}

// findFields is the query, the replacement beneath it while that is shown,
// and the include / exclude row: the chevron at their left folds the
// replacement away, as the search in an editor does.
func (a *App) findFields(c *ui.Context) {
	ui.Row(c).Gap(2).AlignItems(ui.Start).Children(func() {
		a.findReplaceToggle(c)
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			a.findSearchField(c)
			if a.findReplaceOpen {
				a.findReplaceField(c)
			}
			if a.findOpts.Include != "" || a.findOpts.Exclude != "" || a.findFiltersOpen {
				a.findFilters(c)
			}
		})
	})
}

// findReplaceToggle is the chevron beside the fields: it points right while
// the replacement is folded away, and down while it is shown.
func (a *App) findReplaceToggle(c *ui.Context) {
	tip := "替换"
	if a.findReplaceOpen {
		tip = "收起替换"
	}
	b := ui.ButtonBase(c).Size(15, 26).Radius(design.RadiusChip).Cursor(ui.CursorPointer).KeepFocus()
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ic := ui.Icon(c, kit.ChevronRight).FontSize(12).TextColor(design.Ink3)
		if a.findReplaceOpen {
			ic.Rotate(90)
		}
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(func() {
		a.findReplaceOpen = !a.findReplaceOpen
		// The keyboard follows the chevron into the row it just opened.
		a.findFocus = a.findReplaceOpen
	})
}

// findBox is the look both fields share: a filled, hairline-edged box a
// little shorter than the panel's header, so the results keep the room.
func findBox(c *ui.Context) ui.Element {
	return ui.Row(c).Height(26).PaddingX(6).Gap(1).Radius(design.RadiusControl).
		AlignItems(ui.Center).Background(design.Field).Border(1, design.Line)
}

// findSearchField is the query: the input, the toggles that say how it
// matches and the filter button, all inside the one box.
func (a *App) findSearchField(c *ui.Context) {
	box := findBox(c)
	box.Children(func() {
		field := ui.TextInputBase(c, &a.findQuery).FontSize(12).Placeholder("搜索").
			Grow(1).Height(22).TextColor(design.Text).PlaceholderColor(design.Ink3)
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
			kit.IconButtonSized(c, kit.X, 18, 10, design.Ink3, "清空", a.clearFind)
		}
		a.findToggle(c, kit.CaseSensitive, "区分大小写", &a.findOpts.CaseSensitive)
		a.findWordToggle(c)
		a.findRegexToggle(c)
		a.findFilterToggle(c)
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

// findToggle is one of the letter toggles that change how the query
// matches: its glyph takes the accent while it is on.
func (a *App) findToggle(c *ui.Context, ic *ui.SVG, tip string, on *bool) {
	b := ui.ButtonBase(c).Size(18, 18).Radius(design.RadiusChip).Cursor(ui.CursorPointer).KeepFocus()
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
		ui.Icon(c, ic).FontSize(10.5).TextColor(color)
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(func() {
		*on = !*on
		a.runFind()
	})
}

func (a *App) findWordToggle(c *ui.Context) {
	b := ui.ButtonBase(c).Size(18, 18).Radius(design.RadiusChip).Cursor(ui.CursorPointer).KeepFocus()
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
		ui.Column(c).Gap(1).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "ab").Font(design.Mono).FontSize(9).FontWeight(500).TextColor(color)
			ui.Box(c).Height(1).Width(10).Background(color)
		})
	})
	b.Label("全字匹配")
	b.Tooltip("全字匹配")
	b.OnClick(func() {
		a.findOpts.WholeWord = !a.findOpts.WholeWord
		a.runFind()
	})
}

func (a *App) findRegexToggle(c *ui.Context) {
	b := ui.ButtonBase(c).Size(18, 18).Radius(design.RadiusChip).Cursor(ui.CursorPointer).KeepFocus()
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
		ui.Text(c, ".*").Font(design.Mono).FontSize(9.5).TextColor(color)
	})
	b.Label("正则表达式")
	b.Tooltip("正则表达式")
	b.OnClick(func() {
		a.findOpts.Regex = !a.findOpts.Regex
		a.runFind()
	})
}

// findFilterToggle shows the include and exclude row, painted while that
// row is open or already narrowing the search.
func (a *App) findFilterToggle(c *ui.Context) {
	active := a.findFiltersOpen || a.findOpts.Include != "" || a.findOpts.Exclude != ""
	b := ui.ButtonBase(c).Size(18, 18).Radius(design.RadiusChip).Cursor(ui.CursorPointer).KeepFocus()
	if active {
		b.Background(design.AccentTint)
	} else {
		hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink3
		if active {
			color = design.AccentInk
		}
		ui.Icon(c, kit.Filter).FontSize(10.5).TextColor(color)
	})
	b.Label("包含与排除")
	b.Tooltip("包含与排除")
	b.OnClick(func() { a.findFiltersOpen = !a.findFiltersOpen })
}

// findFilters is the include and exclude row, under the fields it narrows.
func (a *App) findFilters(c *ui.Context) {
	ui.Column(c).Gap(4).Children(func() {
		a.filterField(c, "包含：*.go, src/**", &a.findOpts.Include)
		a.filterField(c, "排除：dist, *.min.js", &a.findOpts.Exclude)
	})
}

func (a *App) filterField(c *ui.Context, placeholder string, value *string) {
	f := ui.TextInputBase(c, value).FontSize(11).Height(24).PaddingX(7).
		Radius(design.RadiusControl).Background(design.Field).Border(1, design.Line).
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

// findReplaceField is the replacement, in a box aligned with the query: the
// text, and the button that rewrites it through the whole repository.
func (a *App) findReplaceField(c *ui.Context) {
	box := findBox(c)
	box.Children(func() {
		field := ui.TextInputBase(c, &a.findReplace).FontSize(12).Placeholder("替换").
			Grow(1).Height(22).TextColor(design.Text).PlaceholderColor(design.Ink3)
		// Only the row the chevron just unfolded takes the keyboard; a
		// panel that opens with the replacement already shown leaves it
		// in the query.
		if a.findFocus {
			field.AutoFocus()
			a.findFocus = false
		}
		field.OnTextKey(func(k ui.TextKey) bool {
			switch k.Key {
			case ui.KeyEnter:
				a.replaceAll()
				return true
			case ui.KeyEscape:
				a.findReplaceOpen = false
				return true
			}
			return false
		})
		btn := ui.ButtonBase(c).Size(18, 18).Radius(design.RadiusChip).Cursor(ui.CursorPointer).KeepFocus()
		hoverSurface(btn, ui.Transparent, design.Hover, design.Hover2)
		btn.Children(func() {
			ui.Icon(c, kit.ChevronsLeftRight).FontSize(12).TextColor(design.Ink2)
		})
		btn.Label("全部替换")
		btn.Tooltip("全部替换")
		btn.OnClick(a.replaceAll)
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
			ui.Image(c, kit.FileGlyph(group.path)).Size(14, 14).Shrink(0)
			ui.Text(c, group.path).Font(design.Mono).FontSize(10.6).
				FontWeight(500).TextColor(design.Text).SingleLine().Ellipsis("…").Grow(1)
			kit.Tag(c, fmt.Sprint(len(group.hits)), design.Ink3, design.Inset)
		})
		head.Tooltip(workspace.Rel(a.workdir(), group.path))
		head.OnClick(func() { a.findFolded[group.path] = !folded })
		head.PopoverMenu(func(m *ui.Menu) {
			if m.Item("打开文件").Chosen() {
				a.previewFileTab(a.absPath(group.path), group.hits[0].Line)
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
	row.OnClick(func() { a.previewFileTab(a.absPath(h.Path), h.Line) })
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
	root := a.workdir()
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
		a.update(func() {
			if root == a.workdir() {
				a.findBusy = true
			}
		})
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		out := workspace.Replace(ctx, root, q, replacement, opts)
		a.update(func() {
			if root != a.workdir() {
				return
			}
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
