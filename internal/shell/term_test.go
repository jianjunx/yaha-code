package shell

import (
	"strings"
	"testing"
	"time"
)

func TestScreenPrompt(t *testing.T) {
	var s screen
	s.max = 100
	// What zsh paints before the prompt: a partial-line marker, padding, then
	// the prompt itself, with an erase of everything below it.
	s.write([]byte("\x1b[1m\x1b[7m%\x1b[27m\x1b[1m\x1b[0m                    \r \r"))
	s.write([]byte("\r\x1b[0m\x1b[27m\x1b[24m\x1b[J\x1b[32m\x1b[1m➜ \x1b[34mmy-codex \x1b[39m\x1b[0m\x1b[K"))
	lines := s.lines
	if line := s.current(); len(line) > 0 {
		lines = append(lines, Line{Runs: line})
	}
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
	if got := lines[0].Text(); got != "➜ my-codex " {
		t.Fatalf("prompt %q", got)
	}
	if cur := s.current(); len(cur) == 0 || cur[0].Style.Fg == "" {
		t.Fatalf("prompt lost its color: %+v", s.cur)
	}
}

func TestScreenOverwrite(t *testing.T) {
	var s screen
	s.write([]byte("downloading 40%\rdownloading 100%\n"))
	if len(s.lines) != 1 || s.lines[0].Text() != "downloading 100%" {
		t.Fatalf("got %q", s.lines[0].Text())
	}
}

func TestScreenBackspace(t *testing.T) {
	var s screen
	s.write([]byte("abc\b\bX\n"))
	if got := s.lines[0].Text(); got != "aXc" {
		t.Fatalf("got %q", got)
	}
}

func TestScreenTitleAndTabs(t *testing.T) {
	var s screen
	s.write([]byte("\x1b]2;jj@host:~/code\x07\x1b]7;file:///tmp\x1b\\a\tb\n"))
	if got := s.lines[0].Text(); got != "a       b" {
		t.Fatalf("got %q", got)
	}
}

func TestScreenStyleRuns(t *testing.T) {
	var s screen
	s.write([]byte("\x1b[31mred\x1b[0m plain\n"))
	runs := s.lines[0].Runs
	if len(runs) != 2 {
		t.Fatalf("want 2 runs, got %d: %+v", len(runs), runs)
	}
	if runs[0].Text != "red" || runs[0].Style.Fg != "#a63a31" {
		t.Fatalf("first run %+v", runs[0])
	}
	if runs[1].Text != " plain" || runs[1].Style.Fg != "" {
		t.Fatalf("second run %+v", runs[1])
	}
}

func TestScreenClear(t *testing.T) {
	var s screen
	s.write([]byte("one\ntwo\n\x1b[2Jthree\n"))
	lines := s.lines
	if line := s.current(); len(line) > 0 {
		lines = append(lines, Line{Runs: line})
	}
	if len(lines) != 1 || lines[0].Text() != "three" {
		t.Fatalf("got %d lines: %+v", len(lines), lines)
	}
}

// TestTermLive runs a real shell; it is opt-in because it starts a process.
//
//	MYCODEX_TERM=1 go test ./internal/shell -run TestTermLive -v
func TestTermLive(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	done := make(chan struct{}, 1)
	term, err := Start("/tmp", 100, 30, func() {
		select {
		case done <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer term.Close()
	term.Run("echo hello-from-test")
	deadline := time.After(6 * time.Second)
	for {
		for _, line := range term.Snapshot() {
			if strings.Contains(line.Text(), "hello-from-test") {
				return
			}
		}
		select {
		case <-done:
		case <-deadline:
			var all []string
			for _, line := range term.Snapshot() {
				all = append(all, line.Text())
			}
			t.Fatalf("never saw the echo; buffer:\n%s", strings.Join(all, "\n"))
		}
	}
}

// TestOpenLineFollowsTheNewline keeps the window honest about where the
// shell's cursor sits: a line the program has not ended is still open, and
// that is the line the command line shares.
func TestOpenLineFollowsTheNewline(t *testing.T) {
	tm := &Term{}
	if tm.OpenLine() {
		t.Fatal("a fresh term has no open line")
	}
	tm.scr.write([]byte("\x1b[32m➜ \x1b[34mmy-codex "))
	if !tm.OpenLine() {
		t.Fatal("a prompt without a newline leaves its line open")
	}
	if got := tm.Snapshot(); len(got) != 1 || got[0].Text() != "➜ my-codex " {
		t.Fatalf("snapshot %+v", got)
	}
	tm.scr.write([]byte("ls\r\n"))
	if tm.OpenLine() {
		t.Fatal("a newline ended the line")
	}
}
