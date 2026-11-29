// Package shell runs an interactive shell behind a pseudo terminal and keeps
// a line buffer of what it printed, so the window can show a terminal that
// behaves like the real one for ordinary commands.
package shell

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/creack/pty"
)

// Style is the look of a run of text, as the program asked for it with SGR.
type Style struct {
	// Fg is a hex color, or "" for the terminal's own text color.
	Fg      string
	Bold    bool
	Dim     bool
	Reverse bool
}

// Run is text in one style. Runs are what a line is made of.
type Run struct {
	Text  string
	Style Style
}

// Line is one row of the terminal.
type Line struct {
	Runs []Run
}

// Text is the line's characters without any style, for copying.
func (l Line) Text() string {
	var b strings.Builder
	for _, r := range l.Runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

// Term is a shell in a pseudo terminal, with the screen it painted.
type Term struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	f    *os.File
	scr  screen
	cols int
	rows int
	name string
	dir  string

	onOutput  func()
	scheduled bool
	closed    bool
	// ready is set once the shell has painted something. Keys typed before
	// that wait, because the shell flushes pending input as it takes the
	// terminal over.
	ready   bool
	pending []string
}

// Start launches the user's shell in dir. onOutput is called from a timer
// goroutine, at most every 55ms, after the shell printed something.
func Start(dir string, cols, rows int, onOutput func()) (*Term, error) {
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/zsh"
	}
	if _, err := os.Stat(sh); err != nil {
		sh = "/bin/sh"
	}
	cmd := exec.Command(sh, "-l")
	cmd.Dir = dir
	env := os.Environ()
	env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor")
	cmd.Env = env
	f, err := pty.Start(cmd)
	if err != nil {
		return nil, err
	}
	t := &Term{
		cmd:      cmd,
		f:        f,
		cols:     cols,
		rows:     rows,
		name:     strings.TrimPrefix(sh, "/bin/"),
		dir:      dir,
		onOutput: onOutput,
	}
	t.scr.max = 3000
	if cols > 0 && rows > 0 {
		_ = pty.Setsize(f, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	}
	go t.read()
	return t, nil
}

// Name is the shell's program name, as "zsh".
func (t *Term) Name() string { return t.name }

// Dir is the folder the shell started in.
func (t *Term) Dir() string { return t.dir }

// Alive reports whether the shell is still running.
func (t *Term) Alive() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return !t.closed && t.cmd.Process != nil
}

func (t *Term) read() {
	buf := make([]byte, 32*1024)
	for {
		n, err := t.f.Read(buf)
		if n > 0 {
			t.mu.Lock()
			t.scr.write(buf[:n])
			t.ready = true
			waiting := t.pending
			t.pending = nil
			f := t.f
			t.mu.Unlock()
			for _, s := range waiting {
				if f != nil {
					_, _ = f.WriteString(s)
				}
			}
			t.markDirty()
		}
		if err != nil {
			t.mu.Lock()
			t.closed = true
			t.mu.Unlock()
			if t.onOutput != nil {
				t.onOutput()
			}
			return
		}
	}
}

func (t *Term) markDirty() {
	t.mu.Lock()
	if t.scheduled {
		t.mu.Unlock()
		return
	}
	t.scheduled = true
	t.mu.Unlock()
	time.AfterFunc(55*time.Millisecond, func() {
		t.mu.Lock()
		t.scheduled = false
		closed := t.closed
		t.mu.Unlock()
		if t.onOutput != nil && !closed {
			t.onOutput()
		}
	})
}

// Write sends keys, or a whole line, to the shell.
func (t *Term) Write(s string) {
	t.mu.Lock()
	if !t.ready {
		t.pending = append(t.pending, s)
		t.mu.Unlock()
		return
	}
	f := t.f
	closed := t.closed
	t.mu.Unlock()
	if closed || f == nil {
		return
	}
	_, _ = f.WriteString(s)
}

// Run types a command and presses Return.
func (t *Term) Run(cmd string) {
	cmd = strings.TrimRight(cmd, "\r\n")
	t.Write(cmd + "\r")
}

// Interrupt sends Ctrl-C.
func (t *Term) Interrupt() { t.Write("\x03") }

// Resize tells the shell how big the window showing it is.
func (t *Term) Resize(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	t.mu.Lock()
	if cols == t.cols && rows == t.rows {
		t.mu.Unlock()
		return
	}
	t.cols, t.rows = cols, rows
	f := t.f
	t.mu.Unlock()
	if f != nil {
		_ = pty.Setsize(f, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	}
}

// Clear empties the buffer, keeping the shell.
func (t *Term) Clear() {
	t.mu.Lock()
	t.scr.clear()
	t.mu.Unlock()
}

// Snapshot is the buffer as it stands, including the line being written.
func (t *Term) Snapshot() []Line {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Line, 0, len(t.scr.lines)+1)
	out = append(out, t.scr.lines...)
	if line := t.scr.current(); len(line) > 0 {
		out = append(out, Line{Runs: line})
	}
	return out
}

// OpenLine reports whether the last line of Snapshot is still being written:
// the program has not ended it with a newline, so that is where its cursor
// sits. A prompt is the usual case, and the window puts its command line
// there rather than on a row of its own.
func (t *Term) OpenLine() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.scr.cur) > 0
}

// Close ends the shell and the programs it started.
func (t *Term) Close() {
	t.mu.Lock()
	if t.closed && t.f == nil {
		t.mu.Unlock()
		return
	}
	t.closed = true
	f := t.f
	t.f = nil
	pid := 0
	if t.cmd.Process != nil {
		pid = t.cmd.Process.Pid
	}
	t.mu.Unlock()
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = t.cmd.Process.Kill()
	}
	if f != nil {
		_ = f.Close()
	}
}

// cell is one character of the line being written, with its style.
type cell struct {
	ch  rune
	sty Style
}

// screen is the terminal's own state: the finished lines, the line being
// written as cells the cursor can move over, and where the cursor is.
type screen struct {
	lines []Line
	cur   []cell
	col   int
	sty   Style
	max   int
}

func (s *screen) clear() {
	s.lines = nil
	s.cur = nil
	s.col = 0
}

func (s *screen) newline() {
	s.lines = append(s.lines, Line{Runs: runsOf(s.cur)})
	s.cur = nil
	s.col = 0
	if s.max > 0 && len(s.lines) > s.max {
		drop := len(s.lines) - s.max
		s.lines = append([]Line(nil), s.lines[drop:]...)
	}
}

// runsOf folds cells into runs, one per stretch of the same style.
func runsOf(cells []cell) []Run {
	var out []Run
	for _, c := range cells {
		if n := len(out); n > 0 && out[n-1].Style == c.sty {
			out[n-1].Text += string(c.ch)
			continue
		}
		out = append(out, Run{Text: string(c.ch), Style: c.sty})
	}
	return out
}

func (s *screen) add(text string) {
	for _, r := range text {
		if s.col < len(s.cur) {
			s.cur[s.col] = cell{ch: r, sty: s.sty}
		} else {
			s.cur = append(s.cur, cell{ch: r, sty: s.sty})
		}
		s.col++
	}
}

// truncate cuts the line being written to n characters, leaving the rest of
// what it held past the cursor gone.
func (s *screen) truncate(n int) {
	if n < 0 {
		n = 0
	}
	if n < len(s.cur) {
		s.cur = s.cur[:n]
	}
	if s.col > n {
		s.col = n
	}
}

// current is the line being written, as it stands.
func (s *screen) current() []Run {
	if len(s.cur) == 0 {
		return nil
	}
	return runsOf(s.cur)
}

// write feeds bytes from the terminal through a small VT parser: enough of
// it that a shell, a progress bar and colored output read correctly.
func (s *screen) write(p []byte) {
	const (
		ground = iota
		esc
		csi
		osc
		oscEsc
		skipOne
	)
	state := ground
	var params []byte
	for i := 0; i < len(p); {
		r, size := utf8.DecodeRune(p[i:])
		if r == utf8.RuneError && size == 1 {
			// A cut multibyte rune; drop it rather than show a box.
			i++
			continue
		}
		i += size
		switch state {
		case ground:
			switch r {
			case 0x1b:
				state = esc
			case '\r':
				s.col = 0
			case '\n':
				s.newline()
			case '\b':
				if s.col > 0 {
					s.col--
				}
			case '\t':
				n := 8 - s.col%8
				s.add(strings.Repeat(" ", n))
			case '\a':
			default:
				if r < 0x20 {
					continue
				}
				s.add(string(r))
			}
		case esc:
			switch r {
			case '[':
				params = params[:0]
				state = csi
			case ']':
				state = osc
			case '(', ')', '%', '#', '*', '+':
				state = skipOne
			case 'P', '^', '_':
				state = osc
			case '\\':
				state = ground
			default:
				state = ground
			}
		case skipOne:
			state = ground
		case osc:
			if r == '\a' {
				state = ground
			} else if r == 0x1b {
				state = oscEsc
			}
		case oscEsc:
			if r == '\\' {
				state = ground
			} else {
				state = osc
			}
		case csi:
			if r >= 0x40 && r <= 0x7e {
				s.csi(string(params), r)
				params = params[:0]
				state = ground
				continue
			}
			if len(params) < 64 {
				params = append(params, byte(r))
			}
		}
	}
}

// csi applies one control sequence. Cursor movement is taken as a new start
// of the line, which is what redrawn prompts and progress bars rely on; full
// screen programs that address cells are not supported.
func (s *screen) csi(params string, final rune) {
	switch final {
	case 'm':
		s.sgr(params)
	case 'K':
		switch firstNum(params, 0) {
		case 0:
			s.truncate(s.col)
		case 2:
			s.cur = nil
			s.col = 0
		}
	case 'J':
		switch firstNum(params, 0) {
		case 0:
			s.truncate(s.col)
		case 2, 3:
			s.clear()
		}
	case 'G':
		s.col = 0
	case 'H', 'f':
		// Home: a full screen program starting over.
		if len(s.lines) > 0 || len(s.cur) > 0 {
			s.newline()
		}
	case 'L':
		s.newline()
	case 'P':
		s.truncate(s.col)
	}
}

func firstNum(params string, def int) int {
	if params == "" {
		return def
	}
	if i := strings.IndexAny(params, ";:"); i >= 0 {
		params = params[:i]
	}
	n, err := strconv.Atoi(strings.TrimLeft(params, "?"))
	if err != nil {
		return def
	}
	return n
}

// sgr applies a style: colors, bold, dim, reverse.
func (s *screen) sgr(params string) {
	if params == "" || params == "0" {
		s.sty = Style{}
		return
	}
	fields := strings.FieldsFunc(params, func(r rune) bool { return r == ';' || r == ':' })
	nums := make([]int, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			n = 0
		}
		nums = append(nums, n)
	}
	for i := 0; i < len(nums); i++ {
		n := nums[i]
		switch {
		case n == 0:
			s.sty = Style{}
		case n == 1:
			s.sty.Bold = true
		case n == 2:
			s.sty.Dim = true
		case n == 22:
			s.sty.Bold, s.sty.Dim = false, false
		case n == 7:
			s.sty.Reverse = true
		case n == 27:
			s.sty.Reverse = false
		case n == 39:
			s.sty.Fg = ""
		case n >= 30 && n <= 37:
			s.sty.Fg = basic[n-30]
		case n >= 90 && n <= 97:
			s.sty.Fg = bright[n-90]
		case n == 38:
			// 38;5;n or 38;2;r;g;b
			if i+1 < len(nums) && nums[i+1] == 5 && i+2 < len(nums) {
				s.sty.Fg = color256(nums[i+2])
				i += 2
			} else if i+1 < len(nums) && nums[i+1] == 2 && i+4 < len(nums) {
				s.sty.Fg = fmt.Sprintf("#%02x%02x%02x", clamp8(nums[i+2]), clamp8(nums[i+3]), clamp8(nums[i+4]))
				i += 4
			}
		case n == 40:
			if i+1 < len(nums) && nums[i+1] == 5 {
				i += 2
			}
		}
	}
}

func clamp8(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

// basic and bright are the first sixteen ANSI colors, tuned to stay legible
// on the window's white page.
var basic = [8]string{
	"#3c3c41", "#a63a31", "#1f7a4d", "#8a6a1f",
	"#2f6fed", "#7a3fa8", "#0f7b8a", "#8b8b90",
}

var bright = [8]string{
	"#6b6b70", "#c9503f", "#2f9e63", "#b4791c",
	"#4a86f7", "#9a5ac8", "#1a94a6", "#a9a9ae",
}

func color256(n int) string {
	switch {
	case n >= 0 && n < 8:
		return basic[n]
	case n >= 8 && n < 16:
		return bright[n-8]
	case n >= 16 && n <= 231:
		n -= 16
		r, g, b := n/36, (n%36)/6, n%6
		level := func(v int) int {
			if v == 0 {
				return 0
			}
			return 55 + v*40
		}
		return fmt.Sprintf("#%02x%02x%02x", level(r), level(g), level(b))
	case n >= 232 && n <= 255:
		v := 8 + (n-232)*10
		return fmt.Sprintf("#%02x%02x%02x", v, v, v)
	}
	return ""
}
