package agent

import (
	"fmt"
	"strings"
	"time"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// mdTheme is the Markdown palette: Inter for prose, JetBrains Mono for
// code, with the palette's hairlines and tints.
func (a *App) mdTheme() *markdown.Theme {
	return &markdown.Theme{
		Font:                design.Sans,
		CodeFont:            design.Mono,
		FontSize:            design.SizeBase,
		LineHeight:          1.67,
		CodeLineHeight:      1.55,
		Text:                design.Ink,
		Muted:               design.Ink2,
		Link:                design.Link,
		Strong:              design.Ink,
		StrongWeight:        600,
		LinkWeight:          500,
		Code:                design.CodeInk,
		CodeBackground:      design.Inset,
		CodeSize:            0.90,
		Rule:                design.Line,
		QuoteBar:            design.LineStrong,
		QuoteText:           design.Ink2,
		QuoteBarWidth:       3,
		CodeBlockBackground: design.Inset,
		CodeBlockBorder:     design.Line,
		CodeBlockRadius:     design.RadiusCard,
		CodeBlockPadding:    0.9,
		TableBorder:         design.Line,
		TableHeader:         design.Inset,
		TableStripe:         design.SurfaceHi,
		TableCellPadding:    [2]float32{0.7, 0.45},
		Mark:                design.Info.Alpha(0.16),
		Checkbox:            design.Accent,
		BlockSpacing:        1.0,
	}
}

// mdOptions is the Streaming Text component's options for a conversation.
func (a *App) mdOptions(s *Session) *markdown.Options {
	if s.md.Theme == nil || s.mdDark != design.DarkMode() {
		s.mdDark = design.DarkMode()
		s.md.Theme = a.mdTheme()
		s.md.Reveal = &markdown.Reveal{
			Unit:    markdown.ByWord,
			CatchUp: 110 * time.Millisecond,
			Fade:    140 * time.Millisecond,
		}
	}
	return &s.md
}

func (a *App) userRow(s *Session, it *codex.Item) {
	msg := presentUserMessage(it)
	if msg.text == "" && len(msg.replies) == 0 && len(msg.attachments) == 0 {
		return
	}
	var images, files []messageAttachment
	for _, attachment := range msg.attachments {
		if attachment.image {
			images = append(images, attachment)
		} else {
			files = append(files, attachment)
		}
	}
	ui.Column().Style(style.Width(style.Fill), style.Align(style.End), style.Gap(6), style.Margin(8, 0, 12, 0)).Children(func() {
		if len(images) > 0 {
			ui.Row().Key("message-images").Style(style.Width(style.Fill), style.Gap(6), style.Wrap(true), style.Justify(style.End)).Children(func() {
				for _, image := range images {
					a.imageThumbnail(image, nil, 92, 68, "消息图片", nil)
				}
			})
		}
		if msg.text == "" && len(msg.replies) == 0 && len(files) == 0 {
			return
		}
		bubble := ui.Column().Key("message-bubble").Style(style.MaxWidth(style.Percent(82)), style.Shrink(1), style.Padding(10, 16), style.Background(design.Bubble), style.Radius(design.RadiusCard, design.RadiusCard, design.RadiusXS, design.RadiusCard)).Label("用户消息")

		bubble.Style(ui.Animate(&ui.Transition{Animation: design.EaseOutStrong}), style.Enter(style.Y(8), style.Opacity(0), style.Scale(.98)))

		bubble.Style(style.Gap(6)).Children(func() {
			if len(files) > 0 {
				ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
					for _, attachment := range files {
						a.messageText(s.Info.CWD, fileChipText(attachment.path), nil)
					}
				})
			}

			for _, reply := range msg.replies {
				ui.Column().Style(style.Gap(5)).Children(func() {
					if reply.Question != "" {
						ui.Text(reply.Question).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(design.Muted), style.BorderColor(design.LineStrong), style.Padding(1, 0, 1, 8), style.BorderWidth(0, 0, 0, 2)).Selectable()
					}
					a.messageText(s.Info.CWD, reply.Answer, it.Inputs)
				})
			}
			if msg.text != "" {
				body := msg.text
				if it.ComposerText != "" {
					body = it.ComposerText
				}
				a.messageText(s.Info.CWD, body, it.Inputs)
			}
		})
	})
}

func (a *App) agentRow(s *Session, it *codex.Item) {
	c := ui.Current()
	if strings.TrimSpace(it.Text) == "" {
		return
	}
	col := ui.Column().Style(style.Width(style.Fill), style.Padding(4, 0, 8, 0))

	options := *a.mdOptions(s)
	theme := *options.Theme
	width := a.contentWidth()
	bodyWidth := width - 2*minf(28, width*.045)
	// Let a prose column use most of the reading width while keeping space
	// for a short label column. The renderer scrolls wider tables sideways.
	theme.TableMaxColumn = maxf(12, bodyWidth*.8/theme.FontSize)
	options.Theme = &theme

	cwd := s.Info.CWD
	if cwd == "" {
		cwd = a.workdir()
	}
	options.LinkIcon = a.messageLinkIcon
	options.LinkMenu = func(m *ui.Menu, destination string) {
		a.conversationLinkMenu(m, c, cwd, destination)
	}
	options.OnLink = func(destination string) bool {
		if strings.HasPrefix(destination, "#") {
			return false
		}
		a.openConversationLink(c, cwd, destination)
		a.refresh()
		return true
	}
	col.Children(func() {
		options.Block = func(d *parser.Document, i int) bool {
			return a.referenceParagraph(cwd, d, i, a.dollars.items)
		}
		if it.Complete {
			markdown.View(it.Text, &options)
			return
		}
		// Seed a remounted stream with its existing text already shown.
		// Only a newly arrived reply should animate from the first word.
		existing := len(it.Text)
		if s.list.newReply == it {
			s.list.newReply = nil
			existing = 0
		}
		if ui.Untrack(c.Preferences).ReduceMotion {
			options.Reveal = &markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}
		}
		markdown.Stream(func() string {
			a.live.reply.read()
			return it.Text
		}, func() bool { return len(it.Text) == existing }, &options)
	})
}

func thinkingText(it *codex.Item) string {
	body := strings.TrimSpace(strings.Join(it.Summary, "\n\n"))
	if body == "" {
		body = strings.TrimSpace(strings.Join(it.Detail, "\n\n"))
	}
	return body
}

// thinkingRow is the Thinking component: one muted line while the trace is
// folded, and the trace itself behind a hairline when it is open. It has no
// card of its own, so a long turn reads as a sequence of steps rather than
// a stack of boxes.
func (a *App) thinkingRow(s *Session, it *codex.Item) {
	body := thinkingText(it)
	if body == "" {
		return
	}
	open := s.thinking[it.ID]
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		head := ui.ButtonBase().Style(style.Width(style.Fill), style.Height(28), style.Padding(0, 6), style.Gap(7), style.Radius(design.RadiusChip), style.Cursor(style.CursorPointer))
		hoverSurface(head, style.Transparent, design.Hover, design.Hover2)
		head.Children(func() {
			ui.Icon(kit.Sparkle).Style(style.FontSize(12), style.TextColor(design.Accent))
			ui.Text("思考").Style(style.FontSize(12), style.FontWeight(500), style.TextColor(design.Ink))
			preview := firstLineOf(body)

			if !open && preview != "" {
				ui.Text(preview).Style(style.FontSize(11.5), style.TextColor(design.Ink3), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.Grow(1), style.Margin(0, 0, 0, 4))
			} else {
				ui.Spacer().Style(style.Grow(1))
			}
			if !it.Complete {
				kit.Dots()
			}
			chev := ui.Icon(kit.ChevronRight).Style(style.FontSize(10.5), style.TextColor(design.Faint))
			if open {
				chev.Style(style.Rotate(90))
			}
		})
		head.OnClick(a.live.transcript.action(func() { s.thinking[it.ID] = !open }))

		if open && body != "" {
			trace := ui.Column().Style(style.Padding(0, 34, 8, 8), style.Gap(4), style.BorderColor(design.Line), style.BorderWidth(0, 0, 0, 1))
			trace.Children(func() {
				ui.Text(body).Style(style.FontSize(12.4), style.TextColor(design.Ink2), style.LineHeight(1.65), style.MaxLines(48)).Selectable()
			})
		}
	})
}

// compactChip is the Tool Chips primitive: a hairline chip sized to
// its content, with a monospaced label, an optional action, and a
// trailing status slot. Chips hug their text so a run of tool calls reads as
// a paragraph of actions rather than a column of bars.
func compactChip(ic *ui.SVG, label, action string, trailing func()) ui.Element {
	b := ui.Row().Style(style.Height(26), style.Padding(0, 8, 0, 8), style.Gap(6), style.Radius(design.RadiusChip), style.Background(design.Surface), style.Align(style.Center), style.AlignSelf(style.Start), style.MaxWidth(style.Percent(100)))

	b.Style(style.BorderWidth(1), style.BorderColor(design.Line))
	hoverSurface(b, design.Inset, design.Hover, design.Hover2)
	b.Children(func() {
		if ic != nil {
			ui.Icon(ic).Style(style.FontSize(11.5), style.TextColor(design.Ink3))
		}
		if action != "" {
			ui.Text(action).Style(style.FontSize(12), style.NoShrink(true), style.TextColor(design.Ink2))
		}
		ui.Text(label).Style(style.Font(design.Mono), style.FontSize(11.8), style.TextColor(design.Ink), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
		if trailing != nil {
			trailing()
		}
	})
	return b
}

// commandRow keeps the original invocation available even without output.
func (a *App) commandRow(s *Session, it *codex.Item) {
	open := s.output[it.ID]
	running := runningActivity(s, it)
	col := ui.Column().Style(style.Gap(0), style.Width(style.Fill))

	col.Style(ui.Animate(&ui.Transition{Animation: design.EaseOutStrong, Height: true}), style.Enter(style.Y(6), style.Opacity(0)))
	col.Children(func() {
		heading := describeCommand(it)
		hasDetails := it.Command != "" || it.Output != ""
		head := compactChip(heading.icon, heading.target, heading.action, func() {
			if heading.more > 0 {
				kit.Meta(fmt.Sprintf("+%d", heading.more)).Style(style.NoShrink(true)).Tooltip(fmt.Sprintf("另有 %d 条命令", heading.more))
			}
			if !running {
				switch it.Status {
				case "failed":
					ui.Icon(kit.Alert).Style(style.FontSize(11.5), style.TextColor(design.RedInk)).Label("失败").Tooltip("执行失败")
				case "declined":
					ui.Icon(kit.Stop).Style(style.FontSize(10), style.TextColor(design.Ink3)).Label("已拒绝").Tooltip("已拒绝")
				default:
					if activityDone(it) && (it.Status == "completed" || it.Status == "" || it.Status == "inProgress") {
						ui.Icon(kit.Check).Style(style.FontSize(11.5), style.TextColor(design.GreenInk)).Label("已完成").Tooltip("已完成")
					} else {
						ui.Icon(kit.Stop).Style(style.FontSize(10), style.TextColor(design.Ink3)).Label("已停止").Tooltip("已停止")
					}
				}
			}

			if hasDetails {
				chev := ui.Icon(kit.ChevronRight).Style(style.FontSize(10.5), style.TextColor(design.Faint))
				if open {
					chev.Style(style.Rotate(90))
				}
			}
		})
		if running {
			kit.Flow(head)
		}
		if !hasDetails {
			return
		}
		label := strings.TrimSpace(heading.action + " " + heading.target)
		kit.Pressable(head, label, a.live.transcript.action(func() { s.output[it.ID] = !open })).AccessSelected(open)
		if open {
			ui.Box().Style(style.Height(6))
			a.commandDetails(it)
		}
	})
}

// Give long scripts and output independent height limits so that the result
// stays in view even when the command contains a here-document.
func (a *App) commandDetails(it *codex.Item) {
	ui.Column().Style(style.Radius(design.RadiusCard), style.Background(design.Inset), style.BorderWidth(1), style.BorderColor(design.Line), style.Overflow(style.Clip), style.Padding(5, 12, 10, 12), style.Gap(5)).Children(func() {
		clipboard := ui.Current().Clipboard()
		ui.Row().Style(style.Align(style.Center), style.Gap(8), style.Height(24)).Children(func() {
			if it.Command != "" {
				ui.Text("命令").Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(design.Ink2))
			}
			if it.ExitCode != nil {
				ink := design.Ink3
				if *it.ExitCode != 0 {
					ink = design.RedInk
				}
				ui.Textf("退出码 %d", *it.ExitCode).Style(style.FontSize(11.5), style.TextColor(ink))
			}
			if it.Duration > 0 {
				ui.Text(humanDuration(it.Duration)).Style(style.FontSize(11.5), style.TextColor(design.Ink3))
			}
			ui.Spacer().Style(style.Grow(1))
			if it.Command != "" {
				kit.IconButtonSized(kit.Copy, 24, 13, design.Ink3, "复制命令", func() {
					clipboard.SetText(it.Command)
					a.setNotice("已复制命令")
				}).Label("复制命令")
			}
		})
		block := func(text func() string, height float32) {
			ui.ScrollView().Style(style.MaxHeight(height)).Children(func() {
				ui.Text(text).Style(style.Font(design.Mono), style.FontSize(12), style.TextColor(design.Ink), style.LineHeight(1.6), style.Width(style.Fill)).Selectable()
			})
		}
		if it.Command != "" {
			block(func() string { return it.Command }, 148)
		}
		// Keep the output's scroll view mounted while its text grows.
		output := func() string {
			a.live.commandOutput.read()
			return strings.TrimRight(it.Output, "\n")
		}
		ui.Show(func() bool { return output() != "" }, func() {
			ui.Box().Style(style.Height(1), style.Background(design.LineStrong), style.Margin(4, 0))
			ui.Text("输出").Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(design.Ink2))
			block(output, 260)
		})
	})
}

func (a *App) statusBadge(s *Session, it *codex.Item) {
	if !activityDone(it) {
		label := "已停止"
		if runningActivity(s, it) {
			label = "执行中"
			if strings.Contains(strings.ToLower(it.Tool), "wait") {
				label = "等待中"
			}
		}
		ui.Text(label).Style(style.FontSize(10.5), style.TextColor(design.Ink3)).Role(ui.RoleStatus)
		return
	}

	switch it.Status {
	case "inProgress", "":
		ui.Icon(kit.Check).Style(style.FontSize(11.5), style.TextColor(design.Green))
	case "completed":
		if it.Duration > 0 {
			ui.Text(humanDuration(it.Duration)).Style(style.Font(design.Mono), style.FontSize(10.5), style.TextColor(design.Ink3))
		}
		ui.Icon(kit.Check).Style(style.FontSize(11.5), style.TextColor(design.Green))
	case "failed":
		kit.StatusTag("失败", "red")
	case "declined":
		kit.StatusTag("已拒绝", "")
	default:
		kit.StatusTag(it.Status, "")
	}
}

// changeRow shows a patch as a Tool Chip with +/− counts and a Diff Table.
func (a *App) changeRow(s *Session, it *codex.Item) {
	if len(it.Changes) == 0 {
		if runningActivity(s, it) {
			kit.Flow(compactChip(kit.FileText, "正在修改文件", "", func() { a.statusBadge(s, it) }))
		}
		return
	}
	open := s.output[it.ID]
	adds, dels := 0, 0
	for _, ch := range it.Changes {
		adds += ch.Additions()
		dels += ch.Deletions()
	}
	col := ui.Column().Style(style.Gap(0), style.Width(style.Fill))

	col.Style(ui.Animate(&ui.Transition{Animation: design.EaseOutStrong, Height: true}), style.Enter(style.Y(6), style.Opacity(0)))
	col.Children(func() {
		name := it.Changes[0].RelativePath(s.Info.CWD)
		head := compactChip(kit.FileText, name, "", func() {
			if adds > 0 {
				ui.Textf("+%d", adds).Style(style.Font(design.Mono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(design.GreenInk))
			}
			if dels > 0 {
				ui.Textf("-%d", dels).Style(style.Font(design.Mono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(design.RedInk))
			}
			if len(it.Changes) > 1 {
				kit.Meta(fmt.Sprintf("+%d", len(it.Changes)-1))
			}
			chev := ui.Icon(kit.ChevronRight).Style(style.FontSize(10.5), style.TextColor(design.Faint))
			if open {
				chev.Style(style.Rotate(90))
			}
		})
		if runningActivity(s, it) {
			kit.Flow(head)
		}
		head = kit.Pressable(head, name, a.live.transcript.action(func() { s.output[it.ID] = !open }))

		if open {
			ui.Box().Style(style.Height(6))
			out := ui.Column().Style(style.Radius(design.RadiusCard), style.Background(design.Surface), style.BorderWidth(1), style.BorderColor(design.Line), style.Overflow(style.Clip), style.Padding(2, 0, 4, 0))
			out = design.Shadow(out, 2)
			out.Children(func() {
				for _, ch := range it.Changes {
					a.diffBody(ch.Diff)
				}
			})
		}
	})
}

// diffBody is the Diff Table's rows: pale green additions, pale red
// removals, hairline separators and JetBrains Mono throughout.
func (a *App) diffBody(diff string) {
	lines := strings.Split(strings.TrimRight(diff, "\n"), "\n")
	limit := len(lines)
	truncated := false
	if limit > 60 {
		limit, truncated = 60, true
	}
	ui.Column().Children(func() {
		for _, line := range lines[:limit] {
			switch {
			case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"),
				strings.HasPrefix(line, "diff --git"), strings.HasPrefix(line, "index "):
				continue
			}
			bg := style.Transparent
			color := design.Ink2
			switch {
			case strings.HasPrefix(line, "+"):
				bg, color = design.GreenTint, design.GreenInk
			case strings.HasPrefix(line, "-"):
				bg, color = design.RedTint, design.RedInk
			case strings.HasPrefix(line, "@@"):
				color, bg = design.AccentInk, design.AccentTint
			}
			ui.Text(line).Style(style.Font(design.Mono), style.FontSize(11), style.TextColor(color), style.Background(bg), style.Padding(1, 11), style.NoWrap(true)).Selectable()
		}
		if truncated {
			ui.Textf("还有 %d 行…", len(lines)-limit).Style(style.FontSize(10.5), style.TextColor(design.Ink3), style.Padding(4, 11))
		}
	})
}

// taskList shows the current turn's checklist above the composer.
func (a *App) taskList(s *Session) {
	steps := s.Plan
	done := 0
	for _, st := range steps {
		if strings.EqualFold(st.Status, "completed") {
			done++
		}
	}
	card := ui.Column().Style(style.Radius(design.RadiusCard), style.Background(design.Surface), style.BorderWidth(1), style.BorderColor(design.Line), style.Overflow(style.Clip))
	card = design.Shadow(card, 1)

	card.Style(ui.Animate(&ui.Transition{Animation: design.EaseOutStrong}), style.Enter(style.Y(8), style.Opacity(0)))
	card.Children(func() {
		header := ui.ButtonBase().Style(style.Width(style.Fill), style.Height(34), style.Padding(0, 12), style.Gap(8), style.Align(style.Center), style.Cursor(style.CursorPointer))
		hoverSurface(header, style.Transparent, design.Hover, design.Hover2)
		header.Label("待办任务").AccessSelected(s.planOpen).OnClick(a.live.turn.action(func() { s.planOpen = !s.planOpen }))
		header.Children(func() {
			ui.Icon(kit.Layers).Style(style.FontSize(12), style.TextColor(design.Ink3))
			ui.Text("待办任务").Style(style.FontSize(12), style.FontWeight(600), style.TextColor(design.Ink), style.Grow(1))
			ui.Textf("%d/%d", done, len(steps)).Style(style.Font(design.Mono), style.FontSize(10), style.TextColor(design.Ink3))
			chevron := ui.Icon(kit.ChevronRight).Style(style.FontSize(10), style.TextColor(design.Faint))
			if s.planOpen {
				chevron.Style(style.Rotate(90))
			}
		})
		if !s.planOpen {
			return
		}
		ui.ScrollView().Style(style.MaxHeight(150)).Children(func() {
			ui.Column().Style(style.Width(style.Fill)).Children(func() {
				for _, st := range steps {
					status := strings.ToLower(st.Status)
					tag, kind := "待办", ""
					switch status {
					case "completed":
						tag, kind = "完成", "green"
					case "inprogress":
						tag, kind = "进行中", "blue"
					}
					kit.Hairline()
					ui.Row().Style(style.Height(32), style.Padding(0, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
						switch status {
						case "completed":
							ui.Icon(kit.Check).Style(style.FontSize(12), style.TextColor(design.Green))
						case "inprogress":
							kit.StatusMark(kit.CircleDot, 12, design.Info, true)
						default:
							ui.Icon(kit.Circle).Style(style.FontSize(12), style.TextColor(design.Faint))
						}
						ui.Text(st.Step).Style(style.FontSize(12.2), style.TextColor(design.Ink), style.Grow(1), style.SingleLine(true), style.Ellipsis("…"))
						kit.StatusTag(tag, kind)
					})
				}
			})
		})
	})
}

// toolRow is a one-line Tool Chip for web searches, MCP calls and the like.
func (a *App) toolRow(s *Session, it *codex.Item) {
	ic := kit.Globe
	label := it.Title()
	switch it.Kind {
	case codex.KindMCPTool:
		ic = kit.Wrench
	case codex.KindWebSearch:
		ic = kit.Search
		label = "搜索 " + label
	case codex.KindImageView:
		ic = kit.Layers
		label = "查看图片"
	case codex.KindCompaction:
		ic = kit.Archive
	case codex.KindHookPrompt:
		ic, label = kit.Wrench, "钩子提示"
	}
	detail := strings.TrimSpace(strings.Join([]string{it.Args, it.Result}, "\n\n"))
	if it.Kind == codex.KindHookPrompt {
		detail = it.Text
	}
	open := s.output[it.ID]
	ui.Column().Style(style.Gap(5), style.Width(style.Fill)).Children(func() {
		chip := compactChip(ic, label, "", func() {
			if it.Status != "" || !activityDone(it) {
				a.statusBadge(s, it)
			}

			if detail != "" {
				chevron := ui.Icon(kit.ChevronRight).Style(style.FontSize(10), style.TextColor(design.Faint))
				if open {
					chevron.Style(style.Rotate(90))
				}
			}
		})
		if runningActivity(s, it) {
			kit.Flow(chip)
		}

		if !it.Complete && it.Output != "" {
			ui.Text(it.Output).Style(style.FontSize(11.5), style.TextColor(design.Ink3), style.SingleLine(true), style.Ellipsis("…"))
		}
		if detail == "" {
			return
		}
		kit.Pressable(chip, label, a.live.transcript.action(func() { s.output[it.ID] = !open }))

		if open {
			ui.ScrollView().Style(style.MaxHeight(180), style.Padding(8), style.Background(design.Inset), style.Radius(design.RadiusControl)).Children(func() {
				ui.Text(detail).Style(style.Font(design.Mono), style.FontSize(11.2), style.TextColor(design.Ink2)).Selectable()
			})
		}
	})
}

func firstLineOf(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if i := strings.IndexByte(s, '\n'); i > 0 {
		return strings.TrimSpace(s[:i])
	}
	if len(s) > 110 {
		return s[:110] + "…"
	}
	return s
}

func humanDuration(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return trimZero(fmt.Sprintf("%.1fs", d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd%02dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}

// spanText is how long something took in the unit a person would say it in:
// seconds under a minute, minutes under an hour, hours under a day, and days
// past that. A turn left open overnight should not read as "1439分…".
func spanText(d time.Duration) string {
	seconds := max(1, int(d.Round(time.Second)/time.Second))
	switch {
	case seconds < 60:
		return fmt.Sprintf("%d秒", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%d分%02d秒", seconds/60, seconds%60)
	case seconds < 86400:
		return fmt.Sprintf("%d小时%02d分", seconds/3600, seconds%3600/60)
	default:
		return fmt.Sprintf("%d天%d小时", seconds/86400, seconds%86400/3600)
	}
}
