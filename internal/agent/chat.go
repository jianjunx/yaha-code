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
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// chatList keeps a thread's scroll position while another page is shown.
type chatList struct {
	*ui.ListElement[chatGroup, string]
	scroll       *ui.ScrollState
	newReply     *codex.Item
	FollowEnd    bool
	endRequested bool
}

// Several streaming updates can rebuild the list before a frame is drawn.
// AtEnd on an unlaid replacement is false. Use the last presented scroll
// position as a fallback. During a FollowAnimation the list is already
// following the end while the painted scrollbar still trails behind.
func (l *chatList) shouldFollowEnd() bool {
	if l.endRequested || l.scroll == nil {
		return true
	}
	if l.ListElement != nil && l.Valid() && ui.Untrack(l.AtEnd) {
		return true
	}
	return ui.Untrack(l.scroll.MaxY)-ui.Untrack(l.scroll.Y) <= 1
}

func (l *chatList) ScrollToEnd() {
	l.endRequested = true
	if l.ListElement != nil && l.Valid() {
		l.ListElement.ScrollToEnd()
	}
}

func (l *chatList) ScrollTo(index int, align style.Alignment) {
	l.endRequested = false
	if l.ListElement != nil && l.Valid() {
		l.ListElement.ScrollTo(index, align)
	} else if index == 0 {
		l.scroll = nil
	}
}

// chat is the conversation page: a scrollable transcript with a docked
// composer, and the approval card when the agent is waiting on you.
func (a *App) chat() {
	s := a.current
	if s == nil || s.Info.ID == "" && len(s.Items) == 0 && !s.Loading && s.Err == "" {
		a.home()
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(design.Surface), style.Overflow(style.Clip)).Children(func() {
		width := a.contentWidth()
		inset := minf(28, width*.045)
		// Size is published after layout. Start with the last measurement so
		// incoming messages do not jump beneath the composer for one frame.
		dockHeight := ui.NewSignal(s.chatDock.Bounds().H)
		a.live.transcript.show(func() { a.transcript(s, width, inset, dockHeight) })
		dock := ui.Column().Style(style.Position(style.Absolute), style.Bottom(0), style.Left(style.Percent(50)), style.Width(width), style.MaxWidth(style.Percent(100)), style.Padding(0, inset, 0, inset), style.ZIndex(1), style.TranslatePercent(-50, 0)).Ref(&s.chatDock)
		ui.Watch(dock.Size().Get, func(size, _ ui.Size) {
			if size.Height > 0 {
				dockHeight.Set(size.Height)
			}
		})
		dock.Children(func() { a.dockComposer(s) })
	})
}

func (a *App) transcript(s *Session, width, inset float32, dockHeight *ui.Signal[float32]) {
	groups := chatGroups(s)
	if label := waitingLabel(s); label != "" && a.approvalFor(s.Info.ID) == nil {
		groups = append(groups, chatGroup{key: "waiting:" + s.TurnID, loading: label})
	}
	bottom := float32(10)
	if ap := a.approvalFor(s.Info.ID); ap != nil && ap.Minimized && !s.WriterBusy {
		bottom += 38
	}
	if len(s.Plan) > 0 {
		bottom += 40
	}

	list := ui.List(groups, func(group chatGroup) string { return group.key }, func(group chatGroup, _ ui.ListRow) {
		ui.Column().Style(style.Width(width), style.MaxWidth(style.Percent(100)), style.Padding(0, inset, 0, inset), style.AlignSelf(style.Center)).Children(func() {
			switch {
			case group.loading == waitingThinking || group.loading == waitingThinkingNext:
				kit.ThinkingState(group.loading, s.started)
			case group.loading != "":
				kit.LoadingState(group.loading, s.started)
			case len(group.files) > 0:
				a.turnChangeSummary(s, group, width-2*inset)
			case group.fold:
				a.activityGroup(s, group)
			default:
				a.chatRow(s, group.items[0])
			}
		})
	}).Style(style.Height(0), style.Grow(1), style.Width(style.Fill), style.Padding(24, 0, 0, 0), style.PaddingBottom(func() float32 { return bottom + dockHeight.Get() }), style.Gap(8), style.Justify(style.Start))
	list.ScrollbarStyle(design.PaneScrollbar)
	if s.list.FollowEnd {
		// Settle between line wraps without bouncing or trailing fast replies.
		list.FollowEnd().FollowAnimation(ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond}})
		if s.list.shouldFollowEnd() {
			s.list.scroll = nil
		} else {
			// Restore history now, but let the same list resume following
			// when the reader scrolls back to the latest reply.
			list.HoldPlace()
		}
	}
	list.TrackScroll(scrollState(&s.list.scroll))
	s.list.ListElement = list
	if s.list.endRequested {
		list.ScrollToEnd()
		s.list.endRequested = false
	}
	if len(s.Items) == 0 && s.Loading {
		ui.Row().Style(style.Position(style.Absolute), style.Top(24), style.Gap(8), style.Align(style.Center), style.Justify(style.Center), style.Width(style.Fill)).Children(func() { kit.LoadingState("正在载入任务…", time.Time{}) })
	}
}

// contentWidth is the reading column: wide enough for code, never wider than
// the pane allows.
func (a *App) contentWidth() float32 {
	c := ui.Current()

	w := c.Size().Peek().Width
	w -= a.sideWidth()
	w -= a.sidebarWidth()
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
	latest   bool
	duration time.Duration
	loading  string
}

// chatGroups folds a transcript into the rows the list shows: a message of
// its own, or the activity of a turn behind one head. The session reuses
// both slices across structural updates. Streaming text updates in place.
func chatGroups(s *Session) []chatGroup {
	visible := s.visible[:0]
	for _, it := range s.Items {
		switch {
		case len(it.AsyncQuestions) != 0:
			continue
		case it.Kind == codex.KindReasoning:
			if runningActivity(s, it) || thinkingText(it) == "" {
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
			rows = appendFinishedChatTurn(rows, visible[i:end], turn, end == len(visible))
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

func appendFinishedChatTurn(rows []chatGroup, items []*codex.Item, turn finishedTurn, latest bool) []chatGroup {
	// Single-message rows can point straight into the session's visible
	// items. Keep the final replies' indices to emit them after the fold.
	var result []int
	process := make([]*codex.Item, 0, len(items))
	for i, it := range items {
		if it.Kind == codex.KindAgentMessage && it.Phase == "final_answer" {
			result = append(result, i)
		}
	}
	// Older turns have no message phase. A successful turn can use its
	// last unphased reply or plan as the visible result.
	if len(result) == 0 && turn.status == "completed" {
		for i := len(items) - 1; i >= 0; i-- {
			it := items[i]
			if it.Kind == codex.KindPlan || it.Kind == codex.KindAgentMessage && it.Phase == "" {
				result = append(result, i)
				break
			}
		}
	}
	for i, it := range items {
		if it.Kind == codex.KindUserMessage || it.Kind == codex.KindImageGeneration {
			rows = append(rows, chatGroup{key: it.ID, items: items[i : i+1]})
		} else if !appliedFileChange(it) && !slices.Contains(result, i) {
			process = append(process, it)
		}
	}
	if len(process) > 0 {
		rows = append(rows, chatGroup{
			key: "turn:" + items[0].TurnID, items: process, fold: true, finished: true, latest: latest, duration: turn.duration,
		})
	}
	for _, i := range result {
		rows = append(rows, chatGroup{key: items[i].ID, items: items[i : i+1]})
	}
	if len(turn.files) > 0 {
		rows = append(rows, chatGroup{key: "changes:" + items[0].TurnID, files: turn.files})
	}
	return rows
}

func (a *App) activityGroup(s *Session, group chatGroup) {
	open := s.thinking[group.key]
	failed := 0
	for _, item := range group.items {
		if item.Kind == codex.KindCommand && item.Status == "failed" {
			failed++
		}
	}
	ui.Column().Style(style.Gap(4), style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			head := ui.ButtonBase().Style(style.Height(28), style.Padding(0, 8, 0, 8), style.Gap(7), style.Shrink(1), style.MaxWidth(style.Percent(100)), style.Radius(design.RadiusChip), style.Cursor(style.CursorPointer), style.Align(style.Center))
			background := design.Inset
			label := fmt.Sprintf("思考与工具 · %d 项", len(group.items))
			if group.finished {
				head.Style(style.Padding(0, 9, 0, 0))
				background = style.Transparent
				label = "本轮过程"
				if group.duration > 0 {
					label = "用时 " + spanText(group.duration)
				}
			}
			hoverSurface(head, background, design.Hover, design.Hover2)
			head.Label(label).AccessSelected(open).OnClick(a.live.transcript.action(func() { s.thinking[group.key] = !open }))
			head.Children(func() {
				if !group.finished {
					ui.Icon(kit.Sparkle).Style(style.FontSize(13), style.TextColor(design.AccentInk))
				}
				ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(design.Ink2), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
				if failed > 0 {
					ui.Textf("%d 条命令失败", failed).Style(style.FontSize(11.5), style.TextColor(design.RedInk), style.SingleLine(true))
				}

				chevron := ui.Icon(kit.ChevronRight).Style(style.FontSize(10), style.TextColor(design.Faint), style.NoShrink(true))
				if open {
					chevron.Style(style.Rotate(90))
				}
			})
			// Only the newest turn can offer actions on the current working tree.
			if group.finished && group.latest {
				ui.Dynamic(func() {
					a.live.turn.read()
					a.live.git.read()
					if a.canRequestCommit(s) {
						a.chatCommitActions(s)
					}
				})
			}
		})

		if open {
			ui.Column().Style(style.Margin(3, 0, 4, 14), style.Padding(1, 0, 2, 12), style.Gap(8), style.BorderColor(design.LineStrong), style.BorderWidth(0, 0, 0, 1)).Children(func() {
				for _, item := range group.items {
					ui.Column().Key(item.ID).Style(style.Width(style.Fill)).Children(func() { a.chatRow(s, item) })
				}
			})
		}
	})
}

func (a *App) chatRow(s *Session, it *codex.Item) {
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		switch it.Kind {
		case codex.KindImageGeneration:
			a.replyImage(messageAttachment{path: it.Text, url: it.Result, name: "生成的图片"})
		case codex.KindUserMessage:
			a.userRow(s, it)
		case codex.KindAgentMessage:
			a.agentRow(s, it)
		case codex.KindReasoning:
			a.thinkingRow(s, it)
		case codex.KindCommand:
			a.commandRow(s, it)
		case codex.KindFileChange:
			a.changeRow(s, it)
		case codex.KindPlan:
			a.agentRow(s, it)
		case codex.KindMCPTool, codex.KindWebSearch, codex.KindImageView,
			codex.KindCompaction, codex.KindDynamicTool, codex.KindCollabTool, codex.KindHookPrompt:
			a.toolRow(s, it)
		}
	})
}

// turnFooter keeps errors and read-only actions above the input.
func (a *App) turnFooter(s *Session) {
	row := composerContextBar().Style(style.MinHeight(36), style.Gap(8), style.Padding(4, 9, 8, 9))
	row.Children(func() {
		if s.Err != "" {
			ui.Icon(kit.Alert).Style(style.FontSize(12.5), style.TextColor(design.Red))
			ui.Text(s.Err).Style(style.FontSize(11.8), style.TextColor(design.RedInk), style.MaxLines(3), style.Grow(1)).Selectable()
			if !s.WriterBusy {
				return
			}
		}

		if s.WriterBusy {
			if s.Err == "" {
				ui.Text("会话正在其他客户端使用，当前为只读。").Style(style.FontSize(12), style.TextColor(design.Muted))
			}
			if s.Loading {
				ui.Spinner().Style(style.FontSize(11), style.TextColor(design.Faint))
			} else {
				kit.QuietButton("重试连接", a.action(func() { a.loadThread(s) }))
			}
			return
		}
	})
}

// dockComposer pins the composer to the bottom of a conversation.
func (a *App) dockComposer(s *Session) {
	const bottomGap = 16
	dock := ui.Column().Style(style.Width(style.Fill), style.Padding(10, 0, bottomGap, 0))
	dock.Draw(func(p *ui.Painter, r ui.Rect) {
		height := bottomGap + design.RadiusCard
		p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - height, W: r.W, H: height}, design.Surface, 0)
	})
	dock.Children(func() {
		a.live.turn.show(func() {
			if s.Err != "" || s.WriterBusy {
				a.turnFooter(s)
			}
		})
		a.composer()
		a.live.turn.show(func() { a.turnControls(s) })
	})
}

func (a *App) canRequestCommit(s *Session) bool {
	if s == nil || s != a.current || s.Info.ID == "" || s.Active || s.Loading || s.WriterBusy || s.Err != "" ||
		a.conn != ConnReady || a.backendForSession(s) == nil || a.approvalFor(s.Info.ID) != nil {
		return false
	}
	root := a.workdir()
	if root == "" || a.gitWorkdir != root || !a.git.Repo || !a.git.Dirty() || a.gitCheckoutBusy || a.gitRemoteBusy {
		return false
	}
	if s.Info.CWD != "" && s.Info.CWD != root && !inside(a.git.Root, s.Info.CWD) {
		return false
	}
	jobs := a.projectGitJobs[projectKey(root)]
	return jobs == nil || !jobs.commit
}

func (a *App) chatCommitActions(s *Session) {
	button := func(label, prompt string) {
		b := ui.ButtonBase().Label(label).Tooltip("发送给当前 Agent："+prompt).Style(
			style.Height(28), style.Padding(0, 6), style.NoShrink(true), style.Align(style.Center),
			style.Radius(design.RadiusChip), style.Cursor(style.CursorPointer))
		hoverSurface(b, style.Transparent, design.Hover, design.Hover2)
		b.Children(func() {
			ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(design.Ink2), style.SingleLine(true))
		})
		b.OnClick(func() { a.requestCommit(s, prompt) })
	}
	button("提交", "提交本次对话相关的改动，不要推送。")
	ui.Text("·").Style(style.FontSize(12), style.TextColor(design.Ink3), style.NoShrink(true))
	button("提交&推送", "提交本次对话相关的改动，并推送当前分支。")
}

// A shortcut sends its own chat message. Leave the composer's draft, inline
// references and attachments out of this turn and available for the next one.
func (a *App) requestCommit(s *Session, prompt string) {
	if !a.canRequestCommit(s) {
		return
	}
	a.dismissPrediction()
	a.appendLocalUser(s, prompt, prompt, nil)
	a.startTurn(a.backendForSession(s), s, prompt, a.turnOptions(nil), nil)
	a.live.refreshThreads()
	a.live.refreshTurn()
}

func (a *App) turnControls(s *Session) {
	ap := a.approvalFor(s.Info.ID)
	if s.WriterBusy || ap == nil && len(s.Plan) == 0 {
		return
	}
	ui.Column().Style(style.Position(style.Absolute), style.Bottom(style.Percent(100)), style.Margin(0, 0, -2, 0), style.Left(composerBarInset), style.Right(composerBarInset), style.Gap(6), style.ZIndex(1)).Children(func() {
		if len(s.Plan) > 0 {
			a.taskList(s)
		}

		if ap != nil {
			if ap.Minimized {
				ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
					button := ui.ButtonBase().Style(style.Width(32), style.Height(32), style.Radius(design.RadiusControl), style.Cursor(style.CursorPointer)).
						Label("展开表单").Tooltip("继续填写表单").Disabled(ap.Busy)
					hoverSurface(button, design.OrangeTint, design.Hover, design.Hover2)
					button.Children(func() { ui.Icon(kit.Chat).Style(style.FontSize(14), style.TextColor(design.Orange)) })
					button.OnClick(func() { ap.Minimized = false; a.live.refreshTurn() })
				})
			} else {
				a.approvalCard(ap)
			}
		}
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
