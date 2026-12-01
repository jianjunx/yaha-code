package agent

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// chat is the conversation page: a scrollable transcript with a docked
// composer, and the approval card when the agent is waiting on you.
func (a *App) chat(c *ui.Context) {
	s := a.current
	if s == nil || s.Info.ID == "" && len(s.Items) == 0 && !s.Loading && s.Err == "" {
		a.home(c)
		return
	}
	ui.Column(c).Fill().Background(design.Surface).Children(func() {
		width := a.contentWidth(c)
		inset := minf(28, width*.045)
		groups := chatGroups(s.Items)
		s.list.Key = func(i int) any { return groups[i][0].ID }
		s.list.FollowEnd = true
		s.list.FollowAnimation = &ui.Smooth
		bottom := s.chatDock.Bounds(c).H + 10
		if len(s.Plan) > 0 {
			bottom += 40
		}
		ui.List(c, &s.list, len(groups), func(i int) {
			ui.Column(c).Width(width).MaxWidthPercent(100).PaddingX(inset).AlignSelf(ui.Center).Children(func() {
				items := groups[i]
				if activityItem(items[0].Kind) {
					a.activityGroup(c, s, items)
				} else {
					a.chatRow(c, s, items[0])
				}
			})
		}).Height(0).Grow(1).FillWidth().Padding(30, 0, bottom, 0).Gap(9).
			ScrollbarStyle(design.PaneScrollbar).Justify(ui.Start).Children(func() {
			if len(s.Items) == 0 && s.Loading {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.Center).FillWidth().Padding(0, 0, 40, 0).Children(func() {
					ui.Spinner(c).FontSize(13).TextColor(design.Faint)
					ui.Text(c, "正在载入任务…").FontSize(12).TextColor(design.Muted)
				})
			}
		})

		dock := ui.Column(c).Absolute().Bottom(0).LeftPercent(50).TranslatePercent(-50, 0).
			Width(width).MaxWidthPercent(100).PaddingX(inset).ZIndex(1).Bind(&s.chatDock)
		a.refreshChatDock(c, dock, s, width)
		dock.Children(func() {
			if s.Active || s.Err != "" {
				a.turnFooter(c, s)
			}
			a.dockComposer(c, s)
		})
	})
}

// refreshChatDock asks for a second layout when the dock's intrinsic height
// may change. The transcript uses its committed height as scroll clearance.
func (a *App) refreshChatDock(c *ui.Context, dock ui.Element, s *Session, width float32) {
	type layoutInputs struct {
		width, zoom                 float32
		draft, turnError, hookError string
		active, hookBusy            bool
		review                      *hookReview
	}
	type previousLayout struct {
		inputs      layoutInputs
		attachments []Attachment
	}
	previous := ui.Local(dock, "chat-dock-layout", func() previousLayout { return previousLayout{} })
	current := layoutInputs{width: width, zoom: c.Zoom(), draft: a.draft, turnError: s.Err, active: s.Active}
	if review := a.hookReview; review != nil && review.root == a.workdir() {
		current.review, current.hookBusy, current.hookError = review, review.busy, review.err
	}
	if s.chatDock.Bounds(c).H == 0 || previous.inputs != current || !slices.Equal(previous.attachments, a.attachments) {
		previous.inputs = current
		previous.attachments = append(previous.attachments[:0], a.attachments...)
		c.Invalidate()
	}
}

// contentWidth is the reading column: wide enough for code, never wider than
// the pane allows.
func (a *App) contentWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	w -= a.sideWidth(c)
	if !a.collapsed {
		w -= a.sideW
	}
	if w > 792 {
		return 792
	}
	return maxf(w, 0)
}

func activityItem(kind codex.ItemKind) bool {
	switch kind {
	case codex.KindReasoning, codex.KindCommand, codex.KindFileChange, codex.KindMCPTool,
		codex.KindWebSearch, codex.KindImageView, codex.KindCompaction,
		codex.KindDynamicTool, codex.KindCollabTool, codex.KindHookPrompt:
		return true
	}
	return false
}

func chatGroups(items []*codex.Item) [][]*codex.Item {
	var groups [][]*codex.Item
	for i := 0; i < len(items); {
		end := i + 1
		switch kind := items[i].Kind; {
		case activityItem(kind):
			for end < len(items) && activityItem(items[end].Kind) {
				end++
			}
		case kind == codex.KindUserMessage, kind == codex.KindAgentMessage, kind == codex.KindPlan:
			if strings.TrimSpace(items[i].Text) == "" && len(items[i].Inputs) == 0 {
				i = end
				continue
			}
		default:
			i = end
			continue
		}
		groups = append(groups, items[i:end])
		i = end
	}
	return groups
}

func (a *App) activityGroup(c *ui.Context, s *Session, items []*codex.Item) {
	key := "activity:" + items[0].ID
	open := s.thinking[key]
	ui.Column(c).Gap(5).FillWidth().Margin(3, 0, 2, 0).Children(func() {
		head := ui.ButtonBase(c).Height(27).PaddingX(9).Gap(7).AlignSelf(ui.Start).
			Radius(design.RadiusChip).Cursor(ui.CursorPointer).AlignItems(ui.Center)
		hoverSurface(head, design.Inset, design.Hover, design.Hover2)
		label := fmt.Sprintf("思考与工具 · %d 项", len(items))
		head.Label(label).AccessSelected(open).OnClick(func() { s.thinking[key] = !open })
		head.Children(func() {
			ui.Icon(c, kit.Sparkle).FontSize(11.5).TextColor(design.Ink3)
			ui.Text(c, label).FontSize(11.5).TextColor(design.Muted)
			chevron := ui.Icon(c, kit.ChevronRight).FontSize(10).TextColor(design.Faint)
			if open {
				chevron.Rotate(90)
			}
		})
		if open {
			ui.Column(c).Margin(3, 0, 4, 11).Padding(1, 0, 2, 11).Gap(6).
				BorderWidth(0, 0, 0, 1).BorderColor(design.LineStrong).Children(func() {
				for _, item := range items {
					ui.Column(c).Key(item.ID).FillWidth().Children(func() { a.chatRow(c, s, item) })
				}
			})
		}
	})
}

func (a *App) chatRow(c *ui.Context, s *Session, it *codex.Item) {
	ui.Column(c).FillWidth().Children(func() {
		switch it.Kind {
		case codex.KindUserMessage:
			a.userRow(c, s, it)
		case codex.KindAgentMessage:
			a.agentRow(c, s, it)
		case codex.KindReasoning:
			a.thinkingRow(c, s, it)
		case codex.KindCommand:
			a.commandRow(c, s, it)
		case codex.KindFileChange:
			a.changeRow(c, s, it)
		case codex.KindPlan:
			a.agentRow(c, s, it)
		case codex.KindMCPTool, codex.KindWebSearch, codex.KindImageView,
			codex.KindCompaction, codex.KindDynamicTool, codex.KindCollabTool, codex.KindHookPrompt:
			a.toolRow(c, s, it)
		}
	})
}

// turnFooter is the live status line under the transcript.
func (a *App) turnFooter(c *ui.Context, s *Session) {
	row := ui.Row(c).Gap(8).Padding(5, 2).AlignItems(ui.Center)
	row.Children(func() {
		if s.Err != "" {
			ui.Icon(c, kit.Alert).FontSize(12.5).TextColor(design.Red)
			ui.Text(c, s.Err).FontSize(11.8).TextColor(design.Red).MaxLines(3).Selectable().Grow(1)
			return
		}
		kit.StatusDot(c, design.Accent, true)
		ui.Text(c, "Codex 正在工作").FontSize(12).TextColor(design.Muted)
		if !s.started.IsZero() {
			ui.Text(c, "·").FontSize(11).TextColor(design.Faint)
			ui.Text(c, humanDuration(time.Since(s.started))).Font(design.Mono).
				FontSize(11).TextColor(design.Faint)
		}
	})
}

// dockComposer pins the composer to the bottom of a conversation.
func (a *App) dockComposer(c *ui.Context, s *Session) {
	const bottomGap = 16
	dock := ui.Column(c).FillWidth().Padding(10, 0, bottomGap, 0)
	dock.Draw(func(p *ui.Painter, r ui.Rect) {
		// Extend the mask behind the lower corners without covering their border.
		height := bottomGap + design.RadiusCard
		p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - height, W: r.W, H: height}, design.Surface, 0)
	})
	dock.Children(func() {
		a.composer(c)
		ap := a.approvalFor(s.Info.ID)
		if ap == nil && len(s.Plan) == 0 {
			return
		}
		ui.Column(c).Absolute().BottomPercent(100).Margin(0, 0, -2, 0).
			Width(420).MaxWidthPercent(100).AlignSelf(ui.Center).Gap(6).ZIndex(1).
			Children(func() {
				if len(s.Plan) != 0 {
					a.taskList(c, s)
				}
				if ap != nil {
					a.approvalCard(c, ap)
				}
			})
	})
}

func (a *App) copyTranscript() {
	s := a.current
	var b strings.Builder
	if s != nil {
		for _, it := range s.Items {
			switch it.Kind {
			case codex.KindUserMessage:
				b.WriteString("You: " + it.Text + "\n\n")
			case codex.KindAgentMessage:
				b.WriteString(it.Text + "\n\n")
			}
		}
	}
	if b.Len() == 0 {
		a.setNotice("还没有可复制的内容")
		return
	}
	if err := a.clipboard(b.String()); err != nil {
		a.setNotice("复制失败：" + err.Error())
		return
	}
	a.setNotice("已复制对话")
}

func (a *App) clipboard(s string) error {
	a.mu.Lock()
	win := a.win
	a.mu.Unlock()
	if win == nil {
		return fmt.Errorf("窗口未就绪")
	}
	if err := mygo.Clipboard.Write(transfer.TextData(s)); err != nil {
		return err
	}
	return nil
}
