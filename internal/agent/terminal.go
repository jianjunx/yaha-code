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

// toggleTerminal opens or closes the terminal under the conversation.
func (a *App) toggleTerminal() {
	a.termOpen = !a.termOpen
	if a.termOpen {
		a.ensureTerm()
	}
	a.saveState()
}

// ensureTerm starts a shell in the working directory when there is none, or
// when the page moved to another folder.
func (a *App) ensureTerm() {
	root := a.workdir()
	if a.term != nil && a.term.Dir() == root && a.term.Alive() {
		return
	}
	if a.term != nil {
		a.term.Close()
		a.term = nil
	}
	term, err := shell.Start(root, 100, 26, func() {
		a.update(func() { a.syncTerm() })
	})
	if err != nil {
		a.setNotice("终端启动失败：" + err.Error())
		a.termOpen = false
		a.saveState()
		return
	}
	a.term = term
	a.syncTerm()
}

func (a *App) restartTerm() {
	if a.term != nil {
		a.term.Close()
		a.term = nil
	}
	a.termLines = nil
	a.ensureTerm()
}

// syncTerm takes the terminal's buffer for the next build.
func (a *App) syncTerm() {
	if a.term == nil {
		a.termLines = nil
		return
	}
	a.termLines = a.term.Snapshot()
}

// runTerm types a command into the shell.
func (a *App) runTerm(cmd string) {
	if a.term == nil {
		return
	}
	cmd = strings.TrimSpace(cmd)
	if cmd != "" {
		a.termHist = append(a.termHist, cmd)
		if len(a.termHist) > 100 {
			a.termHist = a.termHist[len(a.termHist)-100:]
		}
	}
	a.termHistAt = len(a.termHist)
	a.term.Run(cmd)
	a.termInput = ""
}

// termRecall walks the command history, as the arrows do in a shell.
func (a *App) termRecall(delta int) string {
	if len(a.termHist) == 0 {
		return ""
	}
	at := a.termHistAt + delta
	if at < 0 {
		at = 0
	}
	if at > len(a.termHist) {
		at = len(a.termHist)
	}
	a.termHistAt = at
	if at == len(a.termHist) {
		return ""
	}
	return a.termHist[at]
}

func (a *App) clearTerm() {
	if a.term != nil {
		a.term.Clear()
	}
	a.termLines = nil
}

func (a *App) interruptTerm() {
	if a.term != nil {
		a.term.Interrupt()
	}
}

func (a *App) copyTerm() {
	var b strings.Builder
	for _, line := range a.termLines {
		b.WriteString(line.Text())
		b.WriteString("\n")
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

// terminalDrawer is the shell under the conversation: a grip, a bar of
// actions, the screen, and a line to type commands into.
func (a *App) terminalDrawer(c *ui.Context) {
	if a.term == nil && a.termLines == nil {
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
	ui.Column(c).FillWidth().Height(height).MinHeight(height).Shrink(0).Clip().Children(func() {
		termRule(c)
		a.termGrip(c)
		a.termBar(c)
		termRule(c)
		a.termScreen(c)
		a.termInputRow(c)
	})
}

func termRule(c *ui.Context) {
	ui.Box(c).Height(1).FillWidth().Background(design.DarkLine)
}

func (a *App) termGrip(c *ui.Context) {
	grip := ui.Box(c).Height(5).FillWidth().Cursor(ui.CursorResizeRow).Background(design.TooltipBorder)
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

func (a *App) termBar(c *ui.Context) {
	ui.Row(c).Height(34).Padding(0, 9, 0, 8).Gap(8).AlignItems(ui.Center).
		Background(design.TooltipBg).Children(func() {
		tab := ui.Row(c).Height(22).PaddingX(9).Gap(6).Radius(design.RadiusChip).
			Background(design.TermTab).AlignItems(ui.Center)
		tab.Children(func() {
			ui.Icon(c, kit.Terminal).FontSize(11).TextColor(design.TooltipFg)
			name := "zsh"
			if a.term != nil {
				name = a.term.Name()
			}
			ui.Text(c, name).Font(design.Mono).FontSize(10.5).TextColor(design.TooltipFg)
		})
		ui.Text(c, shortPath(a.workdir())).Font(design.Mono).FontSize(10).
			TextColor(design.TooltipMuted).SingleLine()
		ui.Spacer(c).Grow(1)
		kit.IconButtonSized(c, kit.Trash, 22, 12, design.TooltipMuted, "清屏", a.clearTerm)
		kit.IconButtonSized(c, kit.Copy, 22, 12, design.TooltipMuted, "复制输出", a.copyTerm)
		kit.IconButtonSized(c, kit.Stop, 22, 11, design.TooltipMuted, "中断（Ctrl-C）", a.interruptTerm)
		kit.IconButtonSized(c, kit.Refresh, 22, 12, design.TooltipMuted, "重启终端", a.restartTerm)
		kit.IconButtonSized(c, kit.X, 22, 12, design.TooltipMuted, "收起终端  ⌘J", a.toggleTerminal)
	})
}

func (a *App) termScreen(c *ui.Context) {
	// Tell the shell how wide the panel is, so it wraps as it should.
	if a.term != nil {
		w, _ := c.Size()
		cols := int((w - a.sideW - a.sideWidth() - 28) / 7.0)
		rows := int((a.termHeight - 78) / 15)
		a.term.Resize(cols, rows)
	}
	a.termList.FollowEnd = true
	ui.List(c, &a.termList, len(a.termLines), func(i int) {
		a.termLine(c, a.termLines[i])
	}).Height(0).Grow(1).Background(design.DarkPage).
		Padding(0, 8, 0, 10).Gap(0).Justify(ui.Start)
}

func (a *App) termLine(c *ui.Context, line shell.Line) {
	ui.Row(c).FillWidth().Gap(0).AlignItems(ui.Center).Children(func() {
		if len(line.Runs) == 0 {
			ui.Text(c, " ").Font("monospace").FontSize(11.2).NoWrap()
			return
		}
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

func termColor(s shell.Style) ui.Color {
	if s.Fg == "" {
		return design.DarkInk
	}
	return ui.Hex(s.Fg)
}

func (a *App) termInputRow(c *ui.Context) {
	ui.Row(c).Height(32).Padding(0, 11, 0, 9).Gap(8).AlignItems(ui.Center).
		Background(design.TooltipBg).Children(func() {
		ui.Text(c, "❯").Font(design.Mono).FontSize(12.5).TextColor(design.Accent)
		field := ui.TextInputBase(c, &a.termInput).Font(design.Mono).FontSize(11.5).
			Placeholder("输入命令，回车运行").PlaceholderColor(design.TooltipMuted).
			TextColor(design.TooltipFg).Grow(1)
		field.OnTextKey(func(k ui.TextKey) bool {
			switch k.Key {
			case ui.KeyEnter:
				cmd := k.Text()
				k.SetText("")
				a.runTerm(cmd)
				return true
			case ui.KeyUp:
				prev := a.termRecall(-1)
				k.SetText(prev)
				return true
			case ui.KeyDown:
				next := a.termRecall(1)
				k.SetText(next)
				return true
			case ui.KeyC:
				if k.Mods&ui.Ctrl != 0 && k.Text() == "" {
					a.interruptTerm()
					return true
				}
			}
			return false
		})
	})
}

// shortPath folds the home folder away, as a prompt does with ~.
func shortPath(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(path, home) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}
