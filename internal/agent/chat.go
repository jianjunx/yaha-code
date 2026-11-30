package agent

import (
	"fmt"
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
	ui.Column(c).Fill().Background(design.Page).Children(func() {
		ui.Column(c).Width(a.contentWidth(c)).PaddingX(16).Grow(1).AlignSelf(ui.Center).Children(func() {
			groups := chatGroups(s.Items)
			s.list.Key = func(i int) any { return groups[i][0].ID }
			s.list.FollowEnd = true
			s.list.FollowAnimation = &ui.Smooth
			bottom := float32(20)
			if len(s.Plan) > 0 {
				bottom += 40
			}
			ui.List(c, &s.list, len(groups), func(i int) {
				items := groups[i]
				if activityItem(items[0].Kind) {
					a.activityGroup(c, s, items)
				} else {
					a.chatRow(c, s, items[0])
				}
			}).Height(0).Grow(1).Padding(22, 0, bottom, 0).Gap(16).Justify(ui.Start).Children(func() {
				if len(s.Items) == 0 && s.Loading {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.Center).FillWidth().Padding(0, 0, 40, 0).Children(func() {
						ui.Spinner(c).FontSize(13).TextColor(design.Faint)
						ui.Text(c, "正在载入任务…").FontSize(12).TextColor(design.Muted)
					})
				}
			})

			if s.Active || s.Err != "" {
				a.turnFooter(c, s)
			}
			a.dockComposer(c, s)
		})
	})
}

// contentWidth is the reading column: wide enough for code, never wider than
// the pane allows.
func (a *App) contentWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	w -= a.sideWidth(c)
	if !a.collapsed {
		w -= a.sideW
	}
	if w > 796 {
		return 796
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
		if activityItem(items[i].Kind) {
			for end < len(items) && activityItem(items[end].Kind) {
				end++
			}
		}
		groups = append(groups, items[i:end])
		i = end
	}
	return groups
}

func (a *App) activityGroup(c *ui.Context, s *Session, items []*codex.Item) {
	key := "activity:" + items[0].ID
	open := s.thinking[key]
	ui.Column(c).Gap(5).FillWidth().Children(func() {
		head := ui.ButtonBase(c).Height(30).PaddingX(8).Gap(7).
			Radius(design.RadiusControl).Cursor(ui.CursorPointer)
		hoverSurface(head, ui.Transparent, design.Hover, design.Hover2)
		label := fmt.Sprintf("思考与工具 · %d 项", len(items))
		head.Label(label).AccessSelected(open).OnClick(func() { s.thinking[key] = !open })
		head.Children(func() {
			ui.Icon(c, kit.Sparkle).FontSize(12).TextColor(design.Accent)
			ui.Text(c, label).FontSize(12).TextColor(design.Muted).Grow(1)
			chevron := ui.Icon(c, kit.ChevronRight).FontSize(10).TextColor(design.Faint)
			if open {
				chevron.Rotate(90)
			}
		})
		if open {
			for _, item := range items {
				ui.Column(c).Key(item.ID).PaddingX(8).Children(func() {
					a.chatRow(c, s, item)
				})
			}
		}
	})
}

func (a *App) chatRow(c *ui.Context, s *Session, it *codex.Item) {
	ui.Column(c).WidthPercent(100).MaxWidth(788).Margin(ui.Auto, ui.Auto).Children(func() {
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
	row := ui.Row(c).Gap(8).Padding(6, 3).AlignItems(ui.Center).Background(design.Page)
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
	ui.Column(c).FillWidth().Padding(10, 0, 16, 0).Children(func() {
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
