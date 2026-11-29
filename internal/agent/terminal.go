package agent

import (
	"strings"

	"os"

	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/shell"

	"github.com/egoist/mygo/ui"
)

// The drawer's height is one of the things a launch restores, so its
// limits live here rather than as numbers in the drag.
const (
	termMinHeight     float32 = 120
	termMaxHeight     float32 = 620
	termDefaultHeight float32 = 250
)

// termTab is one shell in the drawer. The drawer keeps several — a tab
// strip of its own, like an editor's — and draws only the one on screen.
type termTab struct {
	Name   string
	Term   *shell.Term
	Lines  []shell.Line
	List   ui.ListState
	Input  string
	Hist   []string
	HistAt int
	Dir    string
	// Open says the shell's last line is still being written, so the
	// command line goes after it on the same row, where the shell's cursor
	// is, instead of on a row of its own.
	Open bool
	// Hold is the drawer's claim on the keyboard: while nothing else takes
	// text, the command line keeps the cursor — even when the screen is
	// rebuilt under it as output arrives.
	Hold bool
}

// activeTerm is the tab on screen, or nil.
func (a *App) activeTerm() *termTab {
	if a.termIndex >= 0 && a.termIndex < len(a.terms) {
		return a.terms[a.termIndex]
	}
	return nil
}

// toggleTerminal opens or closes the terminal under the conversation.
func (a *App) toggleTerminal() {
	a.termOpen = !a.termOpen
	if a.termOpen {
		a.ensureTerm()
		// The drawer came forward: the cursor blinks in it, ready to type.
		a.focusTerm()
	}
	a.saveState()
}

// ensureTerm makes sure the tab on screen has a live shell in the working
// folder, starting the first one when the drawer has none.
func (a *App) ensureTerm() {
	if len(a.terms) == 0 {
		a.newTerm()
		return
	}
	root := a.workdir()
	t := a.activeTerm()
	if t == nil {
		a.termIndex = 0
		t = a.terms[0]
	}
	if t.Term != nil && t.Term.Dir() == root && t.Term.Alive() {
		return
	}
	a.startTerm(t, root)
}

// newTerm adds a shell beside the ones already open, and shows it.
func (a *App) newTerm() {
	for _, old := range a.terms {
		old.Hold = false
	}
	t := &termTab{Name: "zsh"}
	t.List.FollowEnd = true
	t.Hold = true
	a.terms = append(a.terms, t)
	a.termIndex = len(a.terms) - 1
	a.termOpen = true
	a.startTerm(t, a.workdir())
	a.saveState()
}

// closeTerm ends one shell and its tab, showing a neighbour.
func (a *App) closeTerm(i int) {
	if i < 0 || i >= len(a.terms) {
		return
	}
	a.guardClick()
	t := a.terms[i]
	if t.Term != nil {
		t.Term.Close()
	}
	a.terms = append(a.terms[:i], a.terms[i+1:]...)
	switch {
	case len(a.terms) == 0:
		a.termIndex = -1
		a.termOpen = false
	case i < a.termIndex:
		a.termIndex--
	case i == a.termIndex:
		a.termIndex = min(i, len(a.terms)-1)
	}
	if a.termOpen && a.terms[a.termIndex].Term == nil {
		a.startTerm(a.terms[a.termIndex], a.workdir())
	}
	a.saveState()
}

// startTerm puts a shell in a tab, replacing whatever it ran before.
func (a *App) startTerm(t *termTab, dir string) {
	if t.Term != nil {
		t.Term.Close()
		t.Term = nil
	}
	term, err := shell.Start(dir, 100, 26, func() {
		a.update(func() { a.syncTerm(t) })
	})
	if err != nil {
		a.setNotice("终端启动失败：" + err.Error())
		t.Term = nil
		if a.activeTerm() == t {
			a.termOpen = false
		}
		a.saveState()
		return
	}
	t.Term = term
	t.Dir = dir
	if name := term.Name(); name != "" {
		t.Name = name
	}
	a.syncTerm(t)
}

func (a *App) restartTerm() {
	if t := a.activeTerm(); t != nil {
		t.Lines, t.Open = nil, false
		a.startTerm(t, a.workdir())
		a.focusTerm()
	}
}

// syncTerm takes a shell's buffer for the next build.
func (a *App) syncTerm(t *termTab) {
	if t == nil || t.Term == nil {
		return
	}
	t.Lines = t.Term.Snapshot()
	t.Open = t.Term.OpenLine()
}

// runTerm types a command into the shell on screen.
func (a *App) runTerm(cmd string) {
	t := a.activeTerm()
	if t == nil || t.Term == nil {
		return
	}
	cmd = strings.TrimSpace(cmd)
	if cmd != "" {
		t.Hist = append(t.Hist, cmd)
		if len(t.Hist) > 100 {
			t.Hist = t.Hist[len(t.Hist)-100:]
		}
	}
	t.HistAt = len(t.Hist)
	t.Term.Run(cmd)
	t.Input = ""
}

// termRecall walks the command history, as the arrows do in a shell.
func (a *App) termRecall(delta int) string {
	t := a.activeTerm()
	if t == nil || len(t.Hist) == 0 {
		return ""
	}
	at := t.HistAt + delta
	if at < 0 {
		at = 0
	}
	if at > len(t.Hist) {
		at = len(t.Hist)
	}
	t.HistAt = at
	if at == len(t.Hist) {
		return ""
	}
	return t.Hist[at]
}

func (a *App) clearTerm() {
	if t := a.activeTerm(); t != nil {
		if t.Term != nil {
			t.Term.Clear()
		}
		t.Lines, t.Open = nil, false
	}
}

func (a *App) interruptTerm() {
	if t := a.activeTerm(); t != nil && t.Term != nil {
		t.Term.Interrupt()
	}
}

func (a *App) copyTerm() {
	t := a.activeTerm()
	var b strings.Builder
	if t != nil {
		for _, line := range t.Lines {
			b.WriteString(line.Text())
			b.WriteString("\n")
		}
	}
	if b.Len() == 0 {
		a.setNotice("终端还没有输出")
		return
	}
	if err := a.clipboard(b.String()); err != nil {
		a.setNotice("复制失败：" + err.Error())
		return
	}
	a.setNotice("已复制终端输出")
}

// terminalDrawer is the shell under the conversation: a grip, its tabs, and
// the screen. The command line is the last row of the screen, right under
// the prompt the shell printed, so typing happens where the cursor looks
// like it is.
func (a *App) terminalDrawer(c *ui.Context) {
	if len(a.terms) == 0 || a.activeTerm() == nil {
		a.ensureTerm()
	}
	// A short window gets a shorter drawer than the one it remembers, but
	// the remembered height is not overwritten: growing the window brings
	// it back.
	height := a.termHeight
	if _, h := c.Size(); h > 0 {
		if max := h - 240; height > max && max > termMinHeight {
			height = max
		}
	}
	ui.Column(c).FillWidth().Height(height).MinHeight(height).Shrink(0).Clip().
		Background(design.TermBg).Children(func() {
		a.termGrip(c)
		a.termBar(c)
		a.termScreen(c)
	})
}

func (a *App) termGrip(c *ui.Context) {
	grip := ui.Box(c).Height(5).FillWidth().Cursor(ui.CursorResizeRow).Background(design.TermLine)
	if grip.Hovered() || grip.Dragging() {
		grip.Background(design.Accent)
	}
	if _, dy, held := grip.Dragged(); held {
		a.termDragging = true
		if dy != 0 {
			a.termHeight = min(max(a.termHeight-dy, termMinHeight), termMaxHeight)
		}
	} else if a.termDragging {
		// The drag is over: the height is written once, not every frame.
		a.termDragging = false
		a.saveState()
	}
	grip.Label("调整终端高度")
}

// termBar is the drawer's own tab strip: one chip per shell, a plus, and
// the button that folds the drawer away.
func (a *App) termBar(c *ui.Context) {
	ui.Row(c).Height(33).Padding(0, 6, 0, 7).Gap(2).AlignItems(ui.Center).
		Background(design.TermBar).BorderWidth(0, 0, 1, 0).BorderColor(design.TermLine).
		Children(func() {
			for i := range a.terms {
				a.termTabItem(c, i)
			}
			kit.IconButtonSized(c, kit.Plus, 22, 12, design.TermInk2, "新建终端", a.newTerm)
			ui.Spacer(c).Grow(1)
			kit.IconButtonSized(c, kit.X, 22, 12, design.TermInk2, "收起终端  ⌘J", a.toggleTerminal)
		})
}

// termTabItem is one shell's chip: its name, a close button once the
// pointer is on it, and a menu of what the bar no longer shows as buttons.
func (a *App) termTabItem(c *ui.Context, i int) {
	t := a.terms[i]
	active := i == a.termIndex
	btn := ui.ButtonBase(c).Height(24).PaddingX(7).Gap(6).Radius(design.RadiusChip).
		Shrink(0).MaxWidth(180).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	if active {
		btn.Background(design.TermTab).Border(1, design.TermLine)
	} else {
		hoverSurface(btn, ui.Transparent, design.TermHover, design.TermHover)
	}
	btn.Children(func() {
		ink := design.TermInk2
		if active {
			ink = design.TermInk
		}
		ui.Icon(c, kit.Terminal).FontSize(11).TextColor(ink)
		ui.Text(c, t.Name).Font(design.Mono).FontSize(10.5).TextColor(ink).
			SingleLine().Ellipsis("…").MaxWidth(120)
		slot := ui.Row(c).Width(16).Height(16).Justify(ui.Center).AlignItems(ui.Center)
		if active || btn.Hovered() {
			slot.Children(func() {
				kit.IconButtonSized(c, kit.X, 16, 8, design.TermInk2, "关闭终端", func() {
					a.closeTerm(i)
				})
			})
		}
	})
	btn.Label("终端 " + t.Name)
	btn.Tooltip(shortPath(t.Dir))
	btn.OnClick(func() {
		if a.clickGuarded() {
			return
		}
		a.termIndex = i
		a.focusTerm()
	})
	btn.PopoverMenu(func(m *ui.Menu) {
		if m.Item("新建终端").Chosen() {
			a.newTerm()
		}
		if m.Item("清屏").Chosen() {
			a.termIndex = i
			a.clearTerm()
		}
		if m.Item("复制输出").Chosen() {
			a.termIndex = i
			a.copyTerm()
		}
		if m.Item("中断（Ctrl-C）").Chosen() {
			a.termIndex = i
			a.interruptTerm()
		}
		if m.Item("重启终端").Chosen() {
			a.termIndex = i
			a.restartTerm()
		}
		m.Separator()
		if m.Item("关闭终端").Chosen() {
			a.closeTerm(i)
		}
	})
}

func (a *App) termScreen(c *ui.Context) {
	t := a.activeTerm()
	if t == nil {
		return
	}
	// Tell the shell how wide the panel is, so it wraps as it should.
	if t.Term != nil {
		w, _ := c.Size()
		cols := int((w - a.sideW - a.sideWidth(c) - 28) / 7.0)
		rows := int((a.termHeight - 78) / 15)
		t.Term.Resize(cols, rows)
	}
	t.List.FollowEnd = true
	// The command line is the list's last row, so it sits where the shell
	// last printed instead of floating at the bottom of a tall empty box —
	// and when the shell left a line open (a prompt), it shares that row,
	// right after the point the shell's own cursor is at.
	count := len(t.Lines)
	if !t.Open {
		count++
	}
	list := ui.List(c, &t.List, count, func(i int) {
		if i == len(t.Lines) {
			a.termPrompt(c, t)
			return
		}
		last := t.Open && i == len(t.Lines)-1
		a.termLine(c, t, t.Lines[i], last)
	}).Height(0).Grow(1).Background(design.TermBg).
		Padding(3, 8, 0, 10).Gap(0).Justify(ui.Start)
	list.OnClick(func() { t.Hold = true })
}

func (a *App) termLine(c *ui.Context, t *termTab, line shell.Line, tail bool) {
	row := ui.Row(c).FillWidth().Gap(0).AlignItems(ui.Center)
	if tail {
		row.Height(19)
	}
	row.Children(func() {
		if len(line.Runs) == 0 {
			ui.Text(c, " ").Font("monospace").FontSize(11.2).NoWrap()
		} else {
			for _, run := range carrySpaces(line.Runs) {
				text := ui.Text(c, run.Text).Font(design.Mono).FontSize(11.2).NoWrap().
					TextColor(termColor(run.Style))
				if run.Style.Bold {
					text.FontWeight(600)
				}
				if run.Style.Dim {
					text.Opacity(0.7)
				}
			}
		}
		if tail {
			// The prompt ends with a space the text layout drops; keep the
			// cursor off the glyph it follows.
			ui.Box(c).Width(6)
			a.termField(c, t, 19)
		}
	})
}

// carrySpaces moves the spaces a run ends with onto the run that follows, so
// a prompt's trailing space is not lost to the text layout.
func carrySpaces(runs []shell.Run) []shell.Run {
	out := make([]shell.Run, 0, len(runs))
	carry := ""
	for _, r := range runs {
		text := carry + r.Text
		carry = ""
		trimmed := strings.TrimRight(text, " ")
		if trimmed == "" {
			carry = text
			continue
		}
		carry = text[len(trimmed):]
		out = append(out, shell.Run{Text: trimmed, Style: r.Style})
	}
	return out
}

// termPrompt is the command line on a row of its own, for when the shell
// ended its last line: the cursor then belongs on a fresh row, as it would
// in a terminal.
func (a *App) termPrompt(c *ui.Context, t *termTab) {
	row := ui.Row(c).FillWidth().Height(19).AlignItems(ui.Center)
	row.Children(func() {
		a.termField(c, t, 19)
	})
}

// termField is the bare input of the command line: the terminal's own type,
// no frame around it, so the drawer shows one continuous sheet of text. It
// takes the keyboard whenever the drawer opens or its tab comes forward.
func (a *App) termField(c *ui.Context, t *termTab, height float32) {
	if t == nil {
		return
	}
	field := ui.TextInputBase(c, &t.Input).Font(design.Mono).FontSize(11.2).
		TextColor(design.TermInk).Grow(1).Height(height).
		Background(ui.Transparent).BorderWidth(0).Padding(0)
	field.OnTextKey(func(k ui.TextKey) bool {
		switch k.Key {
		case ui.KeyEnter:
			cmd := k.Text()
			k.SetText("")
			a.runTerm(cmd)
			return true
		case ui.KeyUp:
			k.SetText(a.termRecall(-1))
			return true
		case ui.KeyDown:
			k.SetText(a.termRecall(1))
			return true
		case ui.KeyC:
			if k.Mods&ui.Ctrl != 0 && k.Text() == "" {
				a.interruptTerm()
				return true
			}
		}
		return false
	})
	// The keyboard goes to the drawer as soon as the window can take it —
	// and comes back to it if a rebuild took it away while output arrived.
	// It never takes the keyboard from something that takes text (the
	// conversation's input, an open editor), so clicking there still works.
	// A source editor is read-only, so it does not "take text"; yield to it
	// explicitly while its tab is on screen, or the two would fight over
	// the focus every frame.
	if t.Hold && c.WindowActive() && !field.Focused() && !c.FocusTakesText() && !a.codeTabActive() {
		field.Focus()
	}
}

// focusTerm asks the shell on screen for the keyboard: the cursor blinks
// where the command goes, and typing works without a click first.
func (a *App) focusTerm() {
	for i, t := range a.terms {
		t.Hold = i == a.termIndex
	}
}

// termColor is a run's ink. The shell reads SGR from the program, and the
// sixteen basic colors it names are tuned for a light ground; on the dark
// drawer they are mapped to their bright counterparts so red stays red and
// readable. A true-color run is left as the program asked.
func termColor(s shell.Style) ui.Color {
	if s.Fg == "" {
		return design.TermInk
	}
	if design.DarkMode() {
		if to, ok := termDarkFg[s.Fg]; ok {
			return ui.Hex(to)
		}
	}
	return ui.Hex(s.Fg)
}

// termDarkFg maps the shell's light-ground ANSI colors to the dark drawer's.
var termDarkFg = map[string]string{
	"#3c3c41": "#cdd2d8",
	"#a63a31": "#e88b84",
	"#1f7a4d": "#7ccf9b",
	"#8a6a1f": "#e0c07e",
	"#2f6fed": "#7fb0ff",
	"#7a3fa8": "#c7a3f5",
	"#0f7b8a": "#62cdd6",
	"#8b8b90": "#a3a8ae",
	"#6b6b70": "#d7dce2",
	"#c9503f": "#f3a199",
	"#2f9e63": "#a8e0b6",
	"#b4791c": "#eed3a3",
	"#4a86f7": "#9dc1ff",
	"#9a5ac8": "#d9b8ff",
	"#1a94a6": "#8fe0e8",
	"#a9a9ae": "#c9ced4",
}

// shortPath folds the home folder away, as a prompt does with ~.
func shortPath(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(path, home) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}
