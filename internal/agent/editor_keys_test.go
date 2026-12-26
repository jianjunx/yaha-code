package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

const editorBody = "package main\n\nfunc main() {\n\tprintln(\"hello world\")\n}\n"

// editorApp is a window with one source file tab, ready on its first frame.
// activateTab is the path an opened file takes, so the editor's focus
// request is set the way it is in the real app.
func editorApp(t *testing.T) (*App, *ui.Tester, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte(editorBody), 0o644); err != nil {
		t.Fatal(err)
	}
	a := New()
	a.cwd = dir
	a.conn = ConnReady
	a.themeMode = "light"
	a.panel = PanelNone
	ed := a.codeState(path, 0, false, editorBody)
	a.tabs = []Tab{{Kind: TabFile, Path: path, Wrap: false, Ed: ed,
		saved: ed.Buffer.Version()}}
	a.tabIndex = 0
	a.activateTab(0)
	tt := ui.NewTester(a.view, 1180, 820)
	tt.Frame()
	tt.Frame()
	return a, tt, path
}

// TestDefaultWrap: code runs off the editor into its horizontal scroll;
// prose folds at the page's width.
func TestDefaultWrap(t *testing.T) {
	for _, p := range []string{"main.go", "util.ts", "lib.rs", "Makefile"} {
		if defaultWrap(p) {
			t.Errorf("code %q should not fold", p)
		}
	}
	for _, p := range []string{"README.md", "notes.mdx", "GUIDE.MARKDOWN"} {
		if !defaultWrap(p) {
			t.Errorf("prose %q should fold", p)
		}
	}
}

// TestFileEditorTakesFocusOnOpen: a file opens focused, so its VSCode
// bindings work without a click first.
func TestFileEditorTakesFocusOnOpen(t *testing.T) {
	a, tt, _ := editorApp(t)
	st := a.tabs[0].Ed
	if !st.Focused() {
		t.Fatal("the editor did not take the keyboard when its file opened")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	if got := len(st.SelectedText()); got != len(editorBody) {
		t.Fatalf("⌘A without a click selected %d of %d bytes", got, len(editorBody))
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !tt.HasText("Find") {
		t.Fatal("⌘F did not open the editor's find bar")
	}
}

// TestEditorKeepsVSCodeChord: ⌘K starts the editor's chord (⌘K ⌘0 folds
// all) rather than opening the app's search.
func TestEditorKeepsVSCodeChord(t *testing.T) {
	a, tt, _ := editorApp(t)
	if !a.codeEditorFocused() {
		t.Fatal("the editor is not focused")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if a.searching {
		t.Fatal("⌘K opened app search instead of starting the editor's chord")
	}
}

// TestEditorCopyDoesNotFillTreeClip: ⌘C copies the code, not a tree entry.
func TestEditorCopyDoesNotFillTreeClip(t *testing.T) {
	a, tt, _ := editorApp(t)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if a.fileClip != nil {
		t.Fatalf("⌘C filled the tree's clipboard: %+v", a.fileClip)
	}
	if got := tt.Clipboard(); got != editorBody {
		t.Fatalf("⌘C copied %q, want the whole file", got)
	}
}

// TestCmdWClosesTheTab: the window shortcut closes the tab, not the app.
// (On macOS the default File menu's Close used to answer ⌘W first; Run
// installs a menu without it.)
func TestCmdWClosesTheTab(t *testing.T) {
	a, tt, _ := editorApp(t)
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if len(a.tabs) != 0 || a.tabIndex != -1 {
		t.Fatalf("⌘W left tabs=%d index=%d", len(a.tabs), a.tabIndex)
	}
	if a.closed {
		t.Fatal("⌘W quit the app instead of closing the tab")
	}
}

// TestTerminalYieldsToCodeEditor: the drawer's Hold does not pull the
// keyboard back from a read-only source editor every frame.
func TestTerminalYieldsToCodeEditor(t *testing.T) {
	a, tt, _ := editorApp(t)
	a.termOpen = true
	a.termHeight = 250
	a.terms = []*termTab{{Name: "zsh", Hold: true}}
	a.termIndex = 0
	a.refresh()
	tt.Frame()
	tt.Frame()
	if !a.tabs[0].Ed.Focused() {
		t.Fatal("the terminal took the keyboard from the source editor")
	}
}

// TestOpenCodeFileDoesNotSoftWrap: opening a code file leaves it on one
// line, long or not, so the horizontal scroll reaches the rest. Prose keeps
// folding at the page's width. The tab carries the choice from the moment
// it opens; loadFile hands it to the editor once the bytes arrive.
func TestOpenCodeFileDoesNotSoftWrap(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"main.go", "README.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(editorBody), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	open := func(name string) Tab {
		a := New()
		a.cwd = dir
		a.conn = ConnReady
		a.themeMode = "light"
		a.openFileTab(filepath.Join(dir, name), 0)
		if len(a.tabs) != 1 {
			t.Fatalf("%s: %d tabs", name, len(a.tabs))
		}
		return a.tabs[0]
	}
	if c := open("main.go"); c.Wrap {
		t.Fatal("a code tab folds by default")
	}
	if p := open("README.md"); !p.Wrap {
		t.Fatal("a prose tab does not fold by default")
	}
	// The editor reads the same choice, so the two never disagree.
	if st := (&App{}).codeState("main.go", 0, defaultWrap("main.go"), editorBody); st.SoftWrap {
		t.Fatal("the editor folded the code")
	}
}

// TestSourceViewTakesEdits: a file tab is an editor of the file — typing
// and pasting change its text, and the edit keeps the tab open and makes it dirty (⌘S
// writes it back; filesave_test.go covers the write).
func TestSourceViewTakesEdits(t *testing.T) {
	a, tt, path := editorApp(t)
	a.autoSave = "off"
	a.tabs[0].Temp = true
	tt.Frame()
	if !a.tabs[0].Temp {
		t.Fatal("opening a preview without edits kept its tab")
	}
	st := a.tabs[0].Ed
	before := st.Buffer.String()
	tt.Type("X")
	tt.Frame()
	if got := st.Buffer.String(); got == before {
		t.Fatal("typing did not change the file's text")
	}
	if !a.tabs[0].dirty() {
		t.Fatal("an edit did not make the tab dirty")
	}
	if a.tabs[0].Temp {
		t.Fatal("the edited file still has a temporary tab")
	}
	tt.SetClipboard("pasted")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if got := st.Buffer.String(); !strings.Contains(got, "pasted") {
		t.Fatalf("⌘V did not paste into the file: %q", got)
	}
	a.previewFileTab(filepath.Join(filepath.Dir(path), "other.go"), 0)
	if len(a.tabs) != 2 || a.tabs[0].Path != path || a.tabs[0].Ed != st || !a.tabs[0].dirty() || !a.tabs[1].Temp {
		t.Fatalf("opening another preview did not preserve the edited tab: %+v", a.tabs)
	}
}

// A background update rebuilds the page without discarding the active
// editor's selection. Typing still replaces the selected source.
func TestEditorSelectionSurvivesWindowUpdate(t *testing.T) {
	a, tt, _ := editorApp(t)
	tt.Key(ui.Cmd, ui.KeyA)
	a.refresh()
	tt.Frame()
	tt.Type("replacement")
	if got := a.tabs[0].Ed.Buffer.String(); got != "replacement" {
		t.Fatalf("editor lost its selection across a refresh: %q", got)
	}
}
