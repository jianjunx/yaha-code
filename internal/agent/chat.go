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
		groups := chatGroups(s)
		if label := waitingLabel(s); label != "" && a.approvalFor(s.Info.ID) == nil {
			groups = append(groups, chatGroup{key: "waiting:" + s.TurnID, loading: label})
		}
		s.list.Key = func(i int) any { return groups[i].key }
		s.list.FollowEnd = true
		s.list.FollowAnimation = &ui.Smooth
		bottom := s.chatDock.Bounds(c).H + 10
		if ap := a.approvalFor(s.Info.ID); ap != nil && ap.Minimized && !s.WriterBusy {
			bottom += 38
		}
		if len(s.Plan) > 0 {
			bottom += 40
		}
		ui.List(c, &s.list, len(groups), func(i int) {
			ui.Column(c).Width(width).MaxWidthPercent(100).PaddingX(inset).AlignSelf(ui.Center).Children(func() {
				group := groups[i]
				switch {
				case group.loading == waitingThinking || group.loading == waitingThinkingNext:
					kit.ThinkingState(c, group.loading, s.started)
				case group.loading != "":
					kit.LoadingState(c, group.loading, s.started)
				case len(group.files) > 0:
					a.turnChangeSummary(c, s, group, width-2*inset)
				case group.fold:
					a.activityGroup(c, s, group)
				default:
					a.chatRow(c, s, group.items[0])
				}
			})
		}).Height(0).Grow(1).FillWidth().Padding(24, 0, bottom, 0).Gap(8).
			ScrollbarStyle(design.PaneScrollbar).Justify(ui.Start).Children(func() {
			if len(s.Items) == 0 && s.Loading {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.Center).FillWidth().Padding(0, 0, 40, 0).Children(func() { kit.LoadingState(c, "正在载入任务…", time.Time{}) })
			}
		})
		dock := ui.Column(c).Absolute().Bottom(0).LeftPercent(50).TranslatePercent(-50, 0).
			Width(width).MaxWidthPercent(100).PaddingX(inset).ZIndex(1).Bind(&s.chatDock)
		a.refreshChatDock(c, dock, s, width)
		dock.Children(func() { a.dockComposer(c, s) })
	})
}

// refreshChatDock updates transcript clearance when the input's height changes.
func (a *App) refreshChatDock(c *ui.Context, dock ui.Element, s *Session, width float32) {
	type layoutInputs struct {
		width, zoom        float32
		draft, turnError   string
		active, writerBusy bool
	}
	type previousLayout struct {
		inputs      layoutInputs
		attachments []Attachment
	}
	previous := ui.Local(dock, "chat-dock-layout", func() previousLayout { return previousLayout{} })
	current := layoutInputs{width: width, zoom: c.Zoom(), draft: a.draft, turnError: s.Err, active: s.Active, writerBusy: s.WriterBusy}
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

func activityDone(it *codex.Item) bool {
	if it.Complete {
		return true
	}
	switch it.Status {
	case "completed", "failed", "declined", "interrupted", "cancelled", "canceled":
		return true
	}
	return false
}

func runningActivity(s *Session, it *codex.Item) bool {
	return s.Active && it.TurnID == s.TurnID && !activityDone(it)
}

const (
	waitingThinking     = "正在思考…"
	waitingThinkingNext = "正在思考下一步…"
)

func waitingLabel(s *Session) string {
	if !s.Active || s.WriterBusy || s.Err != "" {
		return ""
	}
	var latest *codex.Item
	for _, it := range s.Items {
		if it.TurnID != s.TurnID {
			continue
		}
		if activityItem(it.Kind) && it.Kind != codex.KindReasoning && !activityDone(it) {
			return ""
		}
		latest = it
	}
	if latest == nil {
		return "正在理解你的需求…"
	}
	switch latest.Kind {
	case codex.KindReasoning:
		return waitingThinkingNext
	case codex.KindCommand, codex.KindMCPTool, codex.KindDynamicTool, codex.KindCollabTool:
		return "正在分析执行结果…"
	case codex.KindWebSearch:
		return "正在整理搜索结果…"
	case codex.KindFileChange:
		return "正在检查修改结果…"
	case codex.KindCompaction:
		return "正在恢复上下文…"
	case codex.KindAgentMessage:
		if strings.TrimSpace(latest.Text) == "" {
			return "正在组织回复…"
		}
		if !latest.Complete || latest.Phase == "final_answer" {
			return ""
		}
		return "正在准备下一步…"
	case codex.KindPlan:
		return "正在规划执行步骤…"
	}
	return waitingThinking
}

type finishedTurn struct {
	files       []turnFileChange
	hasTurnDiff bool
	status      string
	duration    time.Duration
}

func (s *Session) finishTurn(id, status string, duration time.Duration) {
	if id == "" || status != "completed" && status != "interrupted" && status != "failed" {
		return
	}
	if s.finishedTurns == nil {
		s.finishedTurns = make(map[string]finishedTurn)
	}
	turn := s.finishedTurns[id]
	turn.status = status
	if duration != 0 {
		turn.duration = duration
	}
	if !turn.hasTurnDiff {
		end := len(s.Items)
		for end > 0 && s.Items[end-1].TurnID != id {
			end--
		}
		start := end
		for start > 0 && s.Items[start-1].TurnID == id {
			start--
		}
		turn.files = itemFileChanges(s.Items[start:end], s.Info.CWD)
	}
	s.finishedTurns[id] = turn
}

type chatGroup struct {
	files    []turnFileChange
	key      string
	items    []*codex.Item
	fold     bool
	finished bool
	duration time.Duration
	loading  string
}

// chatGroups folds a transcript into the rows the list shows: a message of
// its own, or the activity of a turn behind one head. It runs every frame the
// conversation draws, so its two slices live on the session and are reused:
// building them anew was most of a frame's allocation in a long conversation.
func chatGroups(s *Session) []chatGroup {
	visible := s.visible[:0]
	for _, it := range s.Items {
		switch {
		case len(it.AsyncQuestions) != 0:
			continue
		case it.Kind == codex.KindReasoning:
			if thinkingText(it) == "" || s.Active && it.TurnID == s.TurnID && !activityDone(it) {
				continue
			}
		case it.Kind == codex.KindUserMessage || it.Kind == codex.KindAgentMessage || it.Kind == codex.KindPlan:
			if strings.TrimSpace(it.Text) == "" && len(it.Inputs) == 0 && len(it.Replies) == 0 {
				continue
			}
		case it.Kind == codex.KindImageGeneration:
			if it.Text == "" && it.Result == "" {
				continue
			}
		case !activityItem(it.Kind):
			continue
		}
		visible = append(visible, it)
	}

	// One row per item at most, plus the files and waiting rows a turn may
	// add: room for them all up front, so append never copies the rows.
	rows := s.groups[:0]
	if cap(rows) < len(visible)+4 || cap(rows) > 4*len(visible)+64 {
		rows = make([]chatGroup, 0, len(visible)+4)
	}
	for i := 0; i < len(visible); {
		first := visible[i]
		end := i + 1
		if turn := s.finishedTurns[first.TurnID]; turn.status != "" {
			for end < len(visible) && visible[end].TurnID == first.TurnID {
				end++
			}
			rows = appendFinishedChatTurn(rows, visible[i:end], turn)
		} else if activityItem(first.Kind) && (!s.Active || first.TurnID != s.TurnID || activityDone(first)) {
			for end < len(visible) && visible[end].TurnID == first.TurnID && activityItem(visible[end].Kind) && (!s.Active || first.TurnID != s.TurnID || activityDone(visible[end])) {
				end++
			}
			rows = append(rows, chatGroup{key: "activity:" + first.ID, items: visible[i:end], fold: true})
		} else {
			rows = append(rows, chatGroup{key: first.ID, items: visible[i:end]})
		}
		i = end
	}
	s.visible, s.groups = visible, rows
	return rows
}

func appendFinishedChatTurn(rows []chatGroup, items []*codex.Item, turn finishedTurn) []chatGroup {
	var result []*codex.Item
	process := make([]*codex.Item, 0, len(items))
	for _, it := range items {
		if it.Kind == codex.KindAgentMessage && it.Phase == "final_answer" {
			result = append(result, it)
		}
	}
	// Older turns have no message phase. A successful turn can use its
	// last unphased reply or plan as the visible result.
	if len(result) == 0 && turn.status == "completed" {
		for i := len(items) - 1; i >= 0; i-- {
			it := items[i]
			if it.Kind == codex.KindPlan || it.Kind == codex.KindAgentMessage && it.Phase == "" {
				result = append(result, it)
				break
			}
		}
	}
	for _, it := range items {
		if it.Kind == codex.KindUserMessage || it.Kind == codex.KindImageGeneration {
			rows = append(rows, chatGroup{key: it.ID, items: []*codex.Item{it}})
		} else if !appliedFileChange(it) && !slices.Contains(result, it) {
			process = append(process, it)
		}
	}
	if len(process) > 0 {
		rows = append(rows, chatGroup{
			key: "turn:" + items[0].TurnID, items: process, fold: true, finished: true, duration: turn.duration,
		})
	}
	for _, it := range result {
		rows = append(rows, chatGroup{key: it.ID, items: []*codex.Item{it}})
	}
	if len(turn.files) > 0 {
		rows = append(rows, chatGroup{key: "changes:" + items[0].TurnID, files: turn.files})
	}
	return rows
}

func (a *App) activityGroup(c *ui.Context, s *Session, group chatGroup) {
	open := s.thinking[group.key]
	failed := 0
	for _, item := range group.items {
		if item.Kind == codex.KindCommand && item.Status == "failed" {
			failed++
		}
	}
	ui.Column(c).Gap(4).FillWidth().Children(func() {
		head := ui.ButtonBase(c).Height(28).PaddingX(8).Gap(7).AlignSelf(ui.Start).MaxWidthPercent(100).
			Radius(design.RadiusChip).Cursor(ui.CursorPointer).AlignItems(ui.Center)
		background := design.Inset
		label := fmt.Sprintf("思考与工具 · %d 项", len(group.items))
		if group.finished {
			head.Padding(0, 9, 0, 0)
			background = ui.Transparent
			label = "本轮过程"
			if group.duration > 0 {
				label = "用时 " + spanText(group.duration)
			}
		}
		hoverSurface(head, background, design.Hover, design.Hover2)
		head.Label(label).AccessSelected(open).OnClick(func() { s.thinking[group.key] = !open })
		head.Children(func() {
			if !group.finished {
				ui.Icon(c, kit.Sparkle).FontSize(13).TextColor(design.AccentInk)
			}
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(design.Ink2).SingleLine().Ellipsis("…").Shrink(1)
			if failed > 0 {
				ui.Text(c, fmt.Sprintf("%d 条命令失败", failed)).FontSize(11.5).TextColor(design.RedInk).SingleLine()
			}

			chevron := ui.Icon(c, kit.ChevronRight).FontSize(10).TextColor(design.Faint)
			if open {
				chevron.Rotate(90)
			}
		})
		if open {
			ui.Column(c).Margin(3, 0, 4, 14).Padding(1, 0, 2, 12).Gap(8).
				BorderWidth(0, 0, 0, 1).BorderColor(design.LineStrong).Children(func() {
				for _, item := range group.items {
					ui.Column(c).Key(item.ID).FillWidth().Children(func() { a.chatRow(c, s, item) })
				}
			})
		}
	})
}

func (a *App) chatRow(c *ui.Context, s *Session, it *codex.Item) {
	ui.Column(c).FillWidth().Children(func() {
		switch it.Kind {
		case codex.KindImageGeneration:
			a.replyImage(c, messageAttachment{path: it.Text, url: it.Result, name: "生成的图片"})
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

// turnFooter keeps errors and read-only actions above the input.
func (a *App) turnFooter(c *ui.Context, s *Session) {
	row := composerContextBar(c).MinHeight(36).Gap(8).Padding(4, 9, 8, 9)
	row.Children(func() {
		if s.Err != "" {
			ui.Icon(c, kit.Alert).FontSize(12.5).TextColor(design.Red)
			ui.Text(c, s.Err).FontSize(11.8).TextColor(design.Red).MaxLines(3).Selectable().Grow(1)
			if !s.WriterBusy {
				return
			}
		}
		if s.WriterBusy {
			if s.Err == "" {
				ui.Text(c, "会话正在其他客户端使用，当前为只读。").FontSize(12).TextColor(design.Muted)
			}
			if s.Loading {
				ui.Spinner(c).FontSize(11).TextColor(design.Faint)
			} else {
				kit.QuietButton(c, "重试连接", func() { a.loadThread(s) })
			}
			return
		}

	})
}

// dockComposer pins the composer to the bottom of a conversation.
func (a *App) dockComposer(c *ui.Context, s *Session) {
	const bottomGap = 16
	dock := ui.Column(c).FillWidth().Padding(10, 0, bottomGap, 0)
	dock.Draw(func(p *ui.Painter, r ui.Rect) {
		height := bottomGap + design.RadiusCard
		p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - height, W: r.W, H: height}, design.Surface, 0)
	})
	dock.Children(func() {
		if s.Err != "" || s.WriterBusy {
			a.turnFooter(c, s)
		}
		a.composer(c)
		ap := a.approvalFor(s.Info.ID)
		if s.WriterBusy || ap == nil && len(s.Plan) == 0 {
			return
		}
		ui.Column(c).Absolute().BottomPercent(100).Margin(0, 0, -2, 0).
			Left(composerBarInset).Right(composerBarInset).Gap(6).ZIndex(1).Children(func() {
			if len(s.Plan) > 0 {
				a.taskList(c, s)
			}
			if ap != nil {
				if ap.Minimized {
					ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
						button := ui.ButtonBase(c).Size(32, 32).Radius(design.RadiusControl).Cursor(ui.CursorPointer).
							Label("展开表单").Tooltip("继续填写表单").Disabled(ap.Busy)
						hoverSurface(button, design.OrangeTint, design.Hover, design.Hover2)
						button.Children(func() { ui.Icon(c, kit.Chat).FontSize(14).TextColor(design.Orange) })
						button.OnClick(func() { ap.Minimized = false })
					})
				} else {
					a.approvalCard(c, ap)
				}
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
				message := presentUserMessage(it)
				b.WriteString("You: " + message.text + "\n\n")
				for _, reply := range message.replies {
					b.WriteString("> " + reply.Question + "\n\n" + reply.Answer + "\n\n")
				}
			case codex.KindAgentMessage:
				if len(it.AsyncQuestions) == 0 {
					b.WriteString(it.Text + "\n\n")
				}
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
