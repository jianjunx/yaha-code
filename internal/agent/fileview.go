package agent

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// Big enough for code and prose, small enough that the viewer stays instant.
// The editor lays out only the lines in view, so the line count of a file
// is its own business.
const (
	maxTextFile  = 4 << 20
	maxImageFile = 16 << 20
)

// codeFont is the monospaced face of sources and diffs: JetBrains Mono at
// the size the transcript uses for code.
func codeFont() editor.Font {
	return editor.Font{Family: design.Mono, Size: 11.6}
}

// codeLineHeight is the editor's line height as a multiple of its size.
const codeLineHeight = 1.68

// codeState is a file's source in the editor: editable, with the language
// of its name, scrolled to the line a hit pointed at. The buffer's version
// is the saved one — opening a file is not an edit; the first keystroke
// makes the tab dirty (see Tab.dirty).
func (a *App) codeState(path string, line int, wrap bool, body string) *editor.State {
	st := &editor.State{
		Buffer:      editor.NewBuffer(body),
		LineNumbers: editor.LineNumbersOn,
		SoftWrap:    wrap,
		Font:        codeFont(),
		LineHeight:  codeLineHeight,
		NoAutoClose: true,
	}
	if l := editor.LanguageFor(path); l != nil {
		st.Buffer.SetLanguage(l)
	}
	if line > 0 {
		st.ScrollTo(max(line-4, 0))
	}
	return st
}

// revealLine scrolls a file's editor to the line the tab was opened for.
func (a *App) revealLine(t *Tab) {
	if t.Ed == nil || t.Line <= 0 {
		return
	}
	t.Ed.ScrollTo(max(t.Line-4, 0))
	t.Ed.LineBackgrounds = []editor.LineBackground{
		{First: t.Line - 1, Last: t.Line - 1, Color: design.AccentTint},
	}
}

// prepCode styles a file's editor for the frame: the colors of the mode
// and the tab's wrap, and the line it was opened for.
func (a *App) prepCode(t *Tab) {
	if t.Ed == nil {
		return
	}
	t.Ed.Theme = a.codeTheme()
	t.Ed.SoftWrap = t.Wrap
	if t.Line > 0 {
		want := design.AccentTint
		if len(t.Ed.LineBackgrounds) == 0 || t.Ed.LineBackgrounds[0].Color != want {
			t.Ed.LineBackgrounds = []editor.LineBackground{
				{First: t.Line - 1, Last: t.Line - 1, Color: want},
			}
		}
	}
}

// codeTheme colors the editor and the diffs, rebuilt when the appearance
// changes: the app's palette, with the editor's GitHub colors for tokens.
func (a *App) codeTheme() *editor.Theme {
	if a.codeColors == nil || a.codeColorsDark != design.DarkMode() {
		t := editor.DefaultTheme(design.Theme())
		t.Background = design.Surface
		t.Text = design.Ink
		t.LineNumber = design.Faint
		t.ActiveLineNumber = design.Ink2
		t.ActiveLine = design.Inset
		t.WrapGuide = design.LineSoft
		t.IndentGuide = design.Line
		t.ActiveIndentGuide = design.LineStrong
		t.Added, t.Deleted, t.Modified = design.Green, design.Red, design.Info
		a.codeColors, a.codeColorsDark = t, design.DarkMode()
	}
	return a.codeColors
}

// Each request belongs to one opening of a file. A newer hint, a reopened
// tab or an edit (even if subsequently saved) invalidates a pending read.
type fileRead struct {
	key   string
	saved uint64
}

func (a *App) finishFileRead(r *fileRead, msg string, ed *editor.State, img ui.ImageSource, body string) {
	t := a.tabByKey(r.key)
	if t == nil || t.fileRead != r || t.dirty() || t.saved != r.saved {
		return
	}
	t.fileRead = nil
	t.Loading, t.Err = false, msg
	if ed == nil && msg == "" {
		return
	} // unchanged
	if ed != nil && t.Ed != nil {
		first, _ := t.Ed.VisibleLines()
		ed.ScrollTo(first)
	}
	t.Ed, t.Image, t.Body = ed, img, body
	if ed != nil {
		t.saved = ed.Buffer.Version()
		a.revealLine(t)
	}
	if t == a.activeTab() {
		a.live.file.refresh()
	}
	a.live.tabs.refresh()
}

func (a *App) loadFile(t *Tab) {
	if t.dirty() {
		return
	}
	path, line, wrap := t.Path, t.Line, t.Wrap
	r := &fileRead{key: t.key(), saved: t.saved}
	t.fileRead = r
	var previous editor.Snapshot
	compare := t.Ed != nil && t.Ed.Buffer != nil && !t.Loading && t.Err == ""
	if compare {
		previous = t.Ed.Buffer.Snapshot()
	}
	go func() {
		finish := func(msg string, ed *editor.State, img ui.ImageSource, body string) {
			a.post(func() { a.finishFileRead(r, msg, ed, img, body) })
		}
		info, err := os.Stat(path)
		if err != nil {
			finish(err.Error(), nil, nil, "")
			return
		}
		if !info.Mode().IsRegular() {
			finish("不是普通文件", nil, nil, "")
			return
		}
		limit := int64(maxTextFile)
		if isPicturePath(path) {
			limit = maxImageFile
		}
		if info.Size() > limit {
			finish("文件太大，没在标签里打开", nil, nil, "")
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			finish(err.Error(), nil, nil, "")
			return
		}
		if compare && previous.String() == string(data) {
			finish("", nil, nil, "")
			return
		}
		var img ui.ImageSource
		if isPicturePath(path) {
			if decoded, derr := ui.DecodeImage(data); derr == nil {
				img = decoded
			}
		}
		if img == nil && bytes.IndexByte(data, 0) >= 0 {
			finish("二进制文件，没有可显示的内容", nil, nil, "")
			return
		}
		body := string(data)
		ed := a.codeState(path, line, wrap, body)
		if !isMarkdownPath(path) {
			body = ""
		}
		finish("", ed, img, body)
	}()
}

// loadDiff reads a changed file's patch and both sides of it for its tab.
func (a *App) loadDiff(t *Tab) {
	key, path, staged := t.key(), t.Path, t.Staged
	st := a.git
	untracked := false
	if ch, ok := a.gitMarks[filepath.Join(st.Root, path)]; ok {
		untracked = ch.Untracked
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		text, err := workspace.Diff(ctx, st, path, staged, untracked)
		var old, nw string
		if err == nil {
			// The whole file, so the diff shows the change in place rather
			// than its hunks alone; a patch that does not rebuild the file
			// falls back to the hunks.
			old, nw, _ = workspace.Sides(ctx, st, path, staged, untracked)
		}
		diffs, files := diffStates(text, old, nw)
		a.post(func() {
			i := a.tabAt(key)
			if i < 0 {
				return
			}
			if i == a.tabIndex {
				defer a.live.file.refresh()
			}
			a.tabs[i].Loading = false
			if err != nil {
				a.tabs[i].Err = err.Error()
				return
			}
			a.tabs[i].Diffs, a.tabs[i].Files = diffs, files
		})
	}()
}

// loadCommit reads one commit's patch.
func (a *App) loadCommit(t *Tab) {
	key, sha := t.key(), t.SHA
	root := a.git.Root
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		text, err := workspace.Show(ctx, root, sha)
		diffs, files := diffStates(text, "", "")
		a.post(func() {
			i := a.tabAt(key)
			if i < 0 {
				return
			}
			if i == a.tabIndex {
				defer a.live.file.refresh()
			}
			a.tabs[i].Loading = false
			if err != nil {
				a.tabs[i].Err = shortErr(err.Error())
				return
			}
			a.tabs[i].Body = text
			a.tabs[i].Diffs, a.tabs[i].Files = diffs, files
		})
	}()
}

func newDiffState() *editor.DiffState {
	return &editor.DiffState{
		Layout:     editor.DiffUnified,
		Font:       codeFont(),
		LineHeight: codeLineHeight,
		Wrap:       true,
		// Unchanged runs collapse into a bar that shows how many lines
		// they hide and opens on a click, so a one-line change in a
		// 2000-line file still reads as one line.
		RenderSeparator: diffSeparator,
		RenderFindBar:   styledFindBar,
	}
}

// diffStates turns a patch into one viewer per file. The sides, when the
// patch is of one file and both of them are known, give the file whole;
// otherwise each viewer shows the hunks themselves.
func diffStates(patch, old, nw string) ([]*editor.DiffState, []editor.FilePatch) {
	files, err := editor.ParsePatch(patch)
	if err != nil || len(files) == 0 {
		return nil, nil
	}
	diffs := make([]*editor.DiffState, 0, len(files))
	for _, p := range files {
		d := newDiffState()
		whole := len(files) == 1 && !p.Binary
		if whole {
			if err := d.SetPatchFiles(p, old, nw); err != nil {
				d.SetPatch(p)
			}
		} else {
			d.SetPatch(p)
		}
		diffs = append(diffs, d)
	}
	return diffs, files
}

// diffSeparator is the bar between changes in my-codex's own look: an
// inset pill that shows the lines it hides and shows them all, or the
// header of a patch's hunk.
func diffSeparator(sep ui.Element, s *editor.DiffSeparator) {
	sep.Style(style.Padding(3, 4)).Children(func() {
		bar := ui.Row().Style(style.Grow(1), style.Height(24), style.Align(style.Center), style.Gap(6), style.Padding(0, 9), style.Radius(design.RadiusChip), style.Background(design.Inset))
		if s.Lines == 0 {
			bar.Style(style.Background(design.AccentTint)).Children(func() {
				ui.Text(s.Header).Style(style.Font(design.Mono), style.FontSize(10.2), style.TextColor(design.AccentInk), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
			})
			return
		}
		bar.Style(style.Cursor(style.CursorPointer))
		bar.Style(style.Hover(style.Background(design.Hover)))
		bar.Children(func() {
			ui.Textf("%d 行未修改", s.Lines).Style(style.FontSize(10.5), style.TextColor(design.Ink3), style.Grow(1))
			ui.Icon(kit.ChevronDown).Style(style.FontSize(11), style.TextColor(design.Ink3))
		})
		bar.OnClick(func() {
			s.ExpandAll()
		})
	})
}

// styledFindBar is the editor's find bar on a card of the app's: our
// surface, radius and hairline rather than the plain bar.
func styledFindBar(bar ui.Element, f *editor.FindBar) {
	editor.DefaultFindBar(bar, f)
	design.Popover(bar)
}

// fileView is a file in the page: a path bar, then the source in the code
// editor, a Markdown preview, or a picture.
func (a *App) fileView(t *Tab) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(design.Surface)).Children(func() {
		a.fileBar(t)
		kit.Hairline()

		switch {
		case t.Loading:
			a.busy("正在打开…")
		case t.Err != "":
			ui.Row().Style(style.Gap(7), style.Padding(16, 14), style.Align(style.Center)).Children(func() {
				ui.Icon(kit.Alert).Style(style.FontSize(12.5), style.TextColor(design.Red))
				ui.Text(t.Err).Style(style.FontSize(11.8), style.TextColor(design.RedInk), style.MaxLines(4), style.Grow(1))
			})
		case t.Image != nil:
			ui.ScrollView().Style(style.Grow(1)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(24, 20), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Image(func() ui.ImageSource { return t.Image }).Style(style.MaxWidth(880), style.MaxHeight(620))
					ui.Text(filepath.Base(t.Path)).Style(style.FontSize(10.5), style.TextColor(design.Faint))
				})
			})
		case t.Preview && isMarkdownPath(t.Path):
			ui.ScrollView().Style(style.Grow(1)).TrackScroll(a.previewScroll(t.Path)).Children(func() {
				ui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(760), style.AlignSelf(style.Center), style.Padding(22, 20, 40, 20)).Children(func() {
					markdown.View(a.mdBody(t), a.docMarkdown())
				})
			})
		case t.Ed != nil:
			a.prepCode(t)
			ed := t.Ed
			restore := ed.Focused()
			view := editor.View(ed).Style(style.Grow(1))
			ui.Watch(ed.Version, func(_, _ uint64) {
				a.autoSaveTick()
				// Editing a temporary tab pins it in the strip.
				if t.Temp && t.dirty() {
					t.Temp = false
					a.live.tabs.refresh()
				}
			})

			// The editor takes the keyboard when its file comes on screen,
			// as VSCode does: ⌘A, ⌘F and the rest of its bindings work
			// without a click first. The request is consumed once, so a
			// click into the terminal afterwards keeps the focus there.
			if restore || a.focusCode == t.key() {
				a.focusCode = ""
				view.Focus()
			}
			ui.Watch(view.Focused, func(_, _ bool) { a.autoSaveTick() })
		default:
			a.busy("没有可显示的内容")
		}
	})
}

// previewScroll is the scroll state of a Markdown preview, kept while the
// tab is open.
func (a *App) previewScroll(path string) *ui.ScrollState {
	if a.fileScroll[path] == nil {
		a.fileScroll[path] = ui.NewScrollState()
	}
	return a.fileScroll[path]
}

// busy is a line of muted text with a spinner, for a tab that is loading.
func (a *App) busy(msg string) {
	ui.Row().Style(style.Gap(7), style.Padding(16, 14), style.Align(style.Center)).Children(func() {
		ui.Spinner().Style(style.FontSize(11), style.TextColor(design.Faint))
		ui.Text(msg).Style(style.FontSize(11.5), style.TextColor(design.Muted))
	})
}

// fileBar is the file's path and its actions.
func (a *App) fileBar(t *Tab) {
	rel := a.fileRel(t.Path)
	name := filepath.Base(rel)
	dir := filepath.Dir(rel)
	ui.Row().Style(style.Height(36), style.Padding(0, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
		ui.Image(kit.FileGlyph(name)).Style(style.Width(15), style.Height(15), style.NoShrink(true))
		if dir != "." && dir != "" {
			ui.Text(dir+"/").Style(style.Font(design.Mono), style.FontSize(10.5), style.TextColor(design.Faint), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
		}
		ui.Text(name).Style(style.Font(design.Mono), style.FontSize(11.8), style.FontWeight(500), style.TextColor(design.Ink), style.SingleLine(true))
		if t.Line > 0 {
			ui.Textf(":%d", t.Line).Style(style.Font(design.Mono), style.FontSize(10.5), style.TextColor(design.AccentInk))
		}
		unsaved := func() bool {
			a.live.tabs.read()
			return t.unsaved()
		}
		ui.Show(unsaved, func() { kit.StatusDot(design.Info, false) })
		if t.Preview && isMarkdownPath(t.Path) {
			kit.Tag("预览", design.AccentInk, design.AccentTint)
		}
		ui.Spacer().Style(style.Grow(1))
		ui.Show(unsaved, func() {
			kit.IconButtonSized(kit.Save, 24, 14, design.Ink3, shortcutLabel("保存  ⌘S"), func() {
				a.saveFile(t.key(), nil)
			})
		})
		b := kit.IconButtonSized(kit.WrapText, 24, 14, design.Ink3, "自动折行", a.live.file.action(func() {
			t.Wrap = !t.Wrap
		})).Label("自动折行").KeepFocus()
		if t.Wrap {
			b.Style(style.Background(design.Field))
		}
		if isMarkdownPath(t.Path) {
			b := kit.IconButtonSized(kit.Book, 24, 14, design.Ink3, "预览 Markdown", a.live.file.action(func() {
				t.Preview = !t.Preview
			})).Label("预览 Markdown")
			if t.Preview {
				b.Style(style.Background(design.Field))
			}
		}
		kit.IconButtonSized(kit.Copy, 24, 14, design.Ink3, "复制路径", func() {
			a.copyToClipboard(t.Path, "已复制路径")
		}).KeepFocus()
		kit.IconButtonSized(kit.FolderOpen, 24, 14, design.Ink3, revealFileLabel(), func() {
			a.revealFile(t.Path)
		})
		kit.IconButtonSized(kit.ArrowUpRight, 24, 18, design.Ink3, "在默认程序中打开", func() {
			a.openPath(t.Path)
		})
	})
}

// diffTab is a changed file's diff, opened from the source control panel:
// the whole file with its changes, or their hunks when the file is too
// big to read whole.
func (a *App) diffTab(t *Tab) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(design.Surface)).Children(func() {
		a.diffBar(t)
		kit.Hairline()

		switch {
		case t.Loading:
			a.busy("正在读取改动…")
		case t.Err != "":
			ui.Text(t.Err).Style(style.FontSize(11), style.TextColor(design.RedInk), style.Padding(14, 12), style.MaxLines(6))
		case len(t.Diffs) == 0:
			ui.Text("这个文件没有可显示的改动").Style(style.FontSize(11.5), style.TextColor(design.Muted), style.Padding(14, 12))
		default:
			if len(t.Files) > 0 && t.Files[0].Binary {
				ui.Text("二进制文件，改动没法显示").Style(style.FontSize(11.5), style.TextColor(design.Muted), style.Padding(14, 12))
				return
			}
			d := t.Diffs[0]
			a.prepDiff(t, d)
			editor.DiffView(d).Style(style.Grow(1))
		}
	})
}

// prepDiff styles a diff for the frame: the mode's colors and the tab's
// layout.
func (a *App) prepDiff(t *Tab, d *editor.DiffState) {
	d.Theme = a.codeTheme()
	d.Wrap = t.Wrap
	if t.Split {
		d.Layout = editor.DiffSplit
	} else {
		d.Layout = editor.DiffUnified
	}
}

func (a *App) diffBar(t *Tab) {
	name := filepath.Base(t.Path)
	dir := filepath.Dir(t.Path)
	ui.Row().Style(style.Height(36), style.Padding(0, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
		ui.Icon(kit.GitCompare).Style(style.FontSize(12.5), style.TextColor(design.Ink3))
		if dir != "." && dir != "" {
			ui.Text(dir+"/").Style(style.Font(design.Mono), style.FontSize(10.5), style.TextColor(design.Faint), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
		}
		ui.Text(name).Style(style.Font(design.Mono), style.FontSize(11.8), style.FontWeight(500), style.TextColor(design.Ink), style.SingleLine(true))
		if t.Kind == TabTurnDiff {
			kit.StatusTag("本轮修改", "")
		} else if t.Staged {
			kit.StatusTag("已暂存", "green")
		} else {
			kit.StatusTag("未暂存", "")
		}
		ui.Spacer().Style(style.Grow(1))
		b := kit.IconButtonSized(kit.WrapText, 24, 14, design.Ink3, "自动折行", a.live.file.action(func() {
			t.Wrap = !t.Wrap
		})).Label("自动折行").KeepFocus()
		if t.Wrap {
			b.Style(style.Background(design.Field))
		}
		s := kit.IconButtonSized(kit.Columns, 24, 14, design.Ink3, "并排对比", a.live.file.action(func() {
			t.Split = !t.Split
		})).Label("并排对比").KeepFocus()
		if t.Split {
			s.Style(style.Background(design.Field))
		}
		if t.Kind == TabTurnDiff {
			return
		}
		label := "暂存"
		if t.Staged {
			label = "取消暂存"
		}
		btn := ui.ButtonBase().Style(style.Height(22), style.Padding(0, 8, 0, 8), style.Radius(design.RadiusChip), style.Cursor(style.CursorPointer), style.Background(design.Inset), style.BorderWidth(1), style.BorderColor(design.Line))
		hoverSurface(btn, design.Inset, design.Hover, design.Hover2)
		btn.Children(func() {
			ui.Text(label).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(design.Ink2))
		})
		btn.Label(label)
		btn.Disabled(t.Loading)
		btn.OnClick(a.action(func() { a.toggleTabStage(t.key()) }))
		kit.IconButtonSized(kit.FileCode, 24, 14, design.Ink3, "打开文件", a.action(func() {
			a.openFileTab(a.tabPath(t), 0)
		}))
	})
}

// toggleTabStage flips a diff between the index and the working tree. It
// works from the tab's key rather than its address: the strip is a slice,
// and appending to it while stage runs would move every tab.
func (a *App) toggleTabStage(key string) {
	st := a.git
	i := a.tabAt(key)
	if !st.Repo || i < 0 || a.tabs[i].Loading {
		return
	}
	path, staged := a.tabs[i].Path, a.tabs[i].Staged
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := workspace.Stage(ctx, st, path, !staged); err != nil {
			a.update(func() { a.setNotice("操作失败：" + shortErr(err.Error())) })
			return
		}
		a.update(func() {
			j := a.tabAt(key)
			if j < 0 {
				return
			}
			// The other side of this file may already be open; show that
			// one instead of leaving two tabs under the same key.
			flipped := Tab{Kind: TabDiff, Path: path, Staged: !staged}.key()
			if other := a.tabAt(flipped); other >= 0 {
				a.closeTab(j)
				if k := a.tabAt(flipped); k >= 0 {
					a.activateTab(k)
				}
				a.refreshGit()
				return
			}
			t := &a.tabs[j]
			t.Staged = !staged
			t.Loading = true
			t.Body = ""
			t.Err = ""
			t.Diffs, t.Files = nil, nil
			a.loadDiff(t)
			a.refreshGit()
		})
	}()
}

// commitTab is one commit: its header, then each file it changed with its
// hunks.
func (a *App) commitTab(t *Tab) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(design.Surface)).Children(func() {
		ui.Row().Style(style.Height(36), style.Padding(0, 10), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Icon(kit.GitCommit).Style(style.FontSize(13), style.TextColor(design.Ink3))
			kit.Tag(shortSHA(t.SHA), design.Ink3, design.Inset)
			ui.Text(t.Title).Style(style.FontSize(12.2), style.FontWeight(500), style.TextColor(design.Ink), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1))
			ui.Text(t.Body).Style(style.FontSize(10.5), style.TextColor(design.Faint), style.SingleLine(true), style.Shrink(1))
		})
		kit.Hairline()

		switch {
		case t.Loading:
			a.busy("正在读取提交…")
		case t.Err != "":
			ui.Text(t.Err).Style(style.FontSize(11), style.TextColor(design.RedInk), style.Padding(14, 12), style.MaxLines(6))
		case len(t.Files) == 0:
			ui.Text("这个提交没有文件改动").Style(style.FontSize(11.5), style.TextColor(design.Muted), style.Padding(14, 12))
		default:
			ui.ScrollView().Style(style.Grow(1)).Children(func() {
				for i, f := range t.Files {
					a.commitFile(t, f, t.Diffs[i])
				}
			})
		}
	})
}

// commitFile is one file of a commit: its name and counts, then its hunks
// as the diff viewer lays them out, stacked so the whole commit reads in
// one scroll.
func (a *App) commitFile(t *Tab, f editor.FilePatch, d *editor.DiffState) {
	name := f.NewName
	if name == "" {
		name = f.OldName
	}
	rel := a.fileRel(filepath.Join(a.git.Root, name))
	ui.Row().Style(style.Height(32), style.Padding(4, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
		ui.Image(kit.FileGlyph(filepath.Base(name))).Style(style.Width(14), style.Height(14), style.NoShrink(true))
		ui.Text(rel).Style(style.Font(design.Mono), style.FontSize(11), style.TextColor(design.Ink2), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
		ui.Spacer().Style(style.Grow(1))
		if f.Binary {
			kit.Tag("二进制", design.Ink3, design.Inset)
			return
		}
		added, deleted := d.Stats()
		if added > 0 {
			ui.Textf("+%d", added).Style(style.Font(design.Mono), style.FontSize(10.5), style.TextColor(design.GreenInk))
		}
		if deleted > 0 {
			ui.Textf("-%d", deleted).Style(style.Font(design.Mono), style.FontSize(10.5), style.TextColor(design.RedInk))
		}
	})
	if f.Binary {
		ui.Text("二进制文件，改动没法显示").Style(style.FontSize(11), style.TextColor(design.Muted), style.Padding(2, 12, 10, 12))
		return
	}
	// As high as its hunks, in the page's scroll; long lines fold rather
	// than run off the page's width.
	d.Theme = a.codeTheme()
	d.Wrap = true
	d.FitContent = true
	d.NoScrollbars = true
	editor.DiffView(d)
}

// fileRel is a file's path as the bar shows it: from the workspace, from the
// repository when the file is outside the workspace but inside it, or just
// the last folders when it is somewhere else entirely.
func (a *App) fileRel(path string) string {
	rel := workspace.Rel(a.workdir(), path)
	if !strings.HasPrefix(rel, "..") {
		return rel
	}
	if a.git.Root != "" {
		if r := workspace.Rel(a.git.Root, path); !strings.HasPrefix(r, "..") {
			return r
		}
	}
	parts := strings.Split(filepath.ToSlash(path), "/")
	if len(parts) > 3 {
		return "…/" + strings.Join(parts[len(parts)-2:], "/")
	}
	return path
}

func isMarkdownPath(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".md", ".mdx", ".markdown":
		return true
	}
	return false
}

func isPicturePath(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico", ".svg":
		return true
	}
	return false
}

// mdBody is what a Markdown preview renders: the editor's text while the
// file has unsaved edits, so they show up without a reload, and the text
// loaded — or last saved — otherwise.
func (a *App) mdBody(t *Tab) string {
	if t.Ed != nil && t.Ed.Buffer != nil && t.dirty() {
		return t.Ed.Buffer.String()
	}
	return t.Body
}

// docMarkdown is the Markdown theme for previews, rebuilt when the
// appearance changes.
func (a *App) docMarkdown() *markdown.Options {
	if a.docMD.Theme == nil || a.docMDDark != design.DarkMode() {
		a.docMDDark = design.DarkMode()
		a.docMD.Theme = a.mdTheme()
	}
	return &a.docMD
}
