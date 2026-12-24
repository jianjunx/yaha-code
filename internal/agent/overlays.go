package agent

import (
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
				Ease:     design.CurveStrong,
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
	a.imagePreviewDialog(c)
}

// approvalCard is the Approval Card component: a raised white card, radio
// choices as plain rows, and a blue pill for the primary decision.
func (a *App) approvalCard(c *ui.Context, ap *Approval) {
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
			a.answer(ap, "")
		} else {
			a.answer(ap, closeDecision)
		}
	}
	card := ui.Column(c).Radius(design.RadiusCard).Background(design.Surface).Clip().Disabled(ap.Busy)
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
			if ap.Kind == "userInput" || ap.Kind == "elicitation" {
				kit.IconButtonSized(c, kit.Minus, 22, 11, design.Ink3, "收起表单", func() { ap.Minimized = true }).Label("收起表单")
			}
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
				if ap.Kind == "permissions" && ap.Detail != "" {
					ui.Scroll(c).FillWidth().MaxHeight(180).ScrollbarStyle(design.PaneScrollbar).Children(func() {
						ui.Text(c, ap.Detail).Font(design.Mono).FontSize(12).TextColor(design.Ink2).Selectable()
					})
				} else if ap.Detail != "" {
					ui.Text(c, ap.Detail).Font(design.Mono).FontSize(12).
						TextColor(design.Ink2).MaxLines(4).Selectable()
				}
			}
			if ap.Reason != "" && ap.Reason != ap.Detail {
				ui.Text(c, ap.Reason).FontSize(12).TextColor(design.Ink2).MaxLines(3)
			}
			if ap.CWD != "" {
				ui.Text(c, ap.CWD).Font(design.Mono).FontSize(10.5).
					TextColor(design.Ink3).SingleLine()
			}

			if ap.Kind == "elicitation" {
				a.elicitationCard(c, ap)
				return
			}
			if ap.Kind == "userInput" {
				a.questionForm(c, ap)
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
					kit.PillButton(c, decisionLabel(decision), false, func() { a.answer(ap, decision) })
				}
				for _, d := range decisions {
					decision := d
					if decision != "accept" {
						continue
					}
					kit.PillButton(c, decisionLabel(decision), true, func() { a.answer(ap, decision) })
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
	case "elicitation":
		return "表单"
	}
	return strings.ToUpper(kind)
}
