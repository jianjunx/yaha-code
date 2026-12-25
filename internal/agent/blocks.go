package agent

import (
	"fmt"
	"strings"
	"time"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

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
		s.md.Reveal = &markdown.Reveal{Unit: markdown.ByWord, CatchUp: 260e6, Fade: 240e6}
	}
	return &s.md
}

func (a *App) userRow(c *ui.Context, s *Session, it *codex.Item) {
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
	ui.Column(c).FillWidth().AlignItems(ui.End).Gap(6).Margin(8, 0, 12, 0).Children(func() {
		if len(images) > 0 {
			ui.Row(c).Key("message-images").FillWidth().Gap(6).Wrap().Justify(ui.End).Children(func() {
				for index, image := range images {
					c.Key(index)
					a.imageThumbnail(c, image, nil, 92, 68, "消息图片", nil)
				}
			})
		}
		if msg.text == "" && len(msg.replies) == 0 && len(files) == 0 {
			return
		}
		bubble := ui.Column(c).Key("message-bubble").MaxWidthPercent(82).Shrink(1).Padding(10, 16).Radius(design.RadiusCard, design.RadiusCard, design.RadiusXS, design.RadiusCard).
			Background(design.Bubble).Label("用户消息")
		bubble.Transition(ui.ElementTransition{
			Animation: &design.EaseOutStrong,
			Enter:     &ui.Motion{Y: 8, Opacity: 0, Scale: .98},
			Exit:      &ui.Motion{Opacity: 1},
		})
		bubble.Gap(6).Children(func() {
			if len(files) > 0 {
				ui.Row(c).Gap(6).Wrap().Children(func() {
					for _, attachment := range files {
						a.messageText(c, s.Info.CWD, fileChipText(attachment.path), nil)
					}
				})
			}
			for _, reply := range msg.replies {
				ui.Column(c).Gap(5).Children(func() {
					if reply.Question != "" {
						ui.Text(c, reply.Question).FontSize(12).LineHeight(1.4).TextColor(design.Muted).
							BorderWidth(0, 0, 0, 2).BorderColor(design.LineStrong).Padding(1, 0, 1, 8).Selectable()
					}
					a.messageText(c, s.Info.CWD, reply.Answer, it.Inputs)
				})
			}
			if msg.text != "" {
				body := msg.text
				if it.ComposerText != "" {
					body = it.ComposerText
				}
				a.messageText(c, s.Info.CWD, body, it.Inputs)
			}
		})
	})
}

func (a *App) agentRow(c *ui.Context, s *Session, it *codex.Item) {
	if strings.TrimSpace(it.Text) == "" {
		return
	}
	col := ui.Column(c).FillWidth().Padding(4, 0, 8, 0)
	col.Transition(ui.ElementTransition{
		Ease:     design.CurveOut,
		Duration: design.Base * time.Millisecond,
		Enter:    &ui.Motion{Y: 8, Opacity: 0},
		Exit:     &ui.Motion{},
	})
	type messageAnchor struct {
		slug    string
		version uint64
	}
	anchor := ui.Local(col, "conversation-anchor", func() messageAnchor { return messageAnchor{} })
	options := *a.mdOptions(s)
	theme := *options.Theme
	width := a.contentWidth(c)
	bodyWidth := width - 2*minf(28, width*.045)
	// Let a prose column use most of the reading width while keeping space
	// for a short label column. The renderer scrolls wider tables sideways.
	theme.TableMaxColumn = maxf(12, bodyWidth*.8/theme.FontSize)
	options.Theme = &theme
	options.Anchor, options.AnchorVersion = anchor.slug, anchor.version
	services := c.Services()
	cwd := s.Info.CWD
	if cwd == "" {
		cwd = a.workdir()
	}
	options.LinkIcon = a.messageLinkIcon
	options.LinkMenu = func(m *ui.Menu, destination string) {
		a.conversationLinkMenu(m, services, cwd, destination)
	}
	options.OnLink = func(destination string) {
		if slug, ok := strings.CutPrefix(destination, "#"); ok {
			anchor.slug = slug
			anchor.version++
			services.Invalidate()
			return
		}
		a.openConversationLink(services, cwd, destination)
	}
	col.Children(func() {
		options.Block = func(c *ui.Context, d *parser.Document, i int) bool {
			return a.referenceParagraph(c, cwd, d, i, a.dollars.items)
		}
		if it.Complete {
			markdown.View(c, it.Text, &options)
		} else {
			markdown.Stream(c, it.Text, &options)
		}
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
func (a *App) thinkingRow(c *ui.Context, s *Session, it *codex.Item) {
	body := thinkingText(it)
	if body == "" {
		return
	}
	open := s.thinking[it.ID]
	ui.Column(c).FillWidth().Children(func() {
		head := ui.ButtonBase(c).FillWidth().Height(28).Padding(0, 6).Gap(7).
			Radius(design.RadiusChip).Cursor(ui.CursorPointer)
		hoverSurface(head, ui.Transparent, design.Hover, design.Hover2)
		head.Children(func() {
			ui.Icon(c, kit.Sparkle).FontSize(12).TextColor(design.Accent)
			ui.Text(c, "思考").FontSize(12).FontWeight(500).TextColor(design.Ink)
			preview := firstLineOf(body)
			if !open && preview != "" {
				ui.Text(c, preview).FontSize(11.5).TextColor(design.Ink3).
					SingleLine().Ellipsis("…").Shrink(1).Grow(1).Margin(0, 0, 0, 4)
			} else {
				ui.Spacer(c).Grow(1)
			}
			if !it.Complete {
				kit.Dots(c)
			}
			chev := ui.Icon(c, kit.ChevronRight).FontSize(10.5).TextColor(design.Faint)
			if open {
				chev.Rotate(90)
			}
		})
		head.OnClick(func() { s.thinking[it.ID] = !open })

		if open && body != "" {
			trace := ui.Column(c).Padding(0, 34, 8, 8).Gap(4).
				BorderWidth(0, 0, 0, 1).BorderColor(design.Line)
			trace.Children(func() {
				ui.Text(c, body).FontSize(12.4).TextColor(design.Ink2).LineHeight(1.65).
					Selectable().MaxLines(48)
			})
		}
	})
}

// compactChip is the Tool Chips primitive: a hairline chip sized to
// its content, with a monospaced label, an optional muted meta pill, and a
// trailing status slot. Chips hug their text so a run of tool calls reads as
// a paragraph of actions rather than a column of bars.
func compactChip(c *ui.Context, ic *ui.SVG, label, detail string, trailing func()) ui.Element {
	b := ui.Row(c).Height(26).PaddingX(8).Gap(6).Radius(design.RadiusChip).
		Background(design.Surface).AlignItems(ui.Center).AlignSelf(ui.Start).MaxWidthPercent(100)
	b.Border(1, design.Line)
	hoverSurface(b, design.Inset, design.Hover, design.Hover2)
	b.Children(func() {
		if ic != nil {
			ui.Icon(c, ic).FontSize(11.5).TextColor(design.Ink3)
		}
		ui.Text(c, label).Font(design.Mono).FontSize(11.8).TextColor(design.Ink).
			SingleLine().Ellipsis("…").Shrink(1)
		if detail != "" {
			kit.Meta(c, detail)
		}
		if trailing != nil {
			trailing()
		}
	})
	return b
}

// commandRow is a Tool Chip for one shell command, expandable to its output.
func (a *App) commandRow(c *ui.Context, s *Session, it *codex.Item) {
	open := s.output[it.ID]
	running := runningActivity(s, it)
	col := ui.Column(c).Gap(0).FillWidth()
	col.Transition(ui.ElementTransition{
		Animation: &design.EaseOutStrong,
		Height:    true,
		Enter:     &ui.Motion{Y: 6, Opacity: 0},
		Exit:      &ui.Motion{},
	})
	col.Children(func() {
		head := compactChip(c, kit.Terminal, it.Title(), "", func() {
			if !running {
				switch it.Status {
				case "failed":
					ui.Icon(c, kit.Alert).FontSize(11.5).TextColor(design.RedInk).Label("失败").Tooltip("执行失败")
				case "declined":
					ui.Icon(c, kit.Stop).FontSize(10).TextColor(design.Ink3).Label("已拒绝").Tooltip("已拒绝")
				default:
					if activityDone(it) && (it.Status == "completed" || it.Status == "" || it.Status == "inProgress") {
						ui.Icon(c, kit.Check).FontSize(11.5).TextColor(design.GreenInk).Label("已完成").Tooltip("已完成")
					} else {
						ui.Icon(c, kit.Stop).FontSize(10).TextColor(design.Ink3).Label("已停止").Tooltip("已停止")
					}
				}
			}
			if it.Output != "" {
				chev := ui.Icon(c, kit.ChevronRight).FontSize(10.5).TextColor(design.Faint)
				if open {
					chev.Rotate(90)
				}
			}
		})
		if running {
			kit.Flow(head)
		}
		head = kit.Pressable(head, it.Title(), func() {
			if it.Output != "" {
				s.output[it.ID] = !open
			}
		})
		if open && it.Output != "" {
			ui.Box(c).Height(6)
			out := ui.Column(c).Radius(design.RadiusCard).Background(design.Inset).
				Border(1, design.Line).Clip().Padding(10, 12)
			out.Children(func() {
				ui.Scroll(c).MaxHeight(260).Children(func() {
					ui.Text(c, strings.TrimRight(it.Output, "\n")).Font(design.Mono).FontSize(12).
						TextColor(design.Ink).LineHeight(1.6).Selectable().NoWrap()
				})
			})
		}
	})
}

func (a *App) statusBadge(c *ui.Context, s *Session, it *codex.Item) {
	if !activityDone(it) {
		label := "已停止"
		if runningActivity(s, it) {
			label = "执行中"
			if strings.Contains(strings.ToLower(it.Tool), "wait") {
				label = "等待中"
			}
		}
		ui.Text(c, label).FontSize(10.5).TextColor(design.Ink3).Role(ui.RoleStatus)
		return
	}
	switch it.Status {
	case "inProgress", "":
		ui.Icon(c, kit.Check).FontSize(11.5).TextColor(design.Green)
	case "completed":
		if it.Duration > 0 {
			ui.Text(c, humanDuration(it.Duration)).Font(design.Mono).FontSize(10.5).TextColor(design.Ink3)
		}
		ui.Icon(c, kit.Check).FontSize(11.5).TextColor(design.Green)
	case "failed":
		kit.StatusTag(c, "失败", "red")
	case "declined":
		kit.StatusTag(c, "已拒绝", "")
	default:
		kit.StatusTag(c, it.Status, "")
	}
}

// changeRow shows a patch as a Tool Chip with +/− counts and a Diff Table.
func (a *App) changeRow(c *ui.Context, s *Session, it *codex.Item) {
	if len(it.Changes) == 0 {
		if runningActivity(s, it) {
			kit.Flow(compactChip(c, kit.FileText, "正在修改文件", "", func() { a.statusBadge(c, s, it) }))
		}
		return
	}
	open := s.output[it.ID]
	adds, dels := 0, 0
	for _, ch := range it.Changes {
		adds += ch.Additions()
		dels += ch.Deletions()
	}
	col := ui.Column(c).Gap(0).FillWidth()
	col.Transition(ui.ElementTransition{
		Animation: &design.EaseOutStrong,
		Height:    true,
		Enter:     &ui.Motion{Y: 6, Opacity: 0},
		Exit:      &ui.Motion{},
	})
	col.Children(func() {
		name := it.Changes[0].RelativePath(s.Info.CWD)
		head := compactChip(c, kit.FileText, name, "", func() {
			if adds > 0 {
				ui.Textf(c, "+%d", adds).Font(design.Mono).FontSize(10.5).
					FontWeight(500).TextColor(design.GreenInk)
			}
			if dels > 0 {
				ui.Textf(c, "-%d", dels).Font(design.Mono).FontSize(10.5).
					FontWeight(500).TextColor(design.RedInk)
			}
			if len(it.Changes) > 1 {
				kit.Meta(c, fmt.Sprintf("+%d", len(it.Changes)-1))
			}
			chev := ui.Icon(c, kit.ChevronRight).FontSize(10.5).TextColor(design.Faint)
			if open {
				chev.Rotate(90)
			}
		})
		if runningActivity(s, it) {
			kit.Flow(head)
		}
		head = kit.Pressable(head, name, func() { s.output[it.ID] = !open })
		if open {
			ui.Box(c).Height(6)
			out := ui.Column(c).Radius(design.RadiusCard).Background(design.Surface).
				Border(1, design.Line).Clip().Padding(2, 0, 4, 0)
			out = design.Shadow(out, 2)
			out.Children(func() {
				for _, ch := range it.Changes {
					a.diffBody(c, ch.Diff)
				}
			})
		}
	})
}

// diffBody is the Diff Table's rows: pale green additions, pale red
// removals, hairline separators and JetBrains Mono throughout.
func (a *App) diffBody(c *ui.Context, diff string) {
	lines := strings.Split(strings.TrimRight(diff, "\n"), "\n")
	limit := len(lines)
	truncated := false
	if limit > 60 {
		limit, truncated = 60, true
	}
	ui.Column(c).Children(func() {
		for _, line := range lines[:limit] {
			switch {
			case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"),
				strings.HasPrefix(line, "diff --git"), strings.HasPrefix(line, "index "):
				continue
			}
			bg := ui.Transparent
			color := design.Ink2
			switch {
			case strings.HasPrefix(line, "+"):
				bg, color = design.GreenTint, design.GreenInk
			case strings.HasPrefix(line, "-"):
				bg, color = design.RedTint, design.RedInk
			case strings.HasPrefix(line, "@@"):
				color, bg = design.AccentInk, design.AccentTint
			}
			ui.Text(c, line).Font(design.Mono).FontSize(11).TextColor(color).
				Background(bg).Padding(1, 11).NoWrap().Selectable()
		}
		if truncated {
			ui.Textf(c, "还有 %d 行…", len(lines)-limit).FontSize(10.5).
				TextColor(design.Ink3).Padding(4, 11)
		}
	})
}

// taskList shows the current turn's checklist above the composer.
func (a *App) taskList(c *ui.Context, s *Session) {
	steps := s.Plan
	done := 0
	for _, st := range steps {
		if strings.EqualFold(st.Status, "completed") {
			done++
		}
	}
	card := ui.Column(c).Radius(design.RadiusCard).Background(design.Surface).
		Border(1, design.Line).Clip()
	card = design.Shadow(card, 1)
	card.Transition(ui.ElementTransition{
		Animation: &design.EaseOutStrong,
		Enter:     &ui.Motion{Y: 8, Opacity: 0},
		Exit:      &ui.Motion{},
	})
	card.Children(func() {
		header := ui.ButtonBase(c).FillWidth().Height(34).Padding(0, 12).Gap(8).
			AlignItems(ui.Center).Cursor(ui.CursorPointer)
		hoverSurface(header, ui.Transparent, design.Hover, design.Hover2)
		header.Label("待办任务").AccessSelected(s.planOpen).OnClick(func() { s.planOpen = !s.planOpen })
		header.Children(func() {
			ui.Icon(c, kit.Layers).FontSize(12).TextColor(design.Ink3)
			ui.Text(c, "待办任务").FontSize(12).FontWeight(600).TextColor(design.Ink).Grow(1)
			ui.Textf(c, "%d/%d", done, len(steps)).Font(design.Mono).FontSize(10).
				TextColor(design.Ink3)
			chevron := ui.Icon(c, kit.ChevronRight).FontSize(10).TextColor(design.Faint)
			if s.planOpen {
				chevron.Rotate(90)
			}
		})
		if !s.planOpen {
			return
		}
		ui.Scroll(c).MaxHeight(150).Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				for _, st := range steps {
					status := strings.ToLower(st.Status)
					tag, kind := "待办", ""
					switch status {
					case "completed":
						tag, kind = "完成", "green"
					case "inprogress":
						tag, kind = "进行中", "blue"
					}
					kit.Hairline(c)
					ui.Row(c).Height(32).Padding(0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
						switch status {
						case "completed":
							ui.Icon(c, kit.Check).FontSize(12).TextColor(design.Green)
						case "inprogress":
							kit.StatusMark(c, kit.CircleDot, 12, design.Info, true)
						default:
							ui.Icon(c, kit.Circle).FontSize(12).TextColor(design.Faint)
						}
						ui.Text(c, st.Step).FontSize(12.2).TextColor(design.Ink).Grow(1).SingleLine().Ellipsis("…")
						kit.StatusTag(c, tag, kind)
					})
				}
			})
		})
	})
}

// toolRow is a one-line Tool Chip for web searches, MCP calls and the like.
func (a *App) toolRow(c *ui.Context, s *Session, it *codex.Item) {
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
	ui.Column(c).Gap(5).FillWidth().Children(func() {
		chip := compactChip(c, ic, label, "", func() {
			if it.Status != "" || !activityDone(it) {
				a.statusBadge(c, s, it)
			}
			if detail != "" {
				chevron := ui.Icon(c, kit.ChevronRight).FontSize(10).TextColor(design.Faint)
				if open {
					chevron.Rotate(90)
				}
			}
		})
		if runningActivity(s, it) {
			kit.Flow(chip)
		}
		if !it.Complete && it.Output != "" {
			ui.Text(c, it.Output).FontSize(11.5).TextColor(design.Ink3).SingleLine().Ellipsis("…")
		}
		if detail == "" {
			return
		}
		kit.Pressable(chip, label, func() { s.output[it.ID] = !open })
		if open {
			ui.Scroll(c).MaxHeight(180).Padding(8).Background(design.Inset).
				Radius(design.RadiusControl).Children(func() {
				ui.Text(c, detail).Font(design.Mono).FontSize(11.2).TextColor(design.Ink2).Selectable()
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
