package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const findLimit = 500

// A new query supersedes pending keystrokes and slow searches. A file
// notification, on the other hand, must not interrupt a query being typed.
func (a *App) cancelFind() {
	a.findSeq++
	if a.findRefresh != nil {
		a.findRefresh.Stop()
		a.findRefresh = nil
	}
	if a.findCancel != nil {
		a.findCancel()
		a.findCancel = nil
	}
}

func (a *App) queueFind() {
	a.cancelFind()
	seq := a.findSeq
	timer := time.AfterFunc(280*time.Millisecond, func() {
		a.post(func() {
			if seq == a.findSeq {
				a.runFind()
			}
		})
	})
	a.findCancel = func() { timer.Stop() }
}

// A save and its filesystem notification normally describe the same write.
// Coalesce them and leave the current list in place during the disk search.
func (a *App) queueFindRefresh() {
	if a.panel != PanelSearch || strings.TrimSpace(a.findQuery) == "" {
		return
	}
	if a.findRefresh != nil {
		a.findRefresh.Stop()
	}
	seq := a.findSeq
	a.findRefresh = time.AfterFunc(450*time.Millisecond, func() {
		a.post(func() {
			if a.panel != PanelSearch || seq != a.findSeq {
				return
			}
			if a.findBusy || a.findCancel != nil {
				// Don't starve a slow query with repeated workspace writes.
				a.queueFindRefresh()
				return
			}
			a.searchDisk(true)
		})
	})
}

func (a *App) runFind() { a.searchDisk(false) }

func (a *App) searchDisk(quiet bool) {
	a.cancelFind()
	q := strings.TrimSpace(a.findQuery)
	if q == "" {
		a.findRes = workspace.Result{}
		a.findBusy = false
		a.live.search.refresh()
		return
	}
	seq, root, opts := a.findSeq, a.workdir(), a.findOpts
	if !quiet {
		a.findBusy = true
		a.live.search.refresh()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	a.findCancel = cancel
	go func() {
		defer cancel()
		res := workspace.Search(ctx, root, q, opts, findLimit)
		a.post(func() {
			if seq != a.findSeq || root != a.workdir() {
				return
			}
			a.findCancel = nil
			if !quiet {
				a.findBusy = false
			}
			if quiet && res.Query == a.findRes.Query && res.Err == a.findRes.Err &&
				res.Truncated == a.findRes.Truncated && slices.Equal(res.Hits, a.findRes.Hits) {
				return
			}
			a.findRes = res
			a.live.search.refresh()
		})
	}()
}

// findBody is the search panel: the two fields and their options, the
// summary, and the hits grouped by file. A hit opens the file at its line.
func (a *App) findBody() {
	ui.Column().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Padding(8, 9), s.Gap(6)).Children(func() {
			a.findFields()
		})
		kit.SoftRule()
		a.live.search.show(a.findMatches)
	})
}

// findMatches keeps the disk result as a baseline. Edits only recheck open
// buffers, so removing the last hit and then undoing it restores the group
// at its original position. A new query or a closed panel drops the watch.
func (a *App) findMatches() {
	base := a.findRes
	shown := ui.NewSignal(&base)
	if base.Query != "" && base.Err == "" && a.panel == PanelSearch {
		a.watchFindBuffers(base, shown)
	}
	ui.DynamicOn(shown.Get, func(res *workspace.Result) {
		a.findSummary(res)
		a.findResults(res)
	})
}

type findBuffer struct {
	path string
	snap editor.Snapshot
}

func (a *App) findBuffer(t *Tab) findBuffer {
	if t == nil || !t.dirty() || !inside(a.workdir(), t.Path) {
		return findBuffer{}
	}
	return findBuffer{filepath.ToSlash(workspace.Rel(a.workdir(), t.Path)), t.Ed.Buffer.Snapshot()}
}

// Tab switches remount the panel. Fold the other tabs into the baseline
// once per mount, then recheck only the active editor after typing pauses.
func (a *App) watchFindBuffers(base workspace.Result, shown *ui.Signal[*workspace.Result]) {
	c := ui.Current()
	post, opts := c.Post, a.findOpts
	var others []findBuffer
	for i := range a.tabs {
		if i == a.tabIndex {
			continue
		}
		if edit := a.findBuffer(&a.tabs[i]); edit.path != "" {
			others = append(others, edit)
		}
	}
	first := true
	ui.Watch(func() uint64 {
		a.live.file.read()
		if t := a.activeTab(); t != nil && t.Kind == TabFile && t.Ed != nil {
			return t.Ed.Version()
		}
		return 0
	}, func(_, _ uint64) {
		initial := first
		first = false
		// Take the cheap snapshot now. A save can mark the buffer clean
		// during the debounce, before the worker reads its text.
		active := a.findBuffer(a.activeTab())
		if active.path == "" && len(others) == 0 {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		scan := func() {
			go searchBuffers(ctx, base, others, active, opts, func(background, res workspace.Result) {
				post(func() {
					if ctx.Err() != nil {
						return
					}
					base, others = background, nil
					if !slices.Equal(shown.Peek().Hits, res.Hits) || shown.Peek().Truncated != res.Truncated {
						shown.Set(&res)
					}
				})
			})
		}
		if initial {
			scan()
		} else {
			ui.OnCleanup(c.After(180*time.Millisecond, scan))
		}
	})
}

func searchBuffers(ctx context.Context, base workspace.Result, others []findBuffer, active findBuffer, opts workspace.SearchOptions, done func(workspace.Result, workspace.Result)) {
	for _, e := range others {
		if ctx.Err() != nil {
			return
		}
		base = base.WithBuffer(e.path, e.snap.String(), opts, findLimit)
	}
	res := base
	if active.path != "" {
		res = base.WithBuffer(active.path, active.snap.String(), opts, findLimit)
	}
	if ctx.Err() == nil {
		done(base, res)
	}
}

// findFields is the query, the replacement beneath it while that is shown,
// and the include / exclude row: the chevron at their left folds the
// replacement away, as the search in an editor does.
func (a *App) findFields() {
	ui.Row().Style(s.Gap(2), s.Align(s.Start)).Children(func() {
		a.live.searchFields.show(a.findReplaceToggle)
		ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
			a.findSearchField()
			ui.Show(func() bool {
				a.live.searchFields.read()
				return a.findReplaceOpen
			}, a.findReplaceField)
			ui.Show(func() bool {
				a.live.searchFields.read()
				return a.findOpts.Include != "" || a.findOpts.Exclude != "" || a.findFiltersOpen
			}, a.findFilters)
		})
	})
}

// findReplaceToggle is the chevron beside the fields: it points right while
// the replacement is folded away, and down while it is shown.
func (a *App) findReplaceToggle() {
	tip := "替换"
	if a.findReplaceOpen {
		tip = "收起替换"
	}
	b := ui.ButtonBase().Style(s.Width(15), s.Height(26), s.Radius(design.RadiusChip), s.Cursor(s.CursorPointer)).KeepFocus()
	hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ic := ui.Icon(kit.ChevronRight).Style(s.FontSize(12), s.TextColor(design.Ink3))
		if a.findReplaceOpen {
			ic.Style(s.Rotate(90))
		}
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(a.toggleFindReplace)
}

func (a *App) toggleFindReplace() {
	a.findReplaceOpen = !a.findReplaceOpen
	a.findFocus = a.findReplaceOpen
	a.live.searchFields.refresh()
}

func (a *App) toggleFindFilters() {
	a.findFiltersOpen = !a.findFiltersOpen
	a.live.searchFields.refresh()
}

func filledInput(e ui.Element) ui.Element {
	return e.Style(s.Radius(design.RadiusControl), s.Background(design.Field))
}

func findBox() ui.Element {
	return filledInput(ui.Row().Style(s.Height(26), s.Padding(0, 6, 0, 6), s.Gap(1), s.Align(s.Center))).Style(s.BorderWidth(1), s.BorderColor(design.Line))
}

// findSearchField is the query: the input, the toggles that say how it
// matches and the filter button, all inside the one box.
func (a *App) findSearchField() {
	box := findBox()
	box.Children(func() {
		opening := a.inputs[&a.findQuery] == nil
		query := a.inputSignal(&a.findQuery)
		field := ui.TextInputBase(query).Placeholder("搜索")
		field.Style(s.FontSize(12), s.Grow(1), s.Height(22), s.TextColor(design.Text), s.PlaceholderColor(design.Ink3))
		// A later refresh preserves whichever field the user moved to.
		if opening && !a.findFocus && a.focusCode == "" && !a.focusComposer {
			field.AutoFocus()
		}
		field.OnChange(func() {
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
		ui.Show(func() bool { return query.Get() != "" }, func() {
			kit.IconButtonSized(kit.X, 18, 14, design.Ink3, "清空", func() {
				query.Set("")
				a.clearFind()
			}).Label("清空")
		})
		a.live.searchFields.show(func() {
			a.findToggle(kit.CaseSensitive, "区分大小写", &a.findOpts.CaseSensitive)
			a.findToggle(kit.WholeWord, "全字匹配", &a.findOpts.WholeWord)
			a.findToggle(kit.Regex, "正则表达式", &a.findOpts.Regex)
			a.findFilterToggle()
		})
	})
}

// clearFind empties the field and forgets the results, including a search
// that is still in flight: without that, its reply is dropped by the
// generation check and the panel spins forever.
func (a *App) clearFind() {
	a.cancelFind()
	a.findQuery = ""
	a.findRes = workspace.Result{}
	a.findBusy = false
	a.live.search.refresh()
}

// findToggle is one of the letter toggles that change how the query
// matches: its glyph takes the accent while it is on.
func (a *App) findToggle(ic *ui.SVG, tip string, on *bool) {
	b := ui.ButtonBase().Style(s.Width(18), s.Height(18), s.Radius(design.RadiusChip), s.Cursor(s.CursorPointer)).KeepFocus()
	if *on {
		b.Style(s.Background(design.AccentTint))
	} else {
		hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink3
		if *on {
			color = design.AccentInk
		}
		glyph := ui.Icon(ic).Style(s.FontSize(14), s.TextColor(color))
		if ic == kit.CaseSensitive || ic == kit.WholeWord {
			glyph.Style(s.FontSize(16))
		}
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(a.live.searchFields.action(func() {
		*on = !*on
		a.runFind()
	}))
}

// findFilterToggle shows the include and exclude row, painted while that
// row is open or already narrowing the search.
func (a *App) findFilterToggle() {
	active := a.findFiltersOpen || a.findOpts.Include != "" || a.findOpts.Exclude != ""
	b := ui.ButtonBase().Style(s.Width(18), s.Height(18), s.Radius(design.RadiusChip), s.Cursor(s.CursorPointer)).KeepFocus()
	if active {
		b.Style(s.Background(design.AccentTint))
	} else {
		hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
	}
	b.Children(func() {
		color := design.Ink3
		if active {
			color = design.AccentInk
		}
		ui.Icon(kit.Filter).Style(s.FontSize(14), s.TextColor(color))
	})
	b.Label("包含与排除")
	b.Tooltip("包含与排除")
	b.OnClick(a.toggleFindFilters)
}

// findFilters is the include and exclude row, under the fields it narrows.
func (a *App) findFilters() {
	ui.Column().Style(s.Gap(4)).Children(func() {
		a.filterField("包含：*.go, src/**", &a.findOpts.Include)
		a.filterField("排除：dist, *.min.js", &a.findOpts.Exclude)
	})
}

func (a *App) filterField(placeholder string, value *string) {
	f := ui.TextInputBase(a.inputSignal(value)).
		Placeholder(placeholder)
	f.Style(s.FontSize(11), s.Height(24), s.Padding(0, 7, 0, 7), s.Radius(design.RadiusControl), s.Background(design.Field), s.BorderWidth(1), s.BorderColor(design.Line), s.PlaceholderColor(design.Ink3), s.TextColor(design.Text))
	f.OnChange(func() {
		a.queueFind()
	})
	f.OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEnter {
			*value = k.Text()
			a.runFind()
			return true
		}
		return false
	})
}

// findReplaceField is the replacement, in a box aligned with the query: the
// text, and the button that rewrites it through the whole repository.
func (a *App) findReplaceField() {
	box := findBox()
	box.Children(func() {
		field := ui.TextInputBase(a.inputSignal(&a.findReplace)).Placeholder("替换")
		field.Style(s.FontSize(12), s.Grow(1), s.Height(22), s.TextColor(design.Text), s.PlaceholderColor(design.Ink3))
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
				a.toggleFindReplace()
				return true
			}
			return false
		})
		btn := ui.ButtonBase().Style(s.Width(18), s.Height(18), s.Radius(design.RadiusChip), s.Cursor(s.CursorPointer)).KeepFocus()
		hoverSurface(btn, s.Transparent, design.Hover, design.Hover2)
		btn.Children(func() {
			ui.Icon(kit.ChevronsLeftRight).Style(s.FontSize(12), s.TextColor(design.Ink2))
		})
		btn.Label("全部替换")
		btn.Tooltip("全部替换")
		btn.OnClick(a.replaceAll)
		btn.Disabled(func() bool { a.live.search.read(); return strings.TrimSpace(a.findQuery) == "" || a.findBusy })
	})
}

func (a *App) findSummary(res *workspace.Result) {
	ui.Row().Style(s.Height(28), s.Padding(0, 11, 0, 11), s.Gap(6), s.Align(s.Center)).Children(func() {

		switch {
		case a.findBusy:
			ui.Spinner().Style(s.FontSize(10), s.TextColor(design.Faint))
			ui.Text("正在搜索…").Style(s.FontSize(10.5), s.TextColor(design.Muted))
		case res.Err != "":
			ui.Icon(kit.Alert).Style(s.FontSize(11), s.TextColor(design.Red))
			ui.Text(res.Err).Style(s.FontSize(10.5), s.TextColor(design.RedInk), s.SingleLine(true), s.Grow(1))
		case res.Query != "":
			text := fmt.Sprintf("%d 个结果 · %d 个文件", len(res.Hits), res.Files)
			if res.Truncated {
				text += " · 已截断"
			}
			ui.Text(text).Style(s.FontSize(10.5), s.TextColor(design.Muted), s.Grow(1))
			ui.Textf("%dms", res.Took.Milliseconds()).
				Style(s.Font(design.Mono), s.FontSize(10), s.TextColor(design.Faint))
		default:
			ui.Text("边输入边搜索这个仓库").Style(s.FontSize(11), s.TextColor(design.Faint))
		}
	})
}

// findRow is one line of the results: a file's head, then its hits.
type findRow struct {
	path string
	line int // a head's first hit, where opening the file lands
	hits int // a head's hits, as the tag says
	hit  workspace.Hit
	head bool
}

// findRowList lays the hits out by file, heads first, leaving a folded
// file's hits out. The rows are the list's, reused every frame: a search
// can bring hundreds of hits, and the list builds only those on screen.
func (a *App) findRowList(res *workspace.Result) []findRow {
	rows := a.findRows[:0]
	head, last := -1, ""
	for _, hit := range res.Hits {
		if hit.Path != last {
			head = len(rows)
			rows = append(rows, findRow{path: hit.Path, line: hit.Line, head: true})
			last = hit.Path
		}
		rows[head].hits++
		if a.findFolded[hit.Path] {
			continue
		}
		rows = append(rows, findRow{hit: hit})
	}
	a.findRows = rows
	return rows
}

// findResults draws the hits grouped by file, collapsible by a file's head,
// as one virtual list: a search that brings hundreds of hits keeps the
// frame the size of the panel rather than of the results.
func (a *App) findResults(res *workspace.Result) {
	if len(res.Hits) == 0 {
		a.findRows = nil
		if res.Query != "" && !a.findBusy {
			ui.Column().Style(s.Padding(16, 12), s.Gap(4)).Children(func() {
				ui.Text("没有匹配的内容").Style(s.FontSize(11.5), s.TextColor(design.Muted))
				ui.Text("试试更短的关键词，或者关掉大小写、全字匹配。").Style(s.FontSize(10.5), s.TextColor(design.Faint))
			})
		}
		return
	}
	rows := a.findRowList(res)
	key := func(row findRow) string {
		if row.head {
			return "file:" + row.path
		}
		return "hit:" + row.hit.Path + ":" + strconv.Itoa(row.hit.Line)
	}
	list := ui.List(rows, key, func(row findRow, _ ui.ListRow) {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {

			if row.head {
				a.findGroupHead(row)
				return
			}
			a.findHit(row.hit)
		})
	}).Style(s.Grow(1), s.Width(s.Fill), s.Padding(2, 4, 8, 4))
	list.ScrollbarStyle(design.PaneScrollbar)
	trackPanelList(&a.findList, list)
}

// findGroupHead is one file's row: the fold, its icon and path, and how many
// hits it holds.
func (a *App) findGroupHead(row findRow) {
	path := row.path
	folded := a.findFolded[path]
	head := ui.ButtonBase().Style(s.Height(26), s.Width(s.Fill), s.Radius(design.RadiusChip), s.Padding(0, 5), s.Gap(5), s.Cursor(s.CursorPointer), s.Align(s.Center))
	hoverSurface(head, s.Transparent, design.Hover, design.Hover2)
	head.Children(func() {
		chev := ui.Icon(kit.ChevronRight).Style(s.FontSize(9.5), s.TextColor(design.Faint))
		if !folded {
			chev.Style(s.Rotate(90))
		}
		ui.Image(kit.FileGlyph(path)).Style(s.Width(14), s.Height(14), s.NoShrink(true))
		ui.Text(path).Style(s.Font(design.Mono), s.FontSize(10.6), s.FontWeight(500), s.TextColor(design.Text), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1))
		kit.Tag(fmt.Sprint(row.hits), design.Ink3, design.Inset)
	})
	head.Tooltip(workspace.Rel(a.workdir(), path))
	head.OnClick(a.live.search.action(func() { a.findFolded[path] = !folded }))
	head.PopoverMenu(func(m *ui.Menu) {
		m.Item("打开文件").OnClick(a.action(func() {
			a.previewFileTab(a.absPath(path), row.line)
		}))
		m.Item("加入输入框").OnClick(a.action(func() {
			a.mention(a.absPath(path))
		}))
		m.Item("复制路径").OnClick(func() { a.copyToClipboard(workspace.Rel(a.workdir(), a.absPath(path)), "已复制路径") })
	})
}

func (a *App) findHit(h workspace.Hit) {
	row := ui.ButtonBase().Style(s.Height(24), s.Width(s.Fill), s.Radius(design.RadiusControl), s.Padding(0, 7, 0, 9), s.Gap(8), s.Cursor(s.CursorPointer), s.Align(s.Center))
	hoverSurface(row, s.Transparent, design.Hover, design.Hover2)
	text := strings.TrimRight(h.Text, " \t")
	text = strings.ReplaceAll(text, "\t", "  ")
	if len([]rune(text)) > 160 {
		text = string([]rune(text)[:160]) + "…"
	}
	row.Children(func() {
		ui.Textf("%d", h.Line).Style(s.Font(design.Mono), s.FontSize(10), s.TextColor(design.Ink3), s.Width(26), s.TextAlign(s.End))
		a.hitLine(text)
	})
	row.Label(fmt.Sprintf("%s:%d", h.Path, h.Line))
	row.Tooltip(fmt.Sprintf("%s:%d", h.Path, h.Line))
	row.OnClick(a.action(func() { a.previewFileTab(a.absPath(h.Path), h.Line) }))
}

// hitLine prints the matching line with its match tinted, so a row of
// results says why it is there. The word comes from the result, not from
// the field, so a row still highlights while the next query is typed.
func (a *App) hitLine(text string) {
	trimmed := strings.TrimLeft(text, " ")
	indent := len(text) - len(trimmed)
	low := strings.ToLower(trimmed)
	needle := strings.ToLower(strings.TrimSpace(a.findRes.Query))
	i := -1
	if needle != "" && !a.findOpts.Regex {
		i = strings.Index(low, needle)
	}
	if i < 0 || a.findOpts.Regex {
		ui.Text(strings.TrimSpace(text)).Style(s.Font(design.Mono), s.FontSize(10.5), s.TextColor(design.Muted), s.NoWrap(true), s.Grow(1))
		return
	}
	pre := trimmed[:i]
	match := trimmed[i : i+len(needle)]
	post := trimmed[i+len(needle):]
	if indent > 0 {
		pre = strings.Repeat(" ", indent) + pre
	}
	ui.Row().Style(s.Gap(0), s.Grow(1)).Children(func() {
		if pre != "" {
			ui.Text(pre).Style(s.Font(design.Mono), s.FontSize(10.5), s.TextColor(design.Muted), s.NoWrap(true))
		}
		ui.Text(match).Style(s.Font(design.Mono), s.FontSize(10.5), s.TextColor(design.AccentInk), s.Background(design.AccentTint), s.NoWrap(true))
		if post != "" {
			ui.Text(post).Style(s.Font(design.Mono), s.FontSize(10.5), s.TextColor(design.Muted), s.NoWrap(true))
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
