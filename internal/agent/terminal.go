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
		OnExit:     func(int) { a.update(func() {}) },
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
	ui.Column(c).Key("terminal-drawer").FillWidth().Height(height).MinHeight(height).Shrink(0).Clip().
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
			kit.IconButtonSized(c, kit.X, 22, 12, design.TermInk2, "收起终端  ⌃`", a.toggleTerminal)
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
	tab := a.activeTerm()
	if tab == nil {
		return
	}
	if tab.Term == nil {
		ui.Column(c).Fill().Padding(12).Children(func() {
			ui.Text(c, "终端未能启动").TextColor(design.Muted)
			kit.QuietButton(c, "重试", func() { a.startTerm(tab, a.workdir()); a.focusTerm() })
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
	ui.Column(c).Key(tab.Term).Height(0).Grow(1).FillWidth().Children(func() {
		view := terminal.View(c, tab.Term).Fill()
		if tab.Hold && c.WindowActive() {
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
