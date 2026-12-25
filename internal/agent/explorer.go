package agent

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	treeRowH   float32 = 25
	treeIndent float32 = 11
)

// treeEdit is the row a folder shows while it is being named: a new file or
// folder, or a rename.
type treeEdit struct {
	kind   string // "file", "dir" or "rename"
	parent string // the folder a new entry goes in
	target string // the path being renamed
	name   string
	field  ui.Handle
}

// label names the inline field for assistive technology.
func (e *treeEdit) label() string {
	switch e.kind {
	case "dir":
		return "新建文件夹"
	case "rename":
		return "重命名"
	default:
		return "新建文件"
	}
}

// fileClip is the tree's own clipboard: paths cut or copied, and whether a
// paste moves them.
type fileClip struct {
	paths []string
	cut   bool
}

// ensureTree loads a folder's rows once, off the UI thread.
func (a *App) ensureTree(dir string) { a.loadTreeDir(dir, false) }

func sameTreeNames(a, b []workspace.Entry) bool {
	return slices.EqualFunc(a, b, func(a, b workspace.Entry) bool { return a.Name == b.Name && a.Dir == b.Dir && a.Link == b.Link })
}

func (a *App) loadTreeDir(dir string, refresh bool) {
	if dir == "" {
		return
	}
	if a.treeBusy[dir] {
		if refresh {
			a.treePending[dir] = true
		}
		return
	}
	if _, ok := a.tree[dir]; ok && !refresh {
		return
	}
	a.treeBusy[dir] = true
	epoch := a.treeEpoch
	go func() {
		entries, err := workspace.ReadDir(dir)
		a.update(func() {
			if epoch != a.treeEpoch {
				return
			}
			delete(a.treeBusy, dir)
			if !sameTreeNames(a.tree[dir], entries) {
				a.mentionIndex.invalidate()
			}
			if err != nil {
				a.treeErr[dir] = err.Error()
				a.tree[dir] = []workspace.Entry{}
			} else {
				delete(a.treeErr, dir)
				a.tree[dir] = entries
			}
			if a.treePending[dir] {
				delete(a.treePending, dir)
				a.loadTreeDir(dir, true)
			}
		})
	}()
}

// ensureExpanded loads the rows of the folders the last session left open,
// so a restored tree shows their contents rather than empty gaps. Folders
// that have gone since are dropped from the state.
func (a *App) ensureExpanded() {
	root := a.workdir()
	for p := range a.expanded {
		if p == root {
			continue
		}
		if !strings.HasPrefix(p, root+"/") {
			continue
		}
		if info, err := os.Stat(p); err != nil || !info.IsDir() {
			delete(a.expanded, p)
			continue
		}
		a.ensureTree(p)
	}
}

// refreshTree forgets every loaded folder and loads the root again.
func (a *App) refreshTree(root string) {
	a.hookReview = nil
	a.mentionIndex.invalidate()
	a.treeEpoch++
	a.treePending = map[string]bool{}
	a.tree = map[string][]workspace.Entry{}
	a.treeErr = map[string]string{}
	a.treeBusy = map[string]bool{}
	for p := range a.expanded {
		if !strings.HasPrefix(p, root) {
			delete(a.expanded, p)
		}
	}
	a.ensureTree(root)
	a.ensureExpanded()
	if a.panel == PanelExplorer {
		a.refreshGit()
	}
}

// reloadDir forgets one folder so the next frame reads it again.
func (a *App) reloadDir(dir string) {
	if dir == filepath.Join(a.workdir(), ".codex") {
		a.hookReview = nil
	}
	a.loadTreeDir(dir, true)
}

// toggleDir folds or unfolds a folder, loading it the first time. Which
// folders were open is part of the state, so the tree looks the same on
// the next launch.
func (a *App) toggleDir(path string) {
	if a.expanded[path] {
		delete(a.expanded, path)
		a.saveState()
		return
	}
	a.expanded[path] = true
	a.ensureTree(path)
	a.saveState()
}

// collapseAll folds every folder of the tree.
func (a *App) collapseAll() {
	a.expanded = map[string]bool{}
	a.saveState()
}

// explorerBody is the folder tree of the working directory.
func (a *App) explorerBody(c *ui.Context) {
	root := a.workdir()
	a.ensureTree(root)
	tree := ui.Column(c).Grow(1).Focusable().Bind(&a.treeFocus)
	// The keys of the tree live here, in its own subtree: they act on the
	// selected row while it holds the keyboard, and leave the rest of the
	// page alone — a ⌘C in the conversation still copies text.
	a.treeKeys(func(mods ui.Modifiers, key ui.Key, fn func()) {
		tree.OnShortcut(mods, key, func() {
			fn()
			if a.treeEdit == nil && key != ui.KeyEnter {
				a.treeFocus.Focus(c)
			}
		})
	})
	tree.Children(func() {
		a.explorerHead(c, root)
		if !a.treeOpen {
			return
		}
		ui.Scroll(c).TrackScroll(&a.treeScroll).Grow(1).ScrollbarStyle(design.PaneScrollbar).Padding(0, 0, 10, 0).Children(func() {
			a.treeRows(c, root, 0)
		})
	})
}

// treeKeys is the explorer's share of the keyboard: the clipboard, the
// path copies, the rename and the delete of the selected row, as the row's
// menu lists them. A naming field takes its own keys first, so typing a
// name is never interrupted.
// treeKeys declares the explorer's file shortcuts. reg puts each one
// wherever it should fire: on the tree element, so a row that has the
// keyboard takes them, and on the window, so an explorer just opened with
// ⌘B needs no click on a row first — the way VSCode's explorer behaves.
// A key that is registered on both places runs once: the focus chain is
// routed before the window's.
//
// The shortcuts act on a picked row only. Without one they do nothing,
// unlike the context menu, which falls back to the folder itself.
func (a *App) treeKeys(reg func(mods ui.Modifiers, key ui.Key, fn func())) {
	if a.treeEdit != nil {
		return
	}
	sel := func() (workspace.Entry, bool) {
		if a.selPath == "" {
			return workspace.Entry{}, false
		}
		return a.selEntry()
	}
	cut := func() {
		if e, ok := sel(); ok && a.treeEdit == nil {
			a.copyFiles(e, true)
		}
	}
	keep := func() {
		if e, ok := sel(); ok && a.treeEdit == nil {
			a.copyFiles(e, false)
		}
	}
	paste := func() {
		if e, ok := sel(); ok && a.treeEdit == nil {
			a.pasteFiles(e)
		}
	}
	del := func() {
		if e, ok := sel(); ok && a.treeEdit == nil {
			a.deleteEntry(e)
		}
	}
	abs := func() {
		if e, ok := sel(); ok && a.treeEdit == nil {
			a.copyToClipboard(e.Path, "已复制路径")
		}
	}
	rel := func() {
		e, ok := sel()
		if !ok || a.treeEdit != nil {
			return
		}
		r := workspace.Rel(a.workdir(), e.Path)
		if r == "." {
			r = filepath.Base(e.Path)
		}
		a.copyToClipboard(r, "已复制相对路径")
	}
	rename := func() {
		if e, ok := sel(); ok && a.treeEdit == nil {
			a.beginRename(e)
		}
	}
	reg(primaryModifier(), ui.KeyC, keep)
	reg(primaryModifier(), ui.KeyX, cut)
	reg(primaryModifier(), ui.KeyV, paste)
	reg(primaryModifier(), ui.KeyBackspace, del)
	if filepath.Separator == '\\' {
		reg(0, ui.KeyDelete, del)
	}
	reg(primaryModifier()|ui.Alt, ui.KeyC, abs)
	reg(primaryModifier()|ui.Alt|ui.Shift, ui.KeyC, rel)
	reg(0, ui.KeyF2, rename)
	reg(0, ui.KeyEnter, rename)
	reg(0, ui.KeyUp, func() { a.moveTreeSelection(-1) })
	reg(0, ui.KeyDown, func() { a.moveTreeSelection(1) })
	reg(0, ui.KeyLeft, func() { a.treeHorizontal(false) })
	reg(0, ui.KeyRight, func() { a.treeHorizontal(true) })
	reg(primaryModifier(), ui.KeyEnter, func() {
		if e, ok := sel(); ok && a.treeEdit == nil {
			if e.Dir {
				a.toggleDir(e.Path)
			} else {
				a.openFileTab(e.Path, 0)
			}
		}
	})
}

// visibleTreeEntries follows exactly the expanded rows rendered by treeRows.
func (a *App) visibleTreeEntries() []workspace.Entry {
	var rows []workspace.Entry
	var visit func(string, int)
	visit = func(dir string, depth int) {
		for _, e := range a.tree[dir] {
			if e.Hidden && !a.showHidden {
				continue
			}
			rows = append(rows, e)
			if e.Dir && a.expanded[e.Path] && depth < 10 {
				visit(e.Path, depth+1)
			}
		}
	}
	if a.treeOpen {
		visit(a.workdir(), 0)
	}
	return rows
}

func (a *App) moveTreeSelection(delta int) {
	if a.treeEdit != nil {
		return
	}
	rows := a.visibleTreeEntries()
	if len(rows) == 0 {
		return
	}
	index := 0
	for i, e := range rows {
		if e.Path == a.selPath {
			index = max(0, min(i+delta, len(rows)-1))
			break
		}
	}
	a.selPath, a.treeReveal = rows[index].Path, true
}

func (a *App) treeHorizontal(right bool) {
	if a.treeEdit != nil {
		return
	}
	e, ok := a.selEntry()
	if !ok || a.selPath == "" {
		return
	}
	if right {
		if !e.Dir {
			return
		}
		if !a.expanded[e.Path] {
			a.toggleDir(e.Path)
			return
		}
		for _, child := range a.tree[e.Path] {
			if !child.Hidden || a.showHidden {
				a.selPath, a.treeReveal = child.Path, true
				return
			}
		}
	} else {
		if e.Dir && a.expanded[e.Path] {
			a.toggleDir(e.Path)
			return
		}
		if parent := filepath.Dir(e.Path); parent != a.workdir() {
			a.selPath, a.treeReveal = parent, true
		}
	}
}

// explorerKeysLive reports whether the explorer's file shortcuts should
// take keys right now. They are the window's while the panel is up and
// nothing else wants the key, so a freshly opened explorer answers ⌘C
// without a click first. They stand down while a text field — the
// conversation's, the terminal's, a rename box — or the source editor
// has the keyboard, where those keys belong to the text.
func (a *App) explorerKeysLive(c *ui.Context) bool {
	return a.panel == PanelExplorer && !c.FocusTakesText() && !a.codeEditorFocused()
}

// selEntry is the row the tree's keys act on: the selected entry, or the
// folder itself when nothing is picked. It reads the loaded rows first and
// asks the disk only when the folder is not in memory.
func (a *App) selEntry() (workspace.Entry, bool) {
	root := a.workdir()
	if a.selPath == "" || a.selPath == root {
		return workspace.Entry{Name: filepath.Base(root), Path: root, Dir: true}, true
	}
	for _, e := range a.tree[filepath.Dir(a.selPath)] {
		if e.Path == a.selPath {
			return e, true
		}
	}
	if info, err := os.Stat(a.selPath); err == nil {
		return workspace.Entry{Name: filepath.Base(a.selPath), Path: a.selPath, Dir: info.IsDir()}, true
	}
	return workspace.Entry{}, false
}

// explorerHead is the repository row: its name, and the four actions an
// editor puts there — new file, new folder, refresh, collapse all.
func (a *App) explorerHead(c *ui.Context, root string) {
	row := ui.Row(c).Height(30).Padding(0, 6, 0, 4).Gap(2).AlignItems(ui.Center)
	row.Children(func() {
		chev := ui.ButtonBase(c).Size(18, 18).Radius(design.RadiusChip).Cursor(ui.CursorPointer)
		hoverSurface(chev, ui.Transparent, design.Hover, design.Hover2)
		chev.Children(func() {
			ic := ui.Icon(c, kit.ChevronRight).FontSize(panelChevronSize).TextColor(design.Ink3)
			if a.treeOpen {
				ic.Rotate(90)
			}
		})
		chev.OnClick(func() {
			a.treeOpen = !a.treeOpen
			a.saveState()
		})

		ui.Text(c, filepath.Base(root)).FontSize(12.4).FontWeight(600).TextColor(design.Ink).
			PaddingX(3).SingleLine().Ellipsis("…").Grow(1)
		kit.IconButtonSized(c, kit.FilePlus, 24, panelActionIconSize, design.Ink2, "新建文件", func() {
			a.beginCreate(root, "file")
		})
		kit.IconButtonSized(c, kit.FolderPlus, 24, panelActionIconSize, design.Ink2, "新建文件夹", func() {
			a.beginCreate(root, "dir")
		})
		kit.IconButtonSized(c, kit.Refresh, 24, 14, design.Ink2, "刷新", func() {
			a.refreshTree(root)
		})
		kit.IconButtonSized(c, kit.CollapseAll, 24, panelActionIconSize, design.Ink2, "折叠全部", a.collapseAll)
	})
	row.Tooltip(root)
	a.rowMenu(row, workspace.Entry{Name: filepath.Base(root), Path: root, Dir: true}, true)
	// The root row takes drops too: a row let go here goes back to the top
	// of the tree, and a file dragged in lands beside it.
	rootEntry := workspace.Entry{Name: filepath.Base(root), Path: root, Dir: true}
	if _, over := ui.DragOver[treeDrag](row); over || row.FileDragOver() {
		row.Background(design.Field)
	}
	a.dropInto(row, rootEntry)
}

// guides draws the vertical lines that tie a row to the folders above it.
// They sit in one fixed column, so every row of a depth starts at the same x.
func (a *App) guides(c *ui.Context, depth int) {
	if depth <= 0 {
		return
	}
	col := ui.Row(c).Width(float32(depth) * treeIndent).Height(treeRowH).Shrink(0)
	col.Children(func() {
		for i := 0; i < depth; i++ {
			cell := ui.Box(c).Width(treeIndent).Height(treeRowH).AlignItems(ui.Center).Justify(ui.Center)
			cell.Children(func() {
				ui.Box(c).Width(1).Height(treeRowH).Background(design.Line)
			})
		}
	})
}

// chevron is the fold arrow in its own column, so files and folders line up.
func (a *App) chevron(c *ui.Context, open, show bool) {
	box := ui.Box(c).Width(12).Height(treeRowH).AlignItems(ui.Center).Justify(ui.Center)
	box.Children(func() {
		if !show {
			return
		}
		ic := ui.Icon(c, kit.ChevronRight).FontSize(panelChevronSize).TextColor(design.Ink3)
		if open {
			ic.Rotate(90)
		}
	})
}

// treeRows draws a folder's children, and theirs where a folder is open.
func (a *App) treeRows(c *ui.Context, dir string, depth int) {
	if err := a.treeErr[dir]; err != "" {
		ui.Text(c, shortErr(err)).FontSize(10.8).TextColor(design.RedInk).
			Padding(2, float32(depth)*treeIndent+30).MaxLines(4)
		return
	}
	entries, ok := a.tree[dir]
	if !ok {
		ui.Row(c).Gap(6).Height(treeRowH).Padding(0, float32(depth)*treeIndent+26).
			AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).FontSize(10).TextColor(design.Faint)
			ui.Text(c, "正在读取…").FontSize(10.8).TextColor(design.Faint)
		})
		return
	}
	if a.treeEdit != nil && a.treeEdit.parent == dir && a.treeEdit.kind != "rename" {
		a.editRow(c, depth, nil)
	}
	shown := 0
	for _, e := range entries {
		if e.Hidden && !a.showHidden {
			continue
		}
		shown++
		if e.Dir {
			a.dirRow(c, e, depth)
			if a.expanded[e.Path] && depth < 10 {
				a.treeRows(c, e.Path, depth+1)
			}
			continue
		}
		a.fileRow(c, e, depth)
	}
	if shown == 0 && a.treeEdit == nil {
		ui.Text(c, "空文件夹").FontSize(10.8).TextColor(design.Faint).
			Padding(2, float32(depth)*treeIndent+30)
	}
}

func (a *App) dirRow(c *ui.Context, e workspace.Entry, depth int) {
	if a.treeEdit != nil && a.treeEdit.kind == "rename" && a.treeEdit.target == e.Path {
		a.editRow(c, depth, kit.FolderGlyph(e.Name, a.expanded[e.Path]))
		return
	}
	open := a.expanded[e.Path]
	row := a.rowShell(c, e, depth, true)
	row.Children(func() {
		a.guides(c, depth)
		a.chevron(c, open, true)
		ui.Image(c, kit.FolderGlyph(e.Name, open)).Size(panelFileIconSize, panelFileIconSize).Shrink(0)
		ui.Box(c).Width(6)
		nameColor := design.Text
		if e.Hidden {
			nameColor = design.Muted
		}
		ui.Text(c, e.Name).FontSize(12.3).TextColor(nameColor).SingleLine().Ellipsis("…").Shrink(1)
		// Marks belong at the row's right edge, where an editor keeps
		// them, so names start at the same x whatever their state.
		ui.Spacer(c).Grow(1)
		if a.dirChanged(e.Path) {
			ui.Box(c).Size(5, 5).Radius(999).Background(design.Orange).Shrink(0)
		}
	})
	row.Label(e.Name)
	row.OnClick(func() {
		if a.clickGuarded() {
			return
		}
		a.selPath = e.Path
		a.toggleDir(e.Path)
		a.treeFocus.Focus(c)
	})
	a.rowMenu(row, e, false)
	a.dropInto(row, e)
}

func (a *App) fileRow(c *ui.Context, e workspace.Entry, depth int) {
	if a.treeEdit != nil && a.treeEdit.kind == "rename" && a.treeEdit.target == e.Path {
		a.editRow(c, depth, kit.FileGlyph(e.Name))
		return
	}
	mark, changed := a.gitMarks[e.Path]
	row := a.rowShell(c, e, depth, false)
	row.Children(func() {
		a.guides(c, depth)
		a.chevron(c, false, false)
		ui.Image(c, kit.FileGlyph(e.Name)).Size(panelFileIconSize, panelFileIconSize).Shrink(0)
		ui.Box(c).Width(6)
		nameColor := design.Text
		if changed {
			if mark.Untracked {
				nameColor = design.Green
			} else if strings.Contains(mark.XY, "D") || mark.Conflict {
				nameColor = design.Red
			}
		}
		if e.Hidden {
			nameColor = design.Muted
		}
		ui.Text(c, e.Name).FontSize(12.3).TextColor(nameColor).SingleLine().Ellipsis("…").Shrink(1)
		ui.Spacer(c).Grow(1)
		if changed {
			ui.Text(c, mark.Letter()).Font(design.Mono).FontSize(9.5).
				FontWeight(600).TextColor(changeColor(mark)).Shrink(0)
		}
	})
	row.Label(e.Name)
	row.Tooltip(workspace.Rel(a.workdir(), e.Path))
	row.OnClick(func() {
		a.selPath = e.Path
		if a.clickGuarded() {
			return
		}
		// One click only lends the strip a tab; a double click keeps it.
		a.previewFileTab(e.Path, 0)
		a.focusCode = ""
		a.treeFocus.Focus(c)
	})
	if row.DoubleClicked() {
		a.selPath = e.Path
		a.openFileTab(e.Path, 0)
	}
	a.rowMenu(row, e, false)
	a.dropInto(row, e)
}

// rowShell is the row a folder or file draws itself in: full width, with the
// selected one painted like a list row. A row drags to another folder, and
// one that would take a drop says so with the selected row's ground.
func (a *App) rowShell(c *ui.Context, e workspace.Entry, depth int, dir bool) ui.Element {
	// A button centres what it holds; a tree row starts at its left edge.
	c.Key(e.Path)
	row := ui.ButtonBase(c).KeepFocus().Height(treeRowH).FillWidth().Radius(design.RadiusChip).
		Padding(0, 6, 0, 10).Gap(0).Cursor(ui.CursorPointer).
		AlignItems(ui.Center).Justify(ui.Start)
	if a.selPath == e.Path && a.treeReveal {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
		a.treeReveal = false
	}
	rest := ui.Transparent
	if a.selPath == e.Path {
		rest = design.Field
	}
	hoverSurface(row, rest, design.Hover, design.Hover2)
	if _, over := ui.DragOver[treeDrag](row); over || row.FileDragOver() {
		row.Background(design.Field)
	}
	row.Drag(treeDrag{path: e.Path})
	if row.Dragging() {
		row.Opacity(.55)
	}
	return row
}

// rowMenu is the right-click menu of a row, with the shortcuts an editor's
// explorer lists: rename, cut and paste of whole paths, and the search
// scoped to a folder.
func (a *App) rowMenu(row ui.Element, e workspace.Entry, root bool) {
	row.PopoverMenu(func(m *ui.Menu) {
		if !root && !e.Dir {
			if m.Item("打开").Chosen() {
				a.openFileTab(e.Path, 0)
			}
			if m.Item("用默认程序打开").Chosen() {
				a.openPath(e.Path)
			}
			m.Separator()
		}
		if e.Dir {
			if m.Item("新建文件…").Chosen() {
				a.beginCreate(e.Path, "file")
			}
			if m.Item("新建文件夹…").Chosen() {
				a.beginCreate(e.Path, "dir")
			}
			if !root {
				m.Separator()
			}
		}
		if m.Item(revealFileLabel()).Shortcut(primaryModifier()|ui.Alt, ui.KeyR).Chosen() {
			a.revealFile(e.Path)
		}
		if e.Dir && m.Item("在终端中打开").Chosen() {
			a.openInTerminal(e.Path)
		}
		m.Separator()
		if e.Dir {
			if m.Item("在文件夹中查找…").Shortcut(primaryModifier()|ui.Alt, ui.KeyF).Chosen() {
				a.findIn(e.Path)
			}
		}
		what := "文件"
		if e.Dir {
			what = "文件夹"
		}
		if m.Item("将" + what + "添加到聊天").Chosen() {
			a.mention(e.Path)
		}
		m.Separator()
		if m.Item("剪切").Shortcut(primaryModifier(), ui.KeyX).Chosen() {
			a.copyFiles(e, true)
		}
		if m.Item("复制").Shortcut(primaryModifier(), ui.KeyC).Chosen() {
			a.copyFiles(e, false)
		}
		paste := m.Item("粘贴").Shortcut(primaryModifier(), ui.KeyV)
		if a.fileClip == nil {
			paste.Disabled(true)
		} else if paste.Chosen() {
			a.pasteFiles(e)
		}
		m.Separator()
		if m.Item("复制路径").Shortcut(primaryModifier()|ui.Alt, ui.KeyC).Chosen() {
			a.copyToClipboard(e.Path, "已复制路径")
		}
		if m.Item("复制相对路径").Shortcut(primaryModifier()|ui.Alt|ui.Shift, ui.KeyC).Chosen() {
			rel := workspace.Rel(a.workdir(), e.Path)
			if rel == "." {
				rel = filepath.Base(e.Path)
			}
			a.copyToClipboard(rel, "已复制相对路径")
		}
		if !root {
			m.Separator()
			if m.Item("重命名…").Shortcut(0, ui.KeyF2).Chosen() {
				a.beginRename(e)
			}
			if m.Item("删除").Shortcut(primaryModifier(), ui.KeyBackspace).Danger().Chosen() {
				a.deleteEntry(e)
			}
		}
		if root {
			m.Separator()
			if m.Item("刷新").Chosen() {
				a.refreshTree(e.Path)
			}
			if m.Item("折叠全部").Chosen() {
				a.collapseAll()
			}
			if m.Item("显示隐藏文件").Checked(a.showHidden).Chosen() {
				a.showHidden = !a.showHidden
				a.saveState()
			}
			m.Separator()
			if m.Item("切换项目…").Chosen() {
				a.pickFolder()
			}
		}
	})
}

// beginCreate opens an inline field under a folder.
func (a *App) beginCreate(parent, kind string) {
	if kind == "dir" {
		a.expanded[parent] = true
		a.ensureTree(parent)
	}
	a.treeOpen = true
	a.selPath = parent
	a.treeEdit = &treeEdit{kind: kind, parent: parent, name: ""}
}

func (a *App) beginRename(e workspace.Entry) {
	a.treeEdit = &treeEdit{kind: "rename", parent: filepath.Dir(e.Path), target: e.Path, name: e.Name}
}

// editRow keeps the icon and indentation in place while the name is edited.
func (a *App) editRow(c *ui.Context, depth int, glyph *ui.SVG) {
	edit := a.treeEdit
	if edit == nil {
		return
	}
	row := ui.Row(c).Key("tree-edit:"+edit.kind+":"+edit.target).Height(treeRowH).
		FillWidth().Padding(0, 6, 0, 10).AlignItems(ui.Center).Justify(ui.Start)
	filledInput(row)
	placeholder := ""
	switch edit.kind {
	case "file":
		glyph = kit.FileGlyph(edit.name)
		placeholder = "文件名"
	case "dir":
		glyph = kit.FolderGlyph(edit.name, false)
		placeholder = "文件夹名"
	}
	row.Children(func() {
		a.guides(c, depth)
		a.chevron(c, false, false)
		ui.Image(c, glyph).Size(panelFileIconSize, panelFileIconSize).Shrink(0)
		ui.Box(c).Width(6)
		field := ui.TextInputBase(c, &edit.name).Bind(&edit.field)
		if edit.kind != "rename" {
			field.Placeholder(placeholder).PlaceholderColor(design.Ink3)
			if field.Focused() {
				row.Background(design.AccentTint)
			}
		}
		field.FontSize(12.3).Height(22).Grow(1).TextColor(design.Text)
		// Named for assistive technology, and for the tests that read the
		// frame's labels to check the field lands where a name does.
		field.Label(edit.label())
		field.AutoFocus()
		if edit.kind == "rename" && field.FocusLeft() {
			a.treeEdit = nil
			return
		}
		field.OnTextKey(func(k ui.TextKey) bool {
			switch k.Key {
			case ui.KeyEnter:
				a.commitEdit(k.Text())
				if a.treeEdit == nil {
					a.treeFocus.Focus(c)
				}
				return true
			case ui.KeyEscape:
				a.treeEdit = nil
				a.treeFocus.Focus(c)
				return true
			}
			return false
		})
	})
}

// treeDrag is what a row drags: the path it moves.
type treeDrag struct{ path string }

// treeDrop is a row let go on another, kept until the next frame for the
// reason a tab drop is: the tree builds its rows in a loop, and moving a
// file in the middle of it would draw one twice and lose another.
type treeDrop struct{ from, onto string }

// fsDrop is what another app dropped on the tree: the paths, and the
// folder that takes them.
type fsDrop struct {
	dir   string
	paths []string
}

// applyTreeDrop applies what the last frame gathered: a row moved within
// the tree, or files dragged in from Finder.
func (a *App) applyTreeDrop() {
	if d := a.treeDrop; d != nil {
		a.treeDrop = nil
		a.moveEntry(d.from, d.onto)
	}
	if d := a.fsDrop; d != nil {
		a.fsDrop = nil
		a.importFiles(d.dir, d.paths)
	}
}

// moveEntry moves a file or folder into the folder it was dropped on — a
// file counts as its parent, the way an editor drops between rows. A
// folder refuses its own insides.
func (a *App) moveEntry(from, onto string) {
	dir := onto
	if info, err := os.Stat(onto); err != nil || !info.IsDir() {
		dir = filepath.Dir(onto)
	}
	if dir == from || dir == filepath.Dir(from) || inside(from, dir) {
		return
	}
	dest := filepath.Join(dir, filepath.Base(from))
	if _, err := os.Lstat(dest); err == nil {
		a.setNotice("已经有一个同名文件：" + filepath.Base(from))
		return
	}
	if err := os.Rename(from, dest); err != nil {
		a.setNotice("移动失败：" + shortErr(err.Error()))
		return
	}
	a.renameTabPath(from, dest)
	// The folders the tree kept open follow their new names, so the moved
	// subtree unfolds again.
	for p, open := range maps.Clone(a.expanded) {
		if p == from || strings.HasPrefix(p, from+"/") {
			delete(a.expanded, p)
			if open {
				a.expanded[dest+strings.TrimPrefix(p, from)] = true
				a.ensureTree(dest + strings.TrimPrefix(p, from))
			}
		}
	}
	if strings.HasPrefix(a.selPath, from) {
		a.selPath = dest + strings.TrimPrefix(a.selPath, from)
	}
	a.reloadDir(filepath.Dir(from))
	a.reloadDir(dir)
	a.refreshGit()
}

// importFiles copies what another app dropped into a folder of the tree,
// under names that are free.
func (a *App) importFiles(dir string, paths []string) {
	go func() {
		var errText string
		for _, src := range paths {
			// A file dropped back into the folder it came from copies
			// nothing; Import says so by handing the source back.
			if _, err := workspace.Import(src, dir); err != nil {
				errText = err.Error()
			}
		}
		a.update(func() {
			if errText != "" {
				a.setNotice("导入失败：" + shortErr(errText))
			}
			a.reloadDir(dir)
			a.refreshGit()
		})
	}()
}

// dropInto wires the drops of a row: a row of the tree let go moves its
// file into e's folder, and a file dragged in from another app imports
// there. It paints the row while either is over it, so the target says
// itself before the drop.
func (a *App) dropInto(row ui.Element, e workspace.Entry) {
	dir := e.Path
	if !e.Dir {
		dir = filepath.Dir(e.Path)
	}
	if from, ok := ui.Drop[treeDrag](row); ok {
		a.treeDrop = &treeDrop{from: from.path, onto: dir}
	}
	if paths := row.DroppedFiles(); len(paths) > 0 {
		a.fsDrop = &fsDrop{dir: dir, paths: paths}
	}
}

// commitEdit writes the new file or folder, or renames the target. The field
// stays open when the name cannot be used, so a typo does not lose it.
func (a *App) commitEdit(name string) {
	edit := a.treeEdit
	if edit == nil {
		return
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsRune(name, 0) || strings.HasPrefix(name, "/") {
		a.setNotice("名字不能为空")
		return
	}
	if edit.kind == "rename" && strings.Contains(name, "/") {
		a.setNotice("重命名不能移动到别的文件夹")
		return
	}
	switch edit.kind {
	case "file", "dir":
		// "src/util/io.go" creates the folders on the way, as the editor
		// does.
		path := filepath.Join(edit.parent, filepath.Clean(name))
		if !inside(edit.parent, path) {
			a.setNotice("名字不能跑到这个文件夹外面")
			return
		}
		var err error
		if edit.kind == "dir" {
			err = os.MkdirAll(path, 0o755)
		} else {
			if _, statErr := os.Stat(path); statErr == nil {
				a.setNotice("已经有一个同名文件")
				return
			}
			if err = os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
				var f *os.File
				if f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
					_ = f.Close()
				}
			}
		}
		if err != nil {
			a.setNotice("创建失败：" + shortErr(err.Error()))
			return
		}
		a.treeEdit = nil
		a.reloadDir(edit.parent)
		if edit.kind == "dir" {
			a.expanded[path] = true
			a.ensureTree(path)
		} else {
			a.selPath = path
			a.openFileTab(path, 0)
			a.refreshGit()
		}
	case "rename":
		dest := filepath.Join(filepath.Dir(edit.target), name)
		if dest == edit.target {
			a.treeEdit = nil
			return
		}
		if _, statErr := os.Lstat(dest); statErr == nil {
			// Renaming onto another file would replace it without a Trash
			// copy and without a way back.
			a.setNotice("已经有一个同名文件")
			return
		}
		if err := os.Rename(edit.target, dest); err != nil {
			a.setNotice("重命名失败：" + shortErr(err.Error()))
			return
		}
		a.treeEdit = nil
		a.renameTabPath(edit.target, dest)
		a.selPath = dest
		a.reloadDir(filepath.Dir(edit.target))
		a.refreshGit()
	}
}

// inside reports whether path is parent itself or a child of it. A plain
// prefix test would let "/a/bx" pass as a child of "/a/b".
func inside(parent, path string) bool {
	rel, err := filepath.Rel(parent, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// renameTabPath keeps open tabs pointing at their new paths: the entry
// itself, and everything inside it when a folder moved. A tab left on the
// old path would show a file that is no longer there, and only fail once
// something asked the disk about it.
func (a *App) renameTabPath(old, dest string) {
	moved := func(p string) (string, bool) {
		if p == old {
			return dest, true
		}
		if rest, ok := strings.CutPrefix(p, old+"/"); ok {
			return dest + "/" + rest, true
		}
		return p, false
	}
	for i := range a.tabs {
		t := &a.tabs[i]
		if t.Kind != TabFile && t.Kind != TabDiff {
			continue
		}
		path, ok := moved(t.Path)
		if !ok {
			continue
		}
		if s := a.fileScroll[t.Path]; s != nil {
			delete(a.fileScroll, t.Path)
			a.fileScroll[path] = s
		}
		t.Path = path
		if t.Ed != nil {
			t.Ed.Buffer.SetLanguage(editor.LanguageFor(path))
		}
	}
}

// deleteEntry moves a file or folder to the Trash, after asking.
func (a *App) deleteEntry(e workspace.Entry) {
	what := "文件"
	if e.Dir {
		what = "文件夹"
	}
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:               mygo.MessageWarning,
			Title:              "删除" + what,
			Message:            "把 " + e.Name + " 移到废纸篓？",
			Detail:             "可以从废纸篓里恢复。",
			Buttons:            []string{"取消", "移到废纸篓"},
			DefaultButton:      0,
			CancelButton:       0,
			DestructiveButtons: []int{1},
		})
		if err != nil || res.Button != 1 {
			return
		}
		if err := workspace.Trash(e.Path); err != nil {
			a.update(func() { a.setNotice("删除失败：" + shortErr(err.Error())) })
			return
		}
		a.update(func() {
			a.closeTabsUnder(e.Path)
			if strings.HasPrefix(a.selPath, e.Path) {
				a.selPath = ""
			}
			a.reloadDir(filepath.Dir(e.Path))
			a.refreshGit()
		})
	}()
}

// copyFiles puts paths on the tree's clipboard.
func (a *App) copyFiles(e workspace.Entry, cut bool) {
	a.fileClip = &fileClip{paths: []string{e.Path}, cut: cut}
}

// pasteFiles copies or moves the clipboard's paths into a folder.
func (a *App) pasteFiles(e workspace.Entry) {
	clip := a.fileClip
	if clip == nil {
		return
	}
	dir := e.Path
	if !e.Dir {
		dir = filepath.Dir(e.Path)
	}
	paths := append([]string(nil), clip.paths...)
	cut := clip.cut
	go func() {
		var errText string
		// Where each path landed, so a cut can take an open tab along.
		type landed struct{ from, to string }
		var moved []landed
		for _, src := range paths {
			dest, err := workspace.Paste(src, dir, cut)
			if err != nil {
				errText = err.Error()
				continue
			}
			if cut {
				moved = append(moved, landed{src, dest})
			}
		}
		a.update(func() {
			if errText != "" {
				a.setNotice("粘贴失败：" + shortErr(errText))
			}
			if cut {
				a.fileClip = nil
				for _, m := range moved {
					a.renameTabPath(m.from, m.to)
					// A cut leaves the folder it came from: without this
					// its row goes on showing the file that moved away.
					a.reloadDir(filepath.Dir(m.from))
				}
			}
			a.selPath = dir
			a.reloadDir(dir)
			a.refreshGit()
		})
	}()
}

// findIn opens the search panel scoped to a folder.
func (a *App) findIn(dir string) {
	rel := workspace.Rel(a.workdir(), dir)
	if rel == "." {
		rel = ""
	}
	if rel != "" {
		a.findOpts.Include = rel + "/**"
	}
	a.findFiltersOpen = a.findOpts.Include != ""
	a.panel = PanelSearch
	if strings.TrimSpace(a.findQuery) != "" {
		a.runFind()
	}
}

// openInTerminal drops the terminal into a folder.
func (a *App) openInTerminal(dir string) {
	if !a.termOpen {
		a.toggleTerminal()
	}
	if t := a.activeTerm(); t != nil && t.Term != nil {
		t.Term.Send([]byte("cd " + shellQuote(dir) + "\r"))
	}
}

// shellQuote wraps a path in single quotes, the way a shell reads it.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// dirChanged reports whether anything under a folder has uncommitted work,
// which paints the folder's dot.
func (a *App) dirChanged(dir string) bool {
	if len(a.gitMarks) == 0 {
		return false
	}
	// A row's folder is under a changed file when the path starts with it
	// and the next byte is the separator: no prefix string is built, as
	// this runs for every folder row on every frame.
	for path := range a.gitMarks {
		if len(path) > len(dir) && strings.HasPrefix(path, dir) {
			if c := path[len(dir)]; c == '/' || c == byte(filepath.Separator) {
				return true
			}
		}
	}
	return false
}

func (a *App) copyToClipboard(text, notice string) {
	if err := a.clipboard(text); err != nil {
		a.setNotice("复制失败：" + err.Error())
		return
	}
	a.setNotice(notice)
}

// mention puts a path into the composer as a mention the agent resolves.
func (a *App) mention(path string) {
	a.addAttachment(path)
	a.focusComposer = true
}

// openPath hands a file to the system's default program.
func (a *App) openPath(path string) {
	if err := launchFile(path, false); err != nil {
		a.setNotice("打不开：" + err.Error())
	}
}

// revealFile shows a path in the system file manager.
func (a *App) revealFile(path string) {
	if path == "" {
		return
	}
	if err := launchFile(path, true); err != nil {
		a.setNotice("无法在文件管理器中查看：" + err.Error())
	}
}

// changeColor is the color a file's name takes for its Git state.
func changeColor(ch workspace.Change) ui.Color {
	switch {
	case ch.Conflict:
		return design.RedInk
	case ch.Untracked:
		return design.GreenInk
	case strings.Contains(ch.XY, "D"):
		return design.RedInk
	case strings.Contains(ch.XY, "A"):
		return design.GreenInk
	}
	return design.OrangeInk
}
