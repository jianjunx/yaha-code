package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"my-codex/internal/workspace"

	"github.com/egoist/mygo/ui"
)

// treeApp is a window whose explorer shows a folder of its own making:
// two files at the top, a folder with a file inside it.
func treeApp(t *testing.T) (*App, *ui.Tester, string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	write("alpha.go", "package main\n")
	write("notes.md", "# notes\n")
	write(filepath.Join("sub", "inner.go"), "package sub\n")
	a := New()
	a.cwd = dir
	a.conn = ConnReady
	a.themeMode = "light"
	a.panel = PanelExplorer
	a.treeOpen = true
	a.tree[dir] = mustRead(t, dir)
	a.tree[filepath.Join(dir, "sub")] = mustRead(t, filepath.Join(dir, "sub"))
	tt := ui.NewTester(a.view, 1180, 820)
	tt.Frame()
	tt.Frame()
	return a, tt, dir
}

func mustRead(t *testing.T, dir string) []workspace.Entry {
	t.Helper()
	entries, err := workspace.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestExplorerBranchRefreshAndSelection(t *testing.T) {
	a, tt, root := treeApp(t)
	dir := filepath.Join(root, "sub")
	nested := filepath.Join(dir, "nested")
	pick(t, tt, "sub")
	// A directory read can finish after the user has opened the folder.
	a.tree[dir] = []workspace.Entry{{Name: "nested", Path: nested, Dir: true}}
	a.refreshTreeDir(dir)
	tt.Frame()
	if !tt.HasExactText("nested") || tt.HasExactText("inner.go") {
		t.Fatal("folder did not show the updated directory listing")
	}
	made := tt.Stats().Made
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.selPath != nested || a.treeReveal || tt.Stats().Made != made {
		t.Fatalf("moving selection to %q created %d nodes, reveal=%t", a.selPath, tt.Stats().Made-made, a.treeReveal)
	}
	pick(t, tt, "sub")
	if _, mounted := a.live.treeBranches[nested]; mounted || tt.HasExactText("nested") {
		t.Fatal("collapsed folder retained its child's subscription")
	}
	a.tree[dir] = []workspace.Entry{{Name: "late.go", Path: filepath.Join(dir, "late.go")}}
	a.refreshTreeDir(dir)
	tt.Frame()
	if tt.HasExactText("late.go") {
		t.Fatal("late directory read reopened a collapsed folder")
	}
	pick(t, tt, "sub")
	if !tt.HasExactText("late.go") {
		t.Fatal("reopened folder did not show the latest directory listing")
	}
}

// pick selects a row by clicking it, the way the pointer does, so the row
// holds the keyboard and the tree's keys hear it.
func pick(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatalf("click %s: %v", name, err)
	}
	tt.Frame()
	tt.Frame()
}

// center is the middle of a Rect. A Rect is {X, Y, W, H} with W and H its
// width and height, not the far corner, so the middle is X+W/2 — taking
// (X+W)/2 would land near the middle of the window instead of the row.
func center(r ui.Rect) (float32, float32) {
	return r.X + r.W/2, r.Y + r.H/2
}

// settle runs frames until ok, or gives up. File work in the tree runs off
// the UI thread, so a frame each round lets it land while the clock moves.
func settle(t *testing.T, tt *ui.Tester, ok func() bool) {
	t.Helper()
	for i := 0; i < 300 && !ok(); i++ {
		tt.Frame()
		tt.Advance(10 * time.Millisecond)
	}
	if !ok() {
		t.Fatal("timed out waiting for the tree")
	}
}

// TestTreeKeysClipTheSelectedRow: the keys the row's menu lists act on the
// row the keyboard is on.
func TestTreeKeysClipTheSelectedRow(t *testing.T) {
	a, tt, dir := treeApp(t)
	pick(t, tt, "alpha.go")
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if a.fileClip == nil || a.fileClip.cut || len(a.fileClip.paths) != 1 || a.fileClip.paths[0] != filepath.Join(dir, "alpha.go") {
		t.Fatalf("⌘C: clip %+v", a.fileClip)
	}
	tt.Key(ui.Cmd, ui.KeyX)
	tt.Frame()
	if a.fileClip == nil || !a.fileClip.cut {
		t.Fatalf("⌘X: clip %+v", a.fileClip)
	}
}

// TestTreeKeysPasteIntoTheFolder: with a folder picked, ⌘V moves a cut
// file into it. The copy case (⌘C) is TestTreeKeysCopyKeepsTheOriginal.
func TestTreeKeysPasteIntoTheFolder(t *testing.T) {
	a, tt, dir := treeApp(t)
	pick(t, tt, "sub")
	a.fileClip = &fileClip{paths: []string{filepath.Join(dir, "alpha.go")}, cut: true}
	tt.Key(ui.Cmd, ui.KeyV)
	sub := filepath.Join(dir, "sub")
	settle(t, tt, func() bool {
		_, err := os.Stat(filepath.Join(sub, "alpha.go"))
		return err == nil
	})
	if _, err := os.Stat(filepath.Join(dir, "alpha.go")); err == nil {
		t.Fatal("the cut paste left the original at the top")
	}
}

// TestTreeKeysCopyKeepsTheOriginal: ⌘C then ⌘V copies.
func TestTreeKeysCopyKeepsTheOriginal(t *testing.T) {
	_, tt, dir := treeApp(t)
	pick(t, tt, "alpha.go")
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	pick(t, tt, "sub")
	tt.Key(ui.Cmd, ui.KeyV)
	settle(t, tt, func() bool {
		_, err := os.Stat(filepath.Join(dir, "sub", "alpha.go"))
		return err == nil
	})
	if _, err := os.Stat(filepath.Join(dir, "alpha.go")); err != nil {
		t.Fatal("the copy took the original away")
	}
}

// TestTreeRowDropsIntoAFolder: a row dragged onto a folder moves into it.
func TestTreeRowDropsIntoAFolder(t *testing.T) {
	_, tt, dir := treeApp(t)
	from, ok := tt.Find("alpha.go")
	if !ok {
		t.Fatal("no row for alpha.go")
	}
	onto, ok := tt.Find("sub")
	if !ok {
		t.Fatal("no row for sub")
	}
	mx, my := center(from)
	tx, ty := center(onto)
	tt.MoveTo(ui.Point{X: mx, Y: my})
	tt.Frame()
	tt.Press(ui.Point{X: mx, Y: my}, 0)
	tt.Frame()
	for i := 1; i <= 6; i++ {
		tt.MoveTo(ui.Point{X: mx + (tx-mx)*float32(i)/6, Y: my + (ty-my)*float32(i)/6})
		tt.Frame()
	}
	tt.Release(ui.Point{X: tx, Y: ty})
	tt.Frame()
	tt.Frame()
	if _, err := os.Stat(filepath.Join(dir, "sub", "alpha.go")); err != nil {
		t.Fatalf("the drag did not move the file: %v", err)
	}
}

// TestFinderFilesDropIntoAFolder: files dragged in from another app land
// in the folder they were dropped on.
func TestFinderFilesDropIntoAFolder(t *testing.T) {
	_, tt, dir := treeApp(t)
	outside := t.TempDir()
	src := filepath.Join(outside, "brought.md")
	if err := os.WriteFile(src, []byte("# brought\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	onto, ok := tt.Find("sub")
	if !ok {
		t.Fatal("no row for sub")
	}
	x, y := center(onto)
	tt.DropFiles(ui.Point{X: x, Y: y}, src)
	settle(t, tt, func() bool {
		_, err := os.Stat(filepath.Join(dir, "sub", "brought.md"))
		return err == nil
	})
}

// TestImportFindsAFreeName: a second file of the same name lands beside
// the first as "name 2", never replacing it.
func TestImportFindsAFreeName(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(src, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.Import(src, dir); err != nil {
		t.Fatal(err)
	}
	keep, err := os.ReadFile(filepath.Join(dir, "notes.md"))
	if err != nil || string(keep) != "keep" {
		t.Fatalf("the import replaced what was there: %q %v", keep, err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "notes 2.md")); err != nil || string(got) != "a" {
		t.Fatalf("the import did not find a free name: %q %v", got, err)
	}
}

// TestMoveEntryKeepsOpenFolders: moving a folder keeps the folders inside
// it open, under their new paths. The destination must be a different
// folder: dropping "sub" on its own parent is a no-op the tree refuses.
func TestMoveEntryKeepsOpenFolders(t *testing.T) {
	a, _, dir := treeApp(t)
	deep := filepath.Join(dir, "sub", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	a.tree[deep] = nil
	a.expanded[deep] = true
	dest := filepath.Join(dir, "dest")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	a.moveEntry(filepath.Join(dir, "sub"), dest)
	if !a.expanded[filepath.Join(dest, "sub", "deep")] {
		t.Fatalf("open folders did not follow: %+v", a.expanded)
	}
	if _, err := os.Stat(filepath.Join(dir, "sub")); err == nil {
		t.Fatal("the folder did not move")
	}
}

// TestMoveEntryRefusesItsOwnInside: dropping a folder on itself or its own
// child moves nothing.
func TestMoveEntryRefusesItsOwnInside(t *testing.T) {
	a, _, dir := treeApp(t)
	sub := filepath.Join(dir, "sub")
	a.moveEntry(sub, sub)
	a.moveEntry(sub, filepath.Join(sub, "inner.go"))
	a.moveEntry(sub, filepath.Join(sub, "deeper"))
	if _, err := os.Stat(filepath.Join(sub, "inner.go")); err != nil {
		t.Fatalf("the folder moved into itself: %v", err)
	}
}

// TestMoveEntryFollowsOpenTabs: a folder that moves takes the tabs of the
// files inside it along, the way the unfolded folders do. A tab left on
// the old path would go on showing a file that is no longer there.
func TestMoveEntryFollowsOpenTabs(t *testing.T) {
	a, _, dir := treeApp(t)
	inner := filepath.Join(dir, "sub", "inner.go")
	a.tabs = append(a.tabs, Tab{Kind: TabFile, Path: inner, Loading: true})
	dest := filepath.Join(dir, "dest")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	a.moveEntry(filepath.Join(dir, "sub"), dest)
	want := filepath.Join(dest, "sub", "inner.go")
	if a.tabs[0].Path != want {
		t.Fatalf("the tab stayed on %q, want %q", a.tabs[0].Path, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("the file did not move: %v", err)
	}
}

// awayFromTheTree takes the keyboard off the tree the way a user does after
// picking a row: a click somewhere that does not take text.
func awayFromTheTree(t *testing.T, tt *ui.Tester) {
	t.Helper()
	tt.ClickAt(ui.Point{X: 500, Y: 200})
	tt.Frame()
	tt.Frame()
}

// TestExplorerKeysNeedNoClickFirst: the shortcuts the explorer's menu shows
// work while the panel is up and the keyboard is anywhere else, so a panel
// just opened with ⌘B answers ⌘C without a click on a row first. They used
// to sit on the tree element only, which hears keys just while the focus is
// inside it.
func TestExplorerKeysNeedNoClickFirst(t *testing.T) {
	a, tt, dir := treeApp(t)
	pick(t, tt, "alpha.go")
	awayFromTheTree(t, tt)
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if a.fileClip == nil || len(a.fileClip.paths) != 1 ||
		a.fileClip.paths[0] != filepath.Join(dir, "alpha.go") || a.fileClip.cut {
		t.Fatalf("⌘C copied %+v, want alpha.go", a.fileClip)
	}
	tt.Key(ui.Cmd, ui.KeyX)
	tt.Frame()
	if a.fileClip == nil || !a.fileClip.cut {
		t.Fatalf("⌘X cut %+v, want a cut clipboard", a.fileClip)
	}
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	if a.treeEdit == nil {
		t.Fatal("F2 did not start the rename of the picked row")
	}
}

// TestExplorerKeysDoNothingWithoutARow: with nothing picked the file
// shortcuts stand aside, the way VSCode's greyed menu items do. The context
// menu still falls back to the folder itself.
func TestExplorerKeysDoNothingWithoutARow(t *testing.T) {
	a, tt, _ := treeApp(t)
	awayFromTheTree(t, tt)
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if a.fileClip != nil {
		t.Fatalf("⌘C copied %+v with no row picked", a.fileClip)
	}
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	if a.treeEdit != nil {
		t.Fatal("F2 started a rename with no row picked")
	}
}

// TestExplorerKeysStandDownForTheEditor: with a source file on screen the
// ⌘C key belongs to its text, not to the explorer behind the panel.
func TestExplorerKeysStandDownForTheEditor(t *testing.T) {
	a, tt, path := editorApp(t)
	a.panel = PanelExplorer
	tt.Frame()
	tt.Frame()
	if !a.tabs[0].Ed.Focused() {
		t.Fatal("the editor did not take the keyboard")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if a.fileClip != nil {
		t.Fatalf("⌘C filled the tree's clipboard: %+v", a.fileClip)
	}
	if got := tt.Clipboard(); got != editorBody {
		t.Fatalf("⌘C copied %q, want the file's text", got)
	}
	_ = path
}

// TestNewFileFieldLinesUpWithTheNames: the inline field starts on the column
// the sibling names start at — the row's inset, the chevron's column, the
// icon's place and the gap. Padding it by a formula of its own put it 44 DIP
// off, which read as a box floating beside the tree rather than a row in it.
func TestNewFileFieldLinesUpWithTheNames(t *testing.T) {
	a, tt, dir := treeApp(t)
	// The name column, measured on a row that is there already.
	name, ok := tt.Find("alpha.go")
	if !ok {
		t.Fatal("no alpha.go row")
	}
	a.beginCreate(dir, "file")
	a.refresh()
	tt.Frame()
	tt.Frame()
	field, ok := tt.Find("新建文件")
	if !ok {
		t.Fatal("no inline field")
	}
	// A row's inset (10), the chevron's column (12), the icon and the
	// gap after it (6). The field carries the same skeleton, so it starts
	// where the text of the row beside it does.
	const nameColumn float32 = 10 + 12 + panelFileIconSize + 6
	if got := field.X - name.X; got != nameColumn {
		t.Fatalf("the field starts %.0f DIP into the row, want %.0f", got, nameColumn)
	}
}

// TestNewFolderFieldLinesUpAtItsDepth: one level in, the field keeps the
// guides' indent and still starts on the name column.
func TestNewFolderFieldLinesUpAtItsDepth(t *testing.T) {
	a, tt, dir := treeApp(t)
	sub := filepath.Join(dir, "sub")
	a.beginCreate(sub, "dir")
	a.refresh()
	tt.Frame()
	tt.Frame()
	field, ok := tt.Find("新建文件夹")
	if !ok {
		t.Fatal("no inline field")
	}
	if field.X <= 0 {
		t.Fatalf("field at %v", field.X)
	}
	// The folder is one level down, so its rows — and the field — carry one
	// indent step more than the top level.
	top, ok := tt.Find("alpha.go")
	if !ok {
		t.Fatal("no alpha.go row")
	}
	const deepColumn float32 = 10 + 11 + 12 + panelFileIconSize + 6
	if got := field.X - top.X; got != deepColumn {
		t.Fatalf("the field starts %.0f DIP into the row, want %.0f", got, deepColumn)
	}
}

func TestExplorerKeyboardWalkExpandCollapseAndRename(t *testing.T) {
	a, tt, root := treeApp(t)
	awayFromTheTree(t, tt)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.selPath != filepath.Join(root, "sub") {
		t.Fatalf("first Down selected %s", a.selPath)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if !a.expanded[filepath.Join(root, "sub")] {
		t.Fatal("Right did not expand folder")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.selPath != filepath.Join(root, "sub", "inner.go") {
		t.Fatalf("Down did not enter expanded folder: %s", a.selPath)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if a.selPath != filepath.Join(root, "sub") {
		t.Fatal("Left did not select parent")
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if a.expanded[filepath.Join(root, "sub")] {
		t.Fatal("Left did not collapse folder")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.selPath != filepath.Join(root, "alpha.go") {
		t.Fatalf("Down did not skip collapsed contents: %s", a.selPath)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.treeEdit == nil || a.treeEdit.target != a.selPath {
		t.Fatal("Enter did not start rename")
	}
	tt.Key(0, ui.KeyLeft)
	tt.Type("x")
	if a.treeEdit == nil {
		t.Fatal("rename input lost keyboard focus")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if a.selPath != filepath.Join(root, "sub") {
		t.Fatalf("navigation did not resume: sel=%s edit=%+v texts=%v", a.selPath, a.treeEdit, tt.Texts())
	}
}

func TestExplorerRenameCancelsWhenFocusLeaves(t *testing.T) {
	for _, scenario := range []struct {
		name string
		blur func(*testing.T, *App, *ui.Tester)
	}{
		{"another input", func(t *testing.T, _ *App, tt *ui.Tester) {
			pick(t, tt, "描述你要做的事")
		}},
		{"window loses focus", func(_ *testing.T, _ *App, tt *ui.Tester) {
			tt.SetFocused(false)
		}},
		{"explorer closes", func(_ *testing.T, a *App, _ *ui.Tester) {
			a.lastPanel = PanelExplorer
			a.panel = PanelNone
			a.refresh()
		}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			a, tt, root := treeApp(t)
			path := filepath.Join(root, "alpha.go")
			a.beginRename(workspace.Entry{Path: path, Name: "alpha.go"})
			a.refresh()
			tt.Frame()
			if !tt.Focused("重命名") {
				t.Fatal("rename input did not take focus")
			}
			tt.Type("draft")
			if a.treeEdit == nil || a.treeEdit.name == "alpha.go" {
				t.Fatal("rename input did not retain the draft while focused")
			}
			a.refresh()
			tt.Frame()
			if a.treeEdit == nil || !tt.Focused("重命名") {
				t.Fatal("refresh canceled the active rename")
			}
			scenario.blur(t, a, tt)
			tt.Frame()
			tt.Frame()
			if a.treeEdit != nil {
				t.Fatal("renaming continued after focus left")
			}
			if _, ok := tt.Find("重命名"); ok {
				t.Fatal("rename input is still visible")
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("blur changed the file name: %v", err)
			}
		})
	}
}

func TestExplorerDoubleClickPinsAndFocuses(t *testing.T) {
	for _, loaded := range []bool{true, false} {
		name := "loading"
		if loaded {
			name = "loaded"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
			t.Cleanup(flushState)
			a, tt, root := treeApp(t)
			path := filepath.Join(root, "alpha.go")
			// Save the row position before the preview adds a same-named tab.
			r, ok := tt.Find("alpha.go")
			if !ok {
				t.Fatal("missing file row")
			}
			p := r.Center()
			pick(t, tt, "alpha.go")
			if a.activeTab() == nil || !a.activeTab().Temp || !a.treeFocus.Focused() {
				t.Fatal("single click should preview with tree focus")
			}
			finish := func() {
				tab := a.activeTab()
				a.finishFileRead(tab.fileRead, "", a.codeState(path, 0, false, "package main\n"), nil, "")
				a.refresh()
				tt.Frame()
			}
			if loaded {
				finish()
			}
			tt.PressButton(p, 0, 2)
			tt.ReleaseButton(p, 0)
			if tab := a.activeTab(); tab == nil || tab.Temp || tab.Path != path {
				t.Fatal("double click did not pin the preview")
			}
			if !loaded {
				finish()
			}
			if !a.codeEditorFocused() {
				t.Fatal("file tree took focus back from the editor")
			}
			tt.Key(ui.Cmd, ui.KeyF)
			if !tt.HasText("Find") {
				t.Fatal("editor did not receive Cmd+F")
			}
			tt.Key(0, ui.KeyEscape)
			pick(t, tt, "notes.md")
			if len(a.tabs) != 2 || a.tabs[0].Temp || a.tabs[0].Path != path {
				t.Fatal("next preview replaced pinned file")
			}
		})
	}
}

func TestExplorerCreateFromSelection(t *testing.T) {
	for _, test := range []struct{ button, kind string }{
		{"在当前目录新建文件", "file"},
		{"在当前目录新建文件夹", "dir"},
	} {
		t.Run(test.kind, func(t *testing.T) {
			t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
			t.Cleanup(flushState)
			a, tt, root := treeApp(t)
			sub := filepath.Join(root, "sub")
			pick(t, tt, "sub")
			pick(t, tt, "sub") // selected but collapsed
			pick(t, tt, test.button)
			if edit := a.treeEdit; edit == nil || edit.parent != sub || edit.kind != test.kind || !edit.field.Focused() {
				t.Fatalf("expected a focused field inside sub, got %+v", edit)
			}
			tt.Type("created")
			tt.Key(0, ui.KeyEnter)
			settle(t, tt, func() bool {
				info, err := os.Stat(filepath.Join(sub, "created"))
				return err == nil && info.IsDir() == (test.kind == "dir")
			})
			pick(t, tt, "sub")
			r, _ := tt.Find("sub")
			tt.ClickAt(ui.Point{X: r.Center().X, Y: r.Y + 300})
			tt.Frame()
			if a.selPath != "" {
				t.Fatalf("selection after blank click: %q", a.selPath)
			}
			pick(t, tt, test.button)
			if edit := a.treeEdit; edit == nil || edit.parent != root || edit.kind != test.kind || !edit.field.Focused() {
				t.Fatalf("expected a focused field at root, got %+v", edit)
			}
		})
	}
}

func TestExplorerBlankMenu(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(flushState)
	a, tt, root := treeApp(t)
	pick(t, tt, "sub")
	r, _ := tt.Find("sub")
	tt.RightClickAt(ui.Point{X: r.Center().X, Y: r.Y + 300})
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("显示隐藏文件"); !ok || a.selPath != "" {
		t.Fatalf("missing root menu or stale selection %q", a.selPath)
	}
	pick(t, tt, "新建文件…")
	if edit := a.treeEdit; edit == nil || edit.parent != root || edit.kind != "file" {
		t.Fatalf("blank menu created in wrong folder: %+v", edit)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	r, _ = tt.Find("sub")
	tt.RightClickAt(r.Center())
	tt.Frame()
	tt.Frame()
	pick(t, tt, "新建文件夹…")
	if edit := a.treeEdit; edit == nil || edit.parent != filepath.Join(root, "sub") || edit.kind != "dir" {
		t.Fatalf("row menu created in wrong folder: %+v", edit)
	}
}

func TestExplorerCreateBesideSelectedFile(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(flushState)
	a, tt, root := treeApp(t)
	pick(t, tt, "sub")
	pick(t, tt, "inner.go")
	pick(t, tt, "在当前目录新建文件")
	pick(t, tt, "新建文件") // the field itself must not count as blank space
	if edit := a.treeEdit; edit == nil || edit.parent != filepath.Join(root, "sub") || !edit.field.Focused() {
		t.Fatalf("expected a focused field beside inner.go, got %+v", edit)
	}
}
