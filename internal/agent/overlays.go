package agent

import (
	"fmt"
	"strings"
	"time"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/ui"
)

// overlays draws floating chrome: the toast, which is Beautiful UI's dark
// inverse surface with a short fade-up, and the settings sheet over it.
func (a *App) overlays(c *ui.Context) {
	if a.notice != "" {
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(26).AlignItems(ui.Center).Justify(ui.Center).
			PassThrough().Children(func() {
			card := ui.Row(c).Gap(7).Padding(8, 13).Radius(design.RadiusControl).
				Background(design.TooltipBg).AlignItems(ui.Center)
			card = design.Shadow(card, 4)
			card.Transition(ui.ElementTransition{
				Duration: design.Pop * time.Millisecond,
				Ease:     ui.CubicBezier(.23, 1, .32, 1),
				Enter:    &ui.Motion{Y: 8, Opacity: 0, Scale: .95},
				Exit:     &ui.Motion{Y: 6, Opacity: 1},
			})
			card.Children(func() {
				ui.Text(c, a.notice).FontSize(12).TextColor(design.TooltipFg)
			})
		})
	}
	if a.settingsOpen {
		a.settingsModal(c)
	}
	a.gitQuickCard(c)
}

// approvalCard is the Approval Card component: a raised white card, radio
// choices as plain rows, and a blue pill for the primary decision.
func (a *App) approvalCard(c *ui.Context) {
	ap := a.approval
	// Closing the card answers with a decision the server accepts, or with
	// an empty answer for a question.
	closeDecision := "cancel"
	for _, d := range ap.Decisions {
		if d != "accept" {
			closeDecision = d
			break
		}
	}
	closeAnswer := func() {
		if ap.Kind == "userInput" {
			a.answer("")
		} else {
			a.answer(closeDecision)
		}
	}
	card := ui.Column(c).Radius(design.RadiusCard).Background(design.Surface).Clip()
	card = design.Shadow(card, 4)
	card.Transition(ui.ElementTransition{
		Animation: &design.EaseOutStrong,
		Enter:     &ui.Motion{Y: 10, Opacity: 0, Scale: .97},
		Exit:      &ui.Motion{Y: 8, Opacity: 1},
	})
	card.Children(func() {
		// Header: a small tinted glyph marks the human-in-the-loop moment,
		// the card itself stays white so it reads as part of the page.
		ui.Row(c).Padding(11, 13).Gap(9).AlignItems(ui.Center).Children(func() {
			badge := ui.Box(c).Size(22, 22).Radius(design.RadiusChip).
				Background(design.OrangeTint).AlignItems(ui.Center).Justify(ui.Center)
			badge.Children(func() {
				ui.Icon(c, kit.Alert).FontSize(12).TextColor(design.Orange)
			})
			ui.Text(c, ap.Title).FontSize(12.8).FontWeight(600).TextColor(design.Ink).Grow(1)
			kit.StatusTag(c, kindLabel(ap.Kind), "orange")
			kit.IconButtonSized(c, kit.X, 22, 11, design.Ink3, "关闭", closeAnswer)
		})
		kit.Hairline(c)

		ui.Column(c).Padding(13, 13, 12, 13).Gap(9).Children(func() {
			switch ap.Kind {
			case "command":
				box := ui.Column(c).FillWidth().Radius(design.RadiusChip+4).
					Background(design.Inset).Border(1, design.Line).Padding(9, 11)
				box.Children(func() {
					ui.Text(c, ap.Detail).Font(design.Mono).FontSize(11.6).
						TextColor(design.Ink).MaxLines(6).Selectable().NoWrap()
				})
			case "fileChange", "permissions":
				if ap.Detail != "" {
					ui.Text(c, ap.Detail).Font(design.Mono).FontSize(12).
						TextColor(design.Ink2).MaxLines(4).Selectable()
				}
			case "userInput":
				ui.Text(c, ap.Detail).FontSize(13.5).TextColor(design.Ink).LineHeight(1.5)
			}
			if ap.Reason != "" && ap.Reason != ap.Detail {
				ui.Text(c, ap.Reason).FontSize(12).TextColor(design.Ink2).MaxLines(3)
			}
			if ap.CWD != "" {
				ui.Text(c, ap.CWD).Font(design.Mono).FontSize(10.5).
					TextColor(design.Ink3).SingleLine()
			}

			if ap.Kind == "userInput" && len(ap.Choices) > 0 {
				ui.Column(c).Gap(2).Margin(3, 0, 0, 0).Children(func() {
					for i, choice := range ap.Choices {
						value := choice
						opt := ui.ButtonBase(c).Height(32).FillWidth().PaddingX(10).Gap(10).
							Radius(design.RadiusControl).Cursor(ui.CursorPointer)
						hoverSurface(opt, ui.Transparent, design.Hover, design.Hover2)
						opt.Children(func() {
							ui.Icon(c, kit.CircleDot).FontSize(13).TextColor(design.Ink3)
							ui.Text(c, value).FontSize(12.5).TextColor(design.Ink).Grow(1).SingleLine()
							kit.Key(c, fmt.Sprint(i+1))
						})
						opt.Label(value)
						opt.OnClick(func() { a.answer(value) })
					}
					elseBtn := ui.ButtonBase(c).Height(28).FillWidth().PaddingX(10).Gap(8).
						Radius(design.RadiusChip).Cursor(ui.CursorPointer)
					hoverSurface(elseBtn, ui.Transparent, design.Hover, design.Hover2)
					elseBtn.Children(func() {
						ui.Icon(c, kit.Plus).FontSize(11).TextColor(design.Ink3)
						ui.Text(c, "其他…").FontSize(12.5).TextColor(design.Ink3).Grow(1)
					})
					elseBtn.Label("其他")
					elseBtn.OnClick(func() {
						a.setNotice("直接在输入框里写下你的选择，再发送")
					})
					ui.Row(c).Gap(8).Justify(ui.End).Margin(10, 0, 0, 0).Children(func() {
						kit.PillButton(c, "跳过", false, func() { a.answer("") })
						kit.PillButton(c, "继续", true, func() {
							if len(ap.Choices) > 0 {
								a.answer(ap.Choices[0])
							}
						})
					})
				})
				return
			}

			// The buttons are the decisions the server said it accepts, so the
			// card never offers a reply that would be refused.
			decisions := ap.Decisions
			if len(decisions) == 0 {
				decisions = []string{"accept", "decline"}
			}
			ui.Row(c).Gap(8).Justify(ui.End).Margin(4, 0, 0, 0).Children(func() {
				// Secondary decisions first, the primary "allow" last, as
				// macOS puts the default button at the right end.
				for _, d := range decisions {
					decision := d
					if decision == "accept" {
						continue
					}
					kit.PillButton(c, decisionLabel(decision), false, func() { a.answer(decision) })
				}
				for _, d := range decisions {
					decision := d
					if decision != "accept" {
						continue
					}
					kit.PillButton(c, decisionLabel(decision), true, func() { a.answer(decision) })
				}
			})
		})
	})
}

// decisionLabel is the button text for a decision the server accepts.
func decisionLabel(decision string) string {
	switch decision {
	case "accept":
		return "允许"
	case "acceptForSession":
		return "本次会话都允许"
	case "decline":
		return "拒绝"
	case "cancel":
		return "取消"
	}
	return decision
}

func kindLabel(kind string) string {
	switch kind {
	case "command":
		return "命令"
	case "fileChange":
		return "文件"
	case "permissions":
		return "权限"
	case "userInput":
		return "选择"
	}
	return strings.ToUpper(kind)
}
