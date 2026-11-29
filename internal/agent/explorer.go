package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// treeEdit is the row a folder shows while it is being named: a new file or
// folder, or a rename.
type treeEdit struct {
	kind   string // "file", "dir" or "rename"
	parent string // the folder a new entry goes in
	target string // the path being renamed
	name   string
}

// ensureTree loads a folder's rows once, off the UI thread.
func (a *App) ensureTree(dir string) {
	if dir == "" {
		return
	}
	if _, ok := a.tree[dir]; ok {
		return
	}
	if a.treeBusy[dir] {
		return
	}
	a.treeBusy[dir] = true
	go func() {
		entries, err := workspace.ReadDir(dir)
		a.update(func() {
			delete(a.treeBusy, dir)
			if err != nil {
				a.treeErr[dir] = err.Error()
				a.tree[dir] = []workspace.Entry{}
				return
			}
			a.tree[dir] = entries
		})
	}()
}

// refreshTree forgets every loaded folder and loads the root again.
func (a *App) refreshTree(root string) {
	a.tree = map[string][]workspace.Entry{}
	a.treeErr = map[string]string{}
	a.treeBusy = map[string]bool{}
	for p := range a.expanded {
		if !strings.HasPrefix(p, root) {
			delete(a.expanded, p)
		}
	}
	a.ensureTree(root)
	if a.panel == PanelExplorer {
		a.refreshGit()
	}
}

// reloadDir forgets one folder so the next frame reads it again.
func (a *App) reloadDir(dir string) {
	delete(a.tree, dir)
	delete(a.treeErr, dir)
	a.ensureTree(dir)
}

// toggleDir folds or unfolds a folder, loading it the first time.
func (a *App) toggleDir(path string) {
	if a.expanded[path] {
		delete(a.expanded, path)
		return
	}
	a.expanded[path] = true
	a.ensureTree(path)
}

// collapseAll folds every folder of the tree.
func (a *App) collapseAll() {
	a.expanded = map[string]bool{}
}

// explorerBody is the folder tree of the working directory.
func (a *App) explorerBody(c *ui.Context) {
	root := a.workdir()
	a.ensureTree(root)
	ui.Column(c).Grow(1).Children(func() {
		a.explorerHead(c, root)
		kit.Hairline(c)
		ui.Scroll(c).Grow(1).Padding(4, 6, 10, 6).Children(func() {
			a.treeRows(c, root, 0)
		})
	})
}

// explorerHead is the repository row: its name, branch, and the actions the
// editor puts on the explorer's title.
func (a *App) explorerHead(c *ui.Context, root string) {
	row := ui.Row(c).Height(32).Padding(0, 9, 0, 11).Gap(6).AlignItems(ui.Center)
	row.Children(func() {
		ui.Icon(c, kit.FolderOpen).FontSize(13).TextColor(design.AccentInk)
		ui.Text(c, filepath.Base(root)).FontSize(12).FontWeight(600).
			TextColor(design.Text).SingleLine().Grow(1)
		if br := a.branch(); br != "" {
			ui.Text(c, br).Font(design.Mono).FontSize(9.8).TextColor(design.Ink3).
				SingleLine().MaxWidth(70).Ellipsis("…")
		}
		kit.IconButtonSized(c, kit.FileText, 22, 12, design.Ink3, "新建文件", func() {
			a.beginCreate(root, "file")
		})
		kit.IconButtonSized(c, kit.FolderPlus, 22, 12, design.Ink3, "新建文件夹", func() {
			a.beginCreate(root, "dir")
		})
		kit.IconButtonSized(c, kit.ChevronUp, 22, 12, design.Ink3, "折叠全部", a.collapseAll)
	})
	row.Tooltip(root)
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("新建文件").Chosen() {
			a.beginCreate(root, "file")
		}
		if m.Item("新建文件夹").Chosen() {
			a.beginCreate(root, "dir")
		}
		if m.Item("刷新").Chosen() {
			a.refreshTree(root)
		}
		m.Separator()
		if m.Item("显示隐藏文件").Checked(a.showHidden).Chosen() {
			a.showHidden = !a.showHidden
		}
		if m.Item("折叠全部").Chosen() {
			a.collapseAll()
		}
		m.Separator()
		if m.Item("在 Finder 中显示").Chosen() {
			a.revealInFinder(root)
		}
		if m.Item("复制路径").Chosen() {
			a.copyToClipboard(root, "已复制路径")
		}
	})
}

// treeRows draws a folder's children, and theirs where a folder is open.
func (a *App) treeRows(c *ui.Context, dir string, depth int) {
	if err := a.treeErr[dir]; err != "" {
		ui.Text(c, shortErr(err)).FontSize(10.8).TextColor(design.Red).
			Padding(2, float32(depth*12+8)).MaxLines(4)
		return
	}
	entries, ok := a.tree[dir]
	if !ok {
		ui.Row(c).Gap(6).Padding(3, float32(depth*12+10)).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).FontSize(10).TextColor(design.Faint)
			ui.Text(c, "正在读取…").FontSize(10.8).TextColor(design.Faint)
		})
		return
	}
	if a.treeEdit != nil && a.treeEdit.parent == dir && a.treeEdit.kind != "rename" {
		a.editRow(c, depth)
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
			Padding(2, float32(depth*12+22))
		return
	}
}

func (a *App) dirRow(c *ui.Context, e workspace.Entry, depth int) {
	if a.treeEdit != nil && a.treeEdit.kind == "rename" && a.treeEdit.target == e.Path {
		a.editRow(c, depth)
		return
	}
	open := a.expanded[e.Path]
	selected := a.selPath == e.Path
	row := ui.ButtonBase(c).Height(25).FillWidth().Radius(design.RadiusControl).
		Padding(0, 7, 0, float32(depth*10+3)).Gap(5).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	rest := ui.Transparent
	if selected {
		rest = design.Field
	}
	hoverSurface(row, rest, design.Hover, design.Hover2)
	row.Children(func() {
		chev := ui.Icon(c, kit.ChevronRight).FontSize(9.5).TextColor(design.Faint)
		if open {
			chev.Rotate(90)
		}
		ic := kit.Folder
		if open {
			ic = kit.FolderOpen
		}
		color := design.Faint
		name := design.Text
		if e.Hidden {
			color, name = design.Faint, design.Muted
		}
		ui.Icon(c, ic).FontSize(12.5).TextColor(color)
		ui.Text(c, e.Name).FontSize(11.8).TextColor(name).SingleLine().Ellipsis("…").Shrink(1)
		if a.dirChanged(e.Path) {
			ui.Box(c).Size(5, 5).Radius(999).Background(design.Orange).Shrink(0)
		}
	})
	row.Label(e.Name)
	row.OnClick(func() {
		a.selPath = e.Path
		a.toggleDir(e.Path)
	})
	a.explorerMenu(row, e)
}

func (a *App) fileRow(c *ui.Context, e workspace.Entry, depth int) {
	if a.treeEdit != nil && a.treeEdit.kind == "rename" && a.treeEdit.target == e.Path {
		a.editRow(c, depth)
		return
	}
	selected := a.selPath == e.Path
	row := ui.ButtonBase(c).Height(25).FillWidth().Radius(design.RadiusControl).
		Padding(0, 7, 0, float32(depth*10+14)).Gap(6).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	rest := ui.Transparent
	if selected {
		rest = design.Field
	}
	hoverSurface(row, rest, design.Hover, design.Hover2)
	mark, changed := a.gitMarks[e.Path]
	row.Children(func() {
		iconColor := design.Faint
		nameColor := design.Text
		if changed {
			iconColor = changeColor(mark)
			if mark.Untracked {
				nameColor = design.Green
			}
		}
		if e.Hidden {
			nameColor = design.Muted
		}
		ui.Icon(c, fileIcon(e.Name)).FontSize(12).TextColor(iconColor)
		ui.Text(c, e.Name).FontSize(11.8).TextColor(nameColor).SingleLine().Ellipsis("…").Shrink(1)
		if changed {
			ui.Text(c, mark.Letter()).Font(design.Mono).FontSize(9.5).
				FontWeight(600).TextColor(changeColor(mark)).Shrink(0)
		}
	})
	row.Label(e.Name)
	row.Tooltip(workspace.Rel(a.workdir(), e.Path))
	row.OnClick(func() {
		a.selPath = e.Path
		a.openFileTab(e.Path, 0)
	})
	a.explorerMenu(row, e)
}

// explorerMenu is the right-click menu of a row.
func (a *App) explorerMenu(row ui.Element, e workspace.Entry) {
	row.PopoverMenu(func(m *ui.Menu) {
		if !e.Dir {
			if m.Item("打开").Chosen() {
				a.openFileTab(e.Path, 0)
			}
			if m.Item("加入输入框").Chosen() {
				a.mention(e.Path)
			}
			if m.Item("用默认程序打开").Chosen() {
				a.openPath(e.Path)
			}
			m.Separator()
		}
		if e.Dir {
			if m.Item("新建文件").Chosen() {
				a.beginCreate(e.Path, "file")
			}
			if m.Item("新建文件夹").Chosen() {
				a.beginCreate(e.Path, "dir")
			}
			if m.Item("展开").Chosen() {
				a.expanded[e.Path] = true
				a.ensureTree(e.Path)
			}
			if m.Item("折叠").Chosen() {
				delete(a.expanded, e.Path)
			}
			m.Separator()
		}
		if m.Item("重命名").Chosen() {
			a.beginRename(e)
		}
		if m.Item("删除…").Chosen() {
			a.deleteEntry(e)
		}
		m.Separator()
		if m.Item("在 Finder 中显示").Chosen() {
			a.revealInFinder(e.Path)
		}
		if m.Item("复制路径").Chosen() {
			a.copyToClipboard(e.Path, "已复制路径")
		}
		if !e.Dir && m.Item("复制相对路径").Chosen() {
			a.copyToClipboard(workspace.Rel(a.workdir(), e.Path), "已复制相对路径")
		}
	})
}

// beginCreate opens an inline field under a folder.
func (a *App) beginCreate(parent, kind string) {
	if kind == "dir" {
		a.expanded[parent] = true
		a.ensureTree(parent)
	}
	a.selPath = parent
	a.treeEdit = &treeEdit{kind: kind, parent: parent, name: ""}
}

func (a *App) beginRename(e workspace.Entry) {
	a.treeEdit = &treeEdit{kind: "rename", parent: filepath.Dir(e.Path), target: e.Path, name: e.Name}
}

// editRow is the inline name field.
func (a *App) editRow(c *ui.Context, depth int) {
	edit := a.treeEdit
	if edit == nil {
		return
	}
	ui.Row(c).Key("tree-edit:"+edit.kind).Height(25).FillWidth().
		Padding(0, 6, 0, float32(depth*10+14)).Children(func() {
		field := ui.TextInput(c, &a.treeEdit.name).FontSize(11.8).Height(21).PaddingX(6).
			Radius(design.RadiusChip).Background(design.Surface).
			Border(1, design.Accent).TextColor(design.Text)
		field.AutoFocus()
		field.OnTextKey(func(k ui.TextKey) bool {
			switch k.Key {
			case ui.KeyEnter:
				a.commitEdit(k.Text())
				return true
			case ui.KeyEscape:
				a.treeEdit = nil
				return true
			}
			return false
		})
	})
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

// renameTabPath keeps an open file's tab pointing at its new name.
func (a *App) renameTabPath(old, dest string) {
	for i := range a.tabs {
		t := &a.tabs[i]
		if t.Kind == TabFile && t.Path == old {
			t.Path = dest
			if s := a.fileScroll[old]; s != nil {
				delete(a.fileScroll, old)
				a.fileScroll[dest] = s
			}
			if t.Ed != nil {
				t.Ed.Buffer.SetLanguage(editor.LanguageFor(dest))
			}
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
			a.setNotice("已移到废纸篓：" + e.Name)
		})
	}()
}

// dirChanged reports whether anything under a folder has uncommitted work,
// which paints the folder's dot.
func (a *App) dirChanged(dir string) bool {
	prefix := dir + string(filepath.Separator)
	for path := range a.gitMarks {
		if strings.HasPrefix(path, prefix) {
			return true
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
	rel := workspace.Rel(a.workdir(), path)
	if strings.Contains(rel, " ") {
		rel = "\"" + rel + "\""
	}
	if a.draft != "" && !strings.HasSuffix(a.draft, " ") {
		a.draft += " "
	}
	a.draft += "@" + rel + " "
	a.focusComposer = true
	a.setNotice("已加入输入框：@" + rel)
}

// openPath hands a file to the system's default program.
func (a *App) openPath(path string) {
	if err := exec.Command("open", path).Start(); err != nil {
		a.setNotice("打不开：" + err.Error())
	}
}

// revealInFinder shows a path in Finder.
func (a *App) revealInFinder(path string) {
	if path == "" {
		return
	}
	if err := exec.Command("open", "-R", path).Start(); err != nil {
		a.setNotice("打不开 Finder：" + err.Error())
	}
}

// fileIcon picks a glyph from the extension.
func fileIcon(name string) *ui.SVG {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".rs", ".py",
		".rb", ".c", ".h", ".cc", ".cpp", ".hpp", ".java", ".kt", ".swift",
		".sh", ".zsh", ".bash", ".lua", ".sql", ".css", ".scss", ".html":
		return kit.FileCode
	case ".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".env", ".plist":
		return kit.FileConfig
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".ico", ".heic":
		return kit.FileImage
	case ".md", ".mdx", ".txt", ".log", ".csv":
		return kit.FileText
	}
	return kit.FileText
}

// changeColor is the color a file's name takes for its Git state.
func changeColor(ch workspace.Change) ui.Color {
	switch {
	case ch.Conflict:
		return design.Red
	case ch.Untracked:
		return design.Green
	case strings.Contains(ch.XY, "D"):
		return design.Red
	case strings.Contains(ch.XY, "A"):
		return design.Green
	}
	return design.Orange
}
