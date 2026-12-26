package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestTerminalForwardsTypedCharactersAndCompletionToZsh(t *testing.T) {
	dir := t.TempDir()
	launcher := filepath.Join(dir, "shell")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\nexec /bin/zsh -f\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", launcher)
	for _, name := range []string{"candidate-alpha", "candidate-amber"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("RESULT_"+name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	term, err := terminal.New(terminal.Options{Command: []string{"/bin/zsh", "-f"}, Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	text := term.Text
	var tt *ui.Tester
	wait := func(want string) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			if tt != nil {
				tt.Frame()
			}
			if strings.Contains(text(), strings.ReplaceAll(want, "/var/", "/private/var/")) || strings.Contains(text(), want) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("never saw %q in shell output:\n%s", want, text())
	}
	term.Send([]byte("autoload -Uz compinit; compinit -D; zmodload zsh/complist; zstyle ':completion:*' menu select; bindkey '^I' menu-select; PS1='READY> '; print SHELL_READY\r"))
	wait("SHELL_READY\n")
	a := New()
	a.themeMode = "light"
	a.cwd = dir
	a.termOpen = true
	a.conn = ConnReady
	tab := &termTab{Term: term, Dir: dir, Hold: true}
	a.terms = []*termTab{tab}
	a.termIndex = 0
	tt = ui.NewTester(a.view, 1180, 820)
	tt.Frame()
	if err := tt.Click("Terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Type("p")
	tt.Type("w")
	tt.Type("d")
	tt.Key(0, ui.KeyEnter)
	wait(dir + "\n")
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("command completion lost terminal keyboard focus")
	}
	if strings.Contains(text(), "command not found") {
		t.Fatalf("characters were lost: %s", text())
	}
	tt.Type("cat candidate-")
	tt.Key(0, ui.KeyTab)
	wait("candidate-alpha")
	wait("candidate-amber")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	wait("RESULT_candidate-")
	tt.Key(ui.Ctrl, ui.KeyC)
}
