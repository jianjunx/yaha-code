package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

// fileTab is a tab with an editor over a real file on disk, clean.
func fileTab(t *testing.T, name, body string) (*App, *Tab) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	a := New()
	a.cwd = dir
	ed := a.codeState(path, 0, false, body)
	tab := &Tab{Kind: TabFile, Path: path, Ed: ed, saved: ed.Buffer.Version()}
	a.tabs = []Tab{*tab}
	a.tabIndex = 0
	return a, &a.tabs[0]
}

// TestATabStartsClean: opening a file is not an edit — the dot waits for a
// keystroke.
func TestATabStartsClean(t *testing.T) {
	a, tab := fileTab(t, "main.go", editorBody)
	if tab.dirty() {
		t.Fatal("a freshly opened file reads dirty")
	}
	if got := len(a.dirtyFileKeys()); got != 0 {
		t.Fatalf("a clean app reports %d dirty tabs", got)
	}
}

// TestAnEditMakesTheTabDirty: one keystroke turns the dot on, and only a
// save takes it off. Undoing back to the saved text keeps it: the version
// moved, and the save that follows writes the same bytes back.
func TestAnEditMakesTheTabDirty(t *testing.T) {
	a, tab := fileTab(t, "main.go", editorBody)
	tab.Ed.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "// hi\n"})
	if !tab.dirty() {
		t.Fatal("an edit did not make the tab dirty")
	}
	if got := len(a.dirtyFileKeys()); got != 1 {
		t.Fatalf("the app reports %d dirty tabs, want 1", got)
	}
	if !tab.Ed.Buffer.Undo() {
		t.Fatal("undo did not take the edit back")
	}
	if !tab.dirty() {
		t.Fatal("undo cleared the dot: the tab still counts as edited")
	}
	if n := a.saveAllSync(); n != 1 {
		t.Fatalf("the save wrote %d files, want 1", n)
	}
	if tab.dirty() {
		t.Fatal("the tab stayed dirty after the save")
	}
}

// TestSaveAllSyncWritesEveryDirtyFile: the session-ending path writes the
// text that is on screen and leaves the tabs clean, without a frame to
// finish the job in.
func TestSaveAllSyncWritesEveryDirtyFile(t *testing.T) {
	a, tab := fileTab(t, "main.go", editorBody)
	tab.Ed.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "// saved\n"})
	tab.Ed.Buffer.Edit(editor.Edit{Start: len("// saved\n"), End: len("// saved\n"), Text: "// more\n"})
	if n := a.saveAllSync(); n != 1 {
		t.Fatalf("saved %d files, want 1", n)
	}
	got, err := os.ReadFile(tab.Path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "// saved\n// more\n" + editorBody; string(got) != want {
		t.Fatalf("the file holds %q, want %q", got, want)
	}
	if tab.dirty() {
		t.Fatal("the tab stayed dirty after the write")
	}
	// A second pass has nothing to write.
	if n := a.saveAllSync(); n != 0 {
		t.Fatalf("the second pass wrote %d files", n)
	}
}

// TestWriteFileKeepModeKeepsTheMode: a save is not the moment to turn an
// executable into a plain file.
func TestWriteFileKeepModeKeepsTheMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.sh")
	if err := os.WriteFile(path, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFileKeepMode(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o755 {
		t.Fatalf("the mode became %v", mode)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Fatalf("the file holds %q, %v", got, err)
	}
}

// TestSaveRefusesToBringBackATrashedFile: the file went away while its tab
// was open — the save says so, leaves the file gone and the tab dirty.
func TestSaveRefusesToBringBackATrashedFile(t *testing.T) {
	a, tab := fileTab(t, "main.go", editorBody)
	if err := os.Remove(tab.Path); err != nil {
		t.Fatal(err)
	}
	tab.Ed.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "// late\n"})
	if n := a.saveAllSync(); n != 0 {
		t.Fatalf("the save wrote %d files, want 0", n)
	}
	if _, err := os.Stat(tab.Path); !os.IsNotExist(err) {
		t.Fatal("the save brought the trashed file back")
	}
	if !tab.dirty() {
		t.Fatal("the tab reads clean after a failed save")
	}
}

// TestAskingWithoutEditsRunsAfter: with nothing unsaved, the ask is not
// asked — whatever was waiting goes ahead at once.
func TestAskingWithoutEditsRunsAfter(t *testing.T) {
	a, _ := fileTab(t, "main.go", editorBody)
	ran := false
	a.askSaveOne(a.tabs[0].key(), func() { ran = true })
	a.askSaveMany(nil, func() { ran = ran && true })
	if !ran {
		t.Fatal("the continuations did not run")
	}
}

// TestCloseTabNowClosesWithoutAsking: the path behind the dialog, used by
// the callers that already asked or have nothing to lose.
func TestCloseTabNowClosesWithoutAsking(t *testing.T) {
	a, _ := fileTab(t, "main.go", editorBody)
	a.closeTabNow(0)
	if len(a.tabs) != 0 {
		t.Fatalf("the tab stayed: %d tabs", len(a.tabs))
	}
}

// TestCloseTabsUnderReportsDroppedEdits: a deleted folder takes its tabs
// with it; the ones with unsaved edits say so instead of vanishing quietly.
func TestCloseTabsUnderReportsDroppedEdits(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(sub, "inner.go")
	if err := os.WriteFile(inner, []byte(editorBody), 0o644); err != nil {
		t.Fatal(err)
	}
	a := New()
	a.cwd = dir
	ed := a.codeState(inner, 0, false, editorBody)
	a.tabs = []Tab{{Kind: TabFile, Path: inner, Ed: ed, saved: ed.Buffer.Version()}}
	a.tabIndex = 0
	a.tabs[0].Ed.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "// lost\n"})
	a.closeTabsUnder(sub)
	if len(a.tabs) != 0 {
		t.Fatalf("the tab stayed: %d tabs", len(a.tabs))
	}
	if a.notice == "" {
		t.Fatal("nothing said the edits were lost")
	}
}
