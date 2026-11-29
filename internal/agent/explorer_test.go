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
	tt.Move(mx, my)
	tt.Frame()
	tt.Press(mx, my)
	tt.Frame()
	for i := 1; i <= 6; i++ {
		tt.Move(mx+(tx-mx)*float32(i)/6, my+(ty-my)*float32(i)/6)
		tt.Frame()
	}
	tt.Release(tx, ty)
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
	tt.DropFiles(x, y, src)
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
