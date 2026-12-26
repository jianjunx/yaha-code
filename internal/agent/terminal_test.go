package agent

import (
	"io"
	"net"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// The connection keeps terminal tests independent of the user's shell configuration.
func terminalFixture(t *testing.T, text string) *terminal.Terminal {
	t.Helper()
	client, server := net.Pipe()
	term, err := terminal.New(terminal.Options{Conn: client, NoExitMessage: true,
		Font: terminal.Font{Size: 13}, Padding: terminal.Padding{X: 10, Y: 4}, Cursor: terminal.CursorBar})
	if err != nil {
		client.Close()
		server.Close()
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, server) }()
	t.Cleanup(func() { term.Close(); server.Close() })
	term.Feed([]byte(text))
	return term
}

func termApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := New()
	a.cwd = t.TempDir()
	a.conn = ConnReady
	a.themeMode = "light"
	a.termHeight = termDefaultHeight
	a.termOpen = true
	a.terms = []*termTab{{Name: "zsh", Term: terminalFixture(t, "> "), Dir: a.cwd, Hold: true}}
	a.termIndex = 0
	tt := ui.NewTester(a.view, 1180, 820)
	tt.Frame()
	tt.Frame()
	return a, tt
}

func TestShellTakesTheKeyboardWhenItOpens(t *testing.T) {
	a, tt := termApp(t)
	a.termOpen = false
	a.refresh()
	tt.Frame()
	a.toggleTerminal()
	a.refresh()
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("opening the drawer did not focus the terminal")
	}
}

func TestTerminalSpaceMovesCursorImmediately(t *testing.T) {
	a, tt := termApp(t)
	before, ok := tt.TextCaret()
	if !ok {
		t.Fatal("terminal cursor missing")
	}
	a.activeTerm().Term.Feed([]byte("a"))
	tt.Frame()
	letter, _ := tt.TextCaret()
	a.activeTerm().Term.Feed([]byte(" "))
	tt.Frame()
	space, _ := tt.TextCaret()
	if letter.X <= before.X || space.X <= letter.X {
		t.Fatalf("space did not advance cursor: before=%+v letter=%+v space=%+v", before, letter, space)
	}
	if d1, d2 := letter.X-before.X, space.X-letter.X; d1 != d2 {
		t.Fatalf("space occupies %v, letter occupies %v", d2, d1)
	}
}

func TestTerminalMouseSelectionCopiesText(t *testing.T) {
	a, tt := termApp(t)
	a.activeTerm().Term.Feed([]byte("\r\x1b[2Kcopy these words"))
	tt.Frame()
	area, ok := tt.Find("Terminal")
	if !ok {
		t.Fatal("terminal view missing")
	}
	caret, ok := tt.TextCaret()
	if !ok {
		t.Fatal("terminal cursor missing")
	}
	left := area.X + 10
	cell := (caret.X - left) / float32(len("copy these words"))
	y := caret.Y + caret.H/2
	tt.Press(ui.Point{X: left + cell*.1, Y: y}, 0)
	tt.MoveTo(ui.Point{X: left + cell*3.9, Y: y})
	tt.Release(ui.Point{X: left + cell*3.9, Y: y})
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "copy" {
		t.Fatalf("selected text copied as %q", got)
	}
}

func TestShellWaitsForTheWindow(t *testing.T) {
	a, tt := termApp(t)
	tt.SetWindowActive(false)
	a.focusTerm()
	tt.Frame()
	if !a.activeTerm().Hold {
		t.Fatal("focus request lost while window inactive")
	}
	tt.SetWindowActive(true)
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("terminal did not regain focus")
	}
}

func TestShellKeepsTheKeyboardWhenItsPromptArrives(t *testing.T) {
	a, tt := termApp(t)
	a.activeTerm().Term.Feed([]byte("\r\nnew prompt> "))
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("terminal redraw lost keyboard focus")
	}
}

func TestProjectSwitchPreservesTerminalScreen(t *testing.T) {
	a, _ := termApp(t)
	root := a.cwd
	original := a.activeTerm().Term
	original.Feed([]byte("persistent output"))
	other := t.TempDir()
	a.changeProject(other, nil)
	if len(a.terms) != 0 {
		t.Fatal("another project reused the previous terminal")
	}
	a.changeProject(root, nil)
	if tab := a.activeTerm(); tab == nil || tab.Term != original {
		t.Fatal("project terminal was recreated")
	}
	if text := original.Text(); !strings.Contains(text, "persistent output") {
		t.Fatalf("terminal output lost: %q", text)
	}
}

func TestTerminalShortcutUsesTilde(t *testing.T) {
	a, tt := termApp(t)
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	if a.termOpen {
		t.Fatal("Control+backquote did not hide terminal")
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyBackquote)
	if !a.termOpen {
		t.Fatal("Control+tilde did not show terminal")
	}
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("terminal shortcut did not focus terminal")
	}
}

func TestNativeTerminalMenuShortcut(t *testing.T) {
	a, tt := termApp(t)
	previous := mygo.App.Menu()
	t.Cleanup(func() { mygo.App.SetMenu(previous) })
	a.installMenu()
	item := mygo.App.Menu().ItemByID("view.terminal")
	if item == nil || item.Accelerator != "Ctrl+`" {
		t.Fatal("native terminal shortcut must bind the backquote key, not the shifted tilde character")
	}
	item.Click(item, nil)
	tt.Frame()
	if a.termOpen {
		t.Fatal("native menu action did not close terminal")
	}
	item.Click(item, nil)
	tt.Frame()
	if !a.termOpen {
		t.Fatal("native menu action did not open terminal")
	}
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("native menu action did not focus terminal")
	}
}

func TestTerminalKeepsFocusWhenSurroundingContentChanges(t *testing.T) {
	a, tt := termApp(t)
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("initial terminal focus missing")
	}
	a.draft = "Longer draft\nsecond line\nthird line"
	tt.Frame()
	a.activeTerm().Term.Feed([]byte("pwd\r\n/project\r\n> "))
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("terminal output and composer layout lost keyboard focus")
	}
}

func TestTerminalResizeTarget(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", t.TempDir()+"/state.json")
	t.Cleanup(flushState)
	a, tt := termApp(t)
	r, ok := tt.Find("调整终端高度")
	if !ok || r.H < 5 || r.Y != 820-a.termHeight {
		t.Fatalf("resize target %+v, terminal height %v", r, a.termHeight)
	}
	// Grab below the visible hairline, near the end of the hit area.
	p := ui.Point{X: r.Center().X, Y: r.Y + r.H - 1}
	before := a.termHeight
	tt.Press(p, 0)
	tt.Frame()
	p.Y -= 40
	tt.MoveTo(p)
	tt.Frame()
	tt.Release(p)
	tt.Frame()
	if a.termDragging || a.termHeight != before+40 {
		t.Fatalf("dragging=%v, height=%v, want %v", a.termDragging, a.termHeight, before+40)
	}
}
