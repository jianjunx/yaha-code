package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	termMinHeight     float32 = 120
	termMaxHeight     float32 = 620
	termDefaultHeight float32 = 250
)

type termTab struct {
	Name       string
	Term       *terminal.Terminal
	Dir        string
	Hold       bool
	view       ui.Element
	themeDark  bool
	themeReady bool
}

func (a *App) activeTerm() *termTab {
	if a.termIndex >= 0 && a.termIndex < len(a.terms) {
		return a.terms[a.termIndex]
	}
	return nil
}

func (a *App) toggleTerminal() {
	a.termOpen = !a.termOpen
	if a.termOpen {
		a.ensureTerm()
		a.focusTerm()
	}
	a.saveState()
	a.live.terminal.refresh()
}

func terminalAlive(term *terminal.Terminal) bool {
	if term == nil {
		return false
	}
	select {
	case <-term.Done():
		return false
	default:
		return true
	}
}

func (a *App) ensureTerm() {
	if len(a.terms) == 0 {
		a.newTerm()
		return
	}
	tab := a.activeTerm()
	if tab == nil {
		a.termIndex = 0
		tab = a.terms[0]
	}
	if terminalAlive(tab.Term) {
		return
	}
	a.startTerm(tab, a.workdir())
}

func (a *App) newTerm() {
	for _, old := range a.terms {
		old.Hold = false
	}
	tab := &termTab{Hold: true}
	a.terms = append(a.terms, tab)
	a.termIndex = len(a.terms) - 1
	a.termOpen = true
	a.startTerm(tab, a.workdir())
	a.saveState()
}

func (a *App) closeTerm(index int) {
	if index < 0 || index >= len(a.terms) {
		return
	}
	a.guardClick()
	tab := a.terms[index]
	if tab.Term != nil {
		_ = tab.Term.Close()
	}
	a.terms = append(a.terms[:index], a.terms[index+1:]...)
	switch {
	case len(a.terms) == 0:
		a.termIndex = -1
		a.termOpen = false
	case index < a.termIndex:
		a.termIndex--
	case index == a.termIndex:
		a.termIndex = min(index, len(a.terms)-1)
	}
	if a.termOpen {
		a.focusTerm()
	}
	a.saveState()
}

func (a *App) startTerm(tab *termTab, root string) {
	if tab.Term != nil {
		_ = tab.Term.Close()
		tab.Term = nil
	}
	tab.themeReady = false
	var command []string
	if runtime.GOOS == "windows" {
		for _, name := range []string{"pwsh.exe", "powershell.exe", os.Getenv("COMSPEC"), "cmd.exe"} {
			if path, err := exec.LookPath(name); name != "" && err == nil {
				command = []string{path}
				break
			}
		}
	}
	term, err := terminal.New(terminal.Options{
		Command: command,
		Dir:     root, ShellIntegration: true,
		// The plugin keeps 10MB of output above the screen by default;
		// that is a long scrollback no one reads, times every terminal of
		// every project still open. 4MB is some 40k lines.
		Scrollback: 4 << 20,
		Font:       terminal.Font{Family: design.Mono, Size: 13},
		Padding:    terminal.Padding{X: 10, Y: 4},
		Cursor:     terminal.CursorBar,
		OnExit:     func(int) { a.post(func() { a.live.terminal.refresh() }) },
	})
	if err != nil {
		a.setNotice("终端启动失败：" + err.Error())
		return
	}
	tab.Term, tab.Dir = term, root
	tab.Name = filepath.Base(os.Getenv("SHELL"))
	if len(command) > 0 {
		tab.Name = filepath.Base(command[0])
	}
	if tab.Name == "." || tab.Name == "" {
		tab.Name = "shell"
	}
}

func (a *App) restartTerm() {
	if tab := a.activeTerm(); tab != nil {
		a.startTerm(tab, a.workdir())
		a.focusTerm()
	}
}

func (a *App) clearTerm() {
	if tab := a.activeTerm(); tab != nil && tab.Term != nil {
		tab.Term.ClearScreen()
		tab.Term.ClearScrollback()
	}
}

func (a *App) interruptTerm() {
	if tab := a.activeTerm(); tab != nil && tab.Term != nil {
		tab.Term.Send([]byte{3})
	}
}

func (a *App) copyTerm() {
	tab := a.activeTerm()
	if tab == nil || tab.Term == nil {
		return
	}
	if err := a.clipboard(tab.Term.Text()); err != nil {
		a.setNotice("复制失败：" + err.Error())
	}
}

// terminalDrawer is the shell under the conversation: a grip, its tabs, and
// the screen. The command line is the last row of the screen, right under
// the prompt the shell printed, so typing happens where the cursor looks
// like it is.
func (a *App) terminalDrawer() {
	c := ui.Current()
	if len(a.terms) == 0 || a.activeTerm() == nil {
		a.ensureTerm()
	}
	// A short window gets a shorter drawer than the one it remembers, but
	// the remembered height is not overwritten: growing the window brings
	// it back.
	height := a.termHeight
	if h := c.Size().Peek().Height; h > 0 {
		if max := h - 240; height > max && max > termMinHeight {
			height = max
		}
	}
	size := ui.NewSignal(height)
	ui.Column().Key("terminal-drawer").Style(s.Width(s.Fill), s.Height(size), s.MinHeight(size), s.NoShrink(true), s.Overflow(s.Clip), s.Background(design.TermBg)).Children(func() {
		a.termBar()
		a.termScreen()
		a.termGrip(size)
	})
}

func (a *App) termGrip(size *ui.Signal[float32]) {
	// Keep the full resize target over the top of the terminal bar, but
	// paint only a hairline so it cannot be mistaken for a scrollbar.
	grip := ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Height(5), s.Width(s.Fill), s.Cursor(s.CursorResizeRow),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(design.TermLine),
		s.Hover(s.BorderColor(design.Accent)), s.Pressed(s.BorderColor(design.Accent)))
	var start, height float32
	grip.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			start, height = ev.Window.Y, size.Peek()
			a.termDragging = true
		case ui.PointerMove:
			if a.termDragging {
				a.termHeight = min(max(height+start-ev.Window.Y, termMinHeight), termMaxHeight)
				size.Set(a.termHeight)
			}
		case ui.PointerRelease, ui.PointerCancel:
			if a.termDragging {
				a.termDragging = false
				a.saveState()
			}
		}
	})
	grip.Label("调整终端高度")
}

// termBar is the drawer's own tab strip: one chip per shell, a plus, and
// the button that folds the drawer away.
func (a *App) termBar() {
	ui.Row().Style(s.Height(33), s.Padding(0, 6, 0, 7), s.Gap(2), s.Align(s.Center), s.Background(design.TermBar), s.BorderColor(design.TermLine), s.BorderWidth(0, 0, 1, 0)).
		Children(func() {
			for i := range a.terms {
				a.termTabItem(i)
			}
			kit.IconButtonSized(kit.Plus, 22, 14, design.TermInk2, "新建终端", a.live.terminal.action(a.newTerm))
			ui.Spacer().Style(s.Grow(1))
			kit.IconButtonSized(kit.X, 22, 14, design.TermInk2, "收起终端  ⌃`", a.toggleTerminal)
		})
}

// termTabItem is one shell's chip: its name, a close button once the
// pointer is on it, and a menu of what the bar no longer shows as buttons.
func (a *App) termTabItem(i int) {
	t := a.terms[i]
	active := i == a.termIndex
	btn := ui.ButtonBase().Style(s.Height(24), s.Padding(0, 7, 0, 7), s.Gap(6), s.Radius(design.RadiusChip), s.NoShrink(true), s.MaxWidth(180), s.Cursor(s.CursorPointer), s.Align(s.Center))
	if active {
		btn.Style(s.Background(design.TermTab), s.BorderWidth(1), s.BorderColor(design.TermLine))
	} else {
		hoverSurface(btn, s.Transparent, design.TermHover, design.TermHover)
	}
	btn.Children(func() {
		ink := design.TermInk2
		if active {
			ink = design.TermInk
		}
		ui.Icon(kit.Terminal).Style(s.FontSize(13), s.Margin(0, -1), s.TextColor(ink))
		ui.Text(t.Name).Style(s.Font(design.Mono), s.FontSize(10.5), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"), s.MaxWidth(120))
		slot := ui.Row().Style(s.Width(16), s.Height(16), s.Justify(s.Center), s.Align(s.Center))
		hover := ui.NewSignal(false)
		btn.OnHover(hover.Set)
		slot.Children(func() {
			ui.Show(func() bool { return active || hover.Get() }, func() {
				kit.IconButtonSized(kit.X, 16, 12, design.TermInk2, "关闭终端", a.live.terminal.action(func() {
					a.closeTerm(i)
				}))
			})
		})
	})
	btn.Label("终端 " + t.Name)
	btn.Tooltip(shortPath(t.Dir))
	btn.OnClick(a.live.terminal.action(func() {
		if a.clickGuarded() {
			return
		}
		a.termIndex = i
		a.focusTerm()
	}))
	btn.PopoverMenu(func(m *ui.Menu) {
		m.Item("新建终端").OnClick(a.live.terminal.action(func() {
			a.newTerm()
		}))
		m.Item("清屏").OnClick(a.live.terminal.action(func() {
			a.termIndex = i
			a.clearTerm()
		}))
		m.Item("复制输出").OnClick(a.live.terminal.action(func() {
			a.termIndex = i
			a.copyTerm()
		}))
		m.Item("中断（Ctrl-C）").OnClick(a.live.terminal.action(func() {
			a.termIndex = i
			a.interruptTerm()
		}))
		m.Item("重启终端").OnClick(a.live.terminal.action(func() {
			a.termIndex = i
			a.restartTerm()
		}))
		m.Separator()
		m.Item("关闭终端").OnClick(a.live.terminal.action(func() {
			a.closeTerm(i)
		}))
	})
}

func (a *App) termScreen() {
	c := ui.Current()
	tab := a.activeTerm()
	if tab == nil {
		return
	}
	if tab.Term == nil {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12)).Children(func() {
			ui.Text("终端未能启动").Style(s.TextColor(design.Muted))
			kit.QuietButton("重试", a.live.terminal.action(func() { a.startTerm(tab, a.workdir()); a.focusTerm() }))
		})
		return
	}
	dark := design.DarkMode()
	if !tab.themeReady || tab.themeDark != dark {
		theme := terminal.LightTheme()
		if dark {
			theme = terminal.DarkTheme()
		}
		theme.Background, theme.Foreground = design.TermBg, design.TermInk
		tab.Term.SetTheme(theme, nil)
		tab.themeDark, tab.themeReady = dark, true
	}
	ui.Column().Key(tab.Term).Style(s.Height(0), s.Grow(1), s.Width(s.Fill)).Children(func() {
		restore := tab.view.Valid() && ui.Untrack(tab.view.Focused)
		view := terminal.View(tab.Term).Ref(&tab.view).Style(s.Width(s.Fill), s.Height(s.Fill))
		view.OnShortcut(ui.Ctrl, ui.KeyBackquote, a.toggleTerminal)
		view.OnShortcut(ui.Ctrl|ui.Shift, ui.KeyBackquote, a.toggleTerminal)
		if (tab.Hold || restore) && c.WindowActive().Peek() {
			view.Focus()
			tab.Hold = false
		}
	})
}

func (a *App) focusTerm() {
	a.focusComposer = false
	a.focusCode = ""
	for index, tab := range a.terms {
		tab.Hold = index == a.termIndex
	}
}

// shortPath folds the home folder away, as a prompt does with ~.
func shortPath(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(path, home) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}
