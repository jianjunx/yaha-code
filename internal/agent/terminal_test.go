package agent

import (
	"testing"

	"my-codex/internal/shell"

	"github.com/egoist/mygo/ui"
)

// termApp is a window whose drawer holds one shell that has printed a
// prompt and left it open, as a real one does while it waits for a command.
func termApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := New()
	// The folder has to exist here: opening the drawer with the one on
	// screen still shell-less starts a shell in it.
	a.cwd = t.TempDir()
	a.conn = ConnReady
	a.themeMode = "light"
	a.termHeight = termDefaultHeight
	a.termOpen = true
	term := &termTab{
		Name: "zsh",
		Open: true,
		Lines: []shell.Line{
			{Runs: []shell.Run{
				{Text: "➜ ", Style: shell.Style{Fg: "#1f7a4d", Bold: true}},
				{Text: "my-codex ", Style: shell.Style{Fg: "#2f6fed", Bold: true}},
			}},
		},
	}
	term.List.FollowEnd = true
	a.terms = []*termTab{term}
	a.termIndex = 0
	tt := ui.NewTester(a.view, 1180, 820)
	tt.Frame()
	tt.Frame()
	return a, tt
}

// TestShellTakesTheKeyboardWhenItOpens: a drawer that comes forward has the
// cursor blinking in it, and typing lands there without a click first.
func TestShellTakesTheKeyboardWhenItOpens(t *testing.T) {
	a, tt := termApp(t)
	a.termOpen = false
	a.toggleTerminal()
	tt.Frame()
	tt.Frame()

	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("opening the drawer did not focus the command line")
	}
	tt.Type("ls")
	tt.Frame()
	if got := a.activeTerm().Input; got != "ls" {
		t.Fatalf("typed into the session: got %q", got)
	}
}

// TestShellCursorSitsOnItsPrompt: the command line shares the row the shell
// left open, so the cursor is where a terminal's would be — after the
// prompt, not on a row of its own below it.
func TestShellCursorSitsOnItsPrompt(t *testing.T) {
	a, tt := termApp(t)
	a.focusTerm()
	tt.Frame()
	tt.Frame()

	caret, ok := tt.TextCaret()
	if !ok {
		t.Fatal("no caret: the command line is not focused")
	}
	prompt, ok := tt.Find("➜")
	if !ok {
		t.Fatalf("prompt not drawn: %v", tt.Texts())
	}
	if caret.Y < prompt.Y || caret.Y > prompt.Y+prompt.H {
		t.Fatalf("caret on another row: caret y=%v..%v, prompt y=%v..%v",
			caret.Y, caret.Y+caret.H, prompt.Y, prompt.Y+prompt.H)
	}
	if caret.X < prompt.X+prompt.W {
		t.Fatalf("caret before the prompt: x=%v, prompt ends at %v",
			caret.X, prompt.X+prompt.W)
	}
}

// TestShellWaitsForTheWindow: a system dialog over the window at launch can
// swallow the focus the drawer asked for, so the ask is kept until the
// window can take the keyboard — and dropped then, not held forever.
func TestShellWaitsForTheWindow(t *testing.T) {
	a, tt := termApp(t)
	tt.SetWindowActive(false)
	a.focusTerm()
	tt.Frame()
	tt.Frame()
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("took the keyboard while another window had it")
	}

	tt.SetWindowActive(true)
	tt.Frame()
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("did not take the keyboard when the window came back")
	}
	if t2 := a.activeTerm(); !t2.Hold {
		t.Fatal("the drawer lost its claim on the keyboard")
	}
}

// TestShellKeepsTheKeyboardWhenItsPromptArrives: the shell prints its prompt
// a beat after the drawer opens, which adds a row above the command line —
// the drawer must not go deaf when the list shifts under it.
func TestShellKeepsTheKeyboardWhenItsPromptArrives(t *testing.T) {
	a, tt := termApp(t)
	term := a.activeTerm()
	term.Lines, term.Open = nil, false
	a.focusTerm()
	tt.Frame()
	tt.Frame()

	// The prompt lands, so the command line moves from the only row to the
	// second one.
	term.Lines = []shell.Line{{Runs: []shell.Run{
		{Text: "➜ ", Style: shell.Style{Fg: "#1f7a4d"}},
		{Text: "my-codex ", Style: shell.Style{Fg: "#2f6fed"}},
	}}}
	term.Open = true
	tt.Frame()
	tt.Frame()

	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("the prompt took the keyboard away")
	}
	tt.Type("ls")
	tt.Frame()
	if got := term.Input; got != "ls" {
		t.Fatalf("typing went nowhere: got %q", got)
	}
}
