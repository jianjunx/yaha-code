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
func codeFont() ui.Font {
	return ui.Font{Family: design.Mono, Size: 11.6}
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
		t.Added, t.Deleted, t.Modified = design.Green, design.Red, design.Accent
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
			a.update(func() { a.finishFileRead(r, msg, ed, img, body) })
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
		a.update(func() {
			i := a.tabAt(key)
			if i < 0 {
				return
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
		a.update(func() {
			i := a.tabAt(key)
			if i < 0 {
				return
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
func diffSeparator(c *ui.Context, sep ui.Element, s *editor.DiffSeparator) {
	sep.Padding(3, 4).Children(func() {
		bar := ui.Row(c).Grow(1).Height(24).AlignItems(ui.Center).Gap(6).
			Padding(0, 9).Radius(design.RadiusChip).Background(design.Inset)
		if s.Lines == 0 {
			bar.Background(design.AccentTint).Children(func() {
				ui.Text(c, s.Header).Font(design.Mono).FontSize(10.2).
					TextColor(design.AccentInk).SingleLine().Ellipsis("…").Shrink(1)
			})
			return
		}
		bar.Cursor(ui.CursorPointer)
		if bar.Hovered() {
			bar.Background(design.Hover)
		}
		bar.Children(func() {
			ui.Textf(c, "%d 行未修改", s.Lines).FontSize(10.5).
				TextColor(design.Ink3).Grow(1)
			ui.Icon(c, kit.ChevronDown).FontSize(11).TextColor(design.Ink3)
		})
		if bar.Clicked() {
			s.ExpandAll()
		}
	})
}

// styledFindBar is the editor's find bar on a card of the app's: our
// surface, radius and hairline rather than the plain bar.
func styledFindBar(c *ui.Context, bar ui.Element, f *editor.FindBar) {
	editor.DefaultFindBar(c, bar, f)
	bar.Background(design.Elevated).Radius(design.RadiusCard).
		Border(1, design.Line)
	design.Shadow(bar, 3)
}

// fileView is a file in the page: a path bar, then the source in the code
// editor, a Markdown preview, or a picture.
func (a *App) fileView(c *ui.Context, t *Tab) {
	ui.Column(c).Fill().Background(design.Surface).Children(func() {
		a.fileBar(c, t)
		kit.Hairline(c)
		switch {
		case t.Loading:
			a.busy(c, "正在打开…")
		case t.Err != "":
			ui.Row(c).Gap(7).Padding(16, 14).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, kit.Alert).FontSize(12.5).TextColor(design.Red)
				ui.Text(c, t.Err).FontSize(11.8).TextColor(design.Red).MaxLines(4).Grow(1)
			})
		case t.Image != nil:
			ui.Scroll(c).Grow(1).Children(func() {
				ui.Column(c).FillWidth().Padding(24, 20).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Image(c, t.Image).MaxWidth(880).MaxHeight(620)
					ui.Text(c, filepath.Base(t.Path)).FontSize(10.5).TextColor(design.Faint)
				})
			})
		case t.Preview && isMarkdownPath(t.Path):
			ui.Scroll(c).Grow(1).TrackScroll(a.previewScroll(t.Path)).Children(func() {
				ui.Column(c).WidthPercent(100).MaxWidth(760).AlignSelf(ui.Center).
					Padding(22, 20, 40, 20).Children(func() {
					markdown.View(c, a.mdBody(t), a.docMarkdown())
				})
			})
		case t.Ed != nil:
			a.prepCode(t)
			view := editor.View(c, t.Ed).Grow(1)
			// The editor takes the keyboard when its file comes on screen,
			// as VSCode does: ⌘A, ⌘F and the rest of its bindings work
			// without a click first. The request is consumed once, so a
			// click into the terminal afterwards keeps the focus there.
			if a.focusCode == t.key() {
				a.focusCode = ""
				view.Focus()
			}
		default:
			a.busy(c, "没有可显示的内容")
		}
	})
}

// previewScroll is the scroll state of a Markdown preview, kept while the
// tab is open.
func (a *App) previewScroll(path string) *ui.ScrollState {
	if a.fileScroll[path] == nil {
		a.fileScroll[path] = &ui.ScrollState{}
	}
	return a.fileScroll[path]
}

// busy is a line of muted text with a spinner, for a tab that is loading.
func (a *App) busy(c *ui.Context, msg string) {
	ui.Row(c).Gap(7).Padding(16, 14).AlignItems(ui.Center).Children(func() {
		ui.Spinner(c).FontSize(11).TextColor(design.Faint)
		ui.Text(c, msg).FontSize(11.5).TextColor(design.Muted)
	})
}

// fileBar is the file's path and its actions.
func (a *App) fileBar(c *ui.Context, t *Tab) {
	rel := a.fileRel(t.Path)
	name := filepath.Base(rel)
	dir := filepath.Dir(rel)
	ui.Row(c).Height(36).Padding(0, 10).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Image(c, kit.FileGlyph(name)).Size(15, 15).Shrink(0)
		if dir != "." && dir != "" {
			ui.Text(c, dir+"/").Font(design.Mono).FontSize(10.5).
				TextColor(design.Faint).SingleLine().Ellipsis("…").Shrink(1)
		}
		ui.Text(c, name).Font(design.Mono).FontSize(11.8).FontWeight(500).
			TextColor(design.Ink).SingleLine()
		if t.Line > 0 {
			ui.Textf(c, ":%d", t.Line).Font(design.Mono).FontSize(10.5).TextColor(design.AccentInk)
		}
		if t.dirty() {
			kit.StatusDot(c, design.Accent, false)
		}
		if t.Preview && isMarkdownPath(t.Path) {
			kit.Tag(c, "预览", design.AccentInk, design.AccentTint)
		}
		ui.Spacer(c).Grow(1)
		if t.dirty() {
			kit.IconButtonSized(c, kit.Save, 24, 12, design.Ink3, shortcutLabel("保存  ⌘S"), func() {
				a.saveFile(t.key(), nil)
			})
		}
		b := kit.IconButtonSized(c, kit.PlainText, 24, 12.5, design.Ink3, "自动折行", func() {
			t.Wrap = !t.Wrap
		})
		if t.Wrap {
			b.Background(design.Field)
		}
		if isMarkdownPath(t.Path) {
			b := kit.IconButtonSized(c, kit.Book, 24, 12.5, design.Ink3, "预览 Markdown", func() {
				t.Preview = !t.Preview
			})
			if t.Preview {
				b.Background(design.Field)
			}
		}
		kit.IconButtonSized(c, kit.Copy, 24, 12, design.Ink3, "复制路径", func() {
			if err := a.clipboard(t.Path); err != nil {
				a.setNotice("复制失败：" + err.Error())
			} else {
				a.setNotice("已复制路径")
			}
		})
		kit.IconButtonSized(c, kit.FolderOpen, 24, 12, design.Ink3, revealFileLabel(), func() {
			a.revealFile(t.Path)
		})
		kit.IconButtonSized(c, kit.ArrowUpRight, 24, 12, design.Ink3, "在默认程序中打开", func() {
			a.openPath(t.Path)
		})
	})
}

// diffTab is a changed file's diff, opened from the source control panel:
// the whole file with its changes, or their hunks when the file is too
// big to read whole.
func (a *App) diffTab(c *ui.Context, t *Tab) {
	ui.Column(c).Fill().Background(design.Surface).Children(func() {
		a.diffBar(c, t)
		kit.Hairline(c)
		switch {
		case t.Loading:
			a.busy(c, "正在读取改动…")
		case t.Err != "":
			ui.Text(c, t.Err).FontSize(11).TextColor(design.Red).Padding(14, 12).MaxLines(6)
		case len(t.Diffs) == 0:
			ui.Text(c, "这个文件没有可显示的改动").FontSize(11.5).TextColor(design.Muted).Padding(14, 12)
		default:
			if len(t.Files) > 0 && t.Files[0].Binary {
				ui.Text(c, "二进制文件，改动没法显示").FontSize(11.5).TextColor(design.Muted).Padding(14, 12)
				return
			}
			d := t.Diffs[0]
			a.prepDiff(t, d)
			editor.DiffView(c, d).Grow(1)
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

func (a *App) diffBar(c *ui.Context, t *Tab) {
	name := filepath.Base(t.Path)
	dir := filepath.Dir(t.Path)
	ui.Row(c).Height(36).Padding(0, 10).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, kit.GitCompare).FontSize(12.5).TextColor(design.Ink3)
		if dir != "." && dir != "" {
			ui.Text(c, dir+"/").Font(design.Mono).FontSize(10.5).
				TextColor(design.Faint).SingleLine().Ellipsis("…").Shrink(1)
		}
		ui.Text(c, name).Font(design.Mono).FontSize(11.8).FontWeight(500).
			TextColor(design.Ink).SingleLine()
		if t.Kind == TabTurnDiff {
			kit.StatusTag(c, "本轮修改", "")
		} else if t.Staged {
			kit.StatusTag(c, "已暂存", "green")
		} else {
			kit.StatusTag(c, "未暂存", "")
		}
		ui.Spacer(c).Grow(1)
		b := kit.IconButtonSized(c, kit.PlainText, 24, 12.5, design.Ink3, "自动折行", func() {
			t.Wrap = !t.Wrap
		})
		if t.Wrap {
			b.Background(design.Field)
		}
		s := kit.IconButtonSized(c, kit.Columns, 24, 12.5, design.Ink3, "并排对比", func() {
			t.Split = !t.Split
		})
		if t.Split {
			s.Background(design.Field)
		}
		if t.Kind == TabTurnDiff {
			return
		}
		label := "暂存"
		if t.Staged {
			label = "取消暂存"
		}
		btn := ui.ButtonBase(c).Height(22).PaddingX(8).Radius(design.RadiusChip).
			Cursor(ui.CursorPointer).Background(design.Inset).Border(1, design.Line)
		hoverSurface(btn, design.Inset, design.Hover, design.Hover2)
		btn.Children(func() {
			ui.Text(c, label).FontSize(10.5).FontWeight(500).TextColor(design.Ink2)
		})
		btn.Label(label)
		btn.Disabled(t.Loading)
		btn.OnClick(func() { a.toggleTabStage(t.key()) })
		kit.IconButtonSized(c, kit.FileCode, 24, 12, design.Ink3, "打开文件", func() {
			a.openFileTab(a.tabPath(t), 0)
		})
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
func (a *App) commitTab(c *ui.Context, t *Tab) {
	ui.Column(c).Fill().Background(design.Surface).Children(func() {
		ui.Row(c).Height(36).Padding(0, 10).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, kit.GitCommit).FontSize(13).TextColor(design.Ink3)
			kit.Tag(c, shortSHA(t.SHA), design.Ink3, design.Inset)
			ui.Text(c, t.Title).FontSize(12.2).FontWeight(500).TextColor(design.Ink).
				SingleLine().Ellipsis("…").Grow(1)
			ui.Text(c, t.Body).FontSize(10.5).TextColor(design.Faint).SingleLine().Shrink(1)
		})
		kit.Hairline(c)
		switch {
		case t.Loading:
			a.busy(c, "正在读取提交…")
		case t.Err != "":
			ui.Text(c, t.Err).FontSize(11).TextColor(design.Red).Padding(14, 12).MaxLines(6)
		case len(t.Files) == 0:
			ui.Text(c, "这个提交没有文件改动").FontSize(11.5).TextColor(design.Muted).Padding(14, 12)
		default:
			ui.Scroll(c).Grow(1).Children(func() {
				for i, f := range t.Files {
					a.commitFile(c, t, f, t.Diffs[i])
				}
			})
		}
	})
}

// commitFile is one file of a commit: its name and counts, then its hunks
// as the diff viewer lays them out, stacked so the whole commit reads in
// one scroll.
func (a *App) commitFile(c *ui.Context, t *Tab, f editor.FilePatch, d *editor.DiffState) {
	name := f.NewName
	if name == "" {
		name = f.OldName
	}
	rel := a.fileRel(filepath.Join(a.git.Root, name))
	ui.Row(c).Height(32).Padding(4, 10).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Image(c, kit.FileGlyph(filepath.Base(name))).Size(14, 14).Shrink(0)
		ui.Text(c, rel).Font(design.Mono).FontSize(11).TextColor(design.Ink2).
			SingleLine().Ellipsis("…").Shrink(1)
		ui.Spacer(c).Grow(1)
		if f.Binary {
			kit.Tag(c, "二进制", design.Ink3, design.Inset)
			return
		}
		added, deleted := d.Stats()
		if added > 0 {
			ui.Textf(c, "+%d", added).Font(design.Mono).FontSize(10.5).TextColor(design.GreenInk)
		}
		if deleted > 0 {
			ui.Textf(c, "-%d", deleted).Font(design.Mono).FontSize(10.5).TextColor(design.RedInk)
		}
	})
	if f.Binary {
		ui.Text(c, "二进制文件，改动没法显示").FontSize(11).TextColor(design.Muted).Padding(2, 12, 10, 12)
		return
	}
	// As high as its hunks, in the page's scroll; long lines fold rather
	// than run off the page's width.
	d.Theme = a.codeTheme()
	d.Wrap = true
	d.FitContent = true
	d.NoScrollbars = true
	editor.DiffView(c, d)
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
