package agent

import (
	"strings"
	"time"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// overlays draws the toast and the settings sheet above the workspace.
func (a *App) overlays() {
	a.live.notice.show(a.noticeToast)
	if a.settingsOpen {
		a.settingsModal()
	}
	a.gitQuickCard()
	a.imagePreviewDialog()
}

func (a *App) noticeToast() {
	if a.notice != "" {
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(26), s.Align(s.Center), s.Justify(s.Center)).
			PassThrough(true).Children(func() {
			card := ui.Row().Style(s.Gap(7), s.Padding(8, 13), s.Radius(design.RadiusControl), s.Background(design.TooltipBg), s.Align(s.Center))
			card = design.Shadow(card, 4)

			card.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: design.Pop * time.Millisecond, Ease: design.CurveStrong}}), s.Enter(s.Y(8), s.Opacity(0), s.Scale(.95)), s.Exit(s.Y(6)))
			card.Children(func() {
				ui.Text(a.notice).Style(s.FontSize(12), s.TextColor(design.TooltipFg))
			})
		})
	}
}

// approvalCard groups the requested action with its available decisions.
func (a *App) approvalCard(ap *Approval) {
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
	card := ui.Column().Style(s.Radius(design.RadiusCard), s.Background(design.Elevated), s.BorderWidth(1), s.BorderColor(design.OverlayLine), s.Overflow(s.Clip)).Disabled(ap.Busy)
	card = design.Shadow(card, 4)

	card.Style(ui.Animate(&ui.Transition{Animation: design.EaseOutStrong}), s.Enter(s.Y(10), s.Opacity(0), s.Scale(.97)), s.Exit(s.Y(8)))
	card.Children(func() {
		// Keep the warning tint local to the approval icon and status.
		ui.Row().Style(s.Padding(11, 13), s.Gap(9), s.Align(s.Center)).Children(func() {
			badge := ui.Box().Style(s.Width(22), s.Height(22), s.Radius(design.RadiusChip), s.Background(design.OrangeTint), s.Align(s.Center), s.Justify(s.Center))
			badge.Children(func() {
				ui.Icon(kit.Alert).Style(s.FontSize(12), s.TextColor(design.OrangeInk))
			})
			ui.Text(ap.Title).Style(s.FontSize(12.8), s.FontWeight(600), s.TextColor(design.Ink), s.Grow(1))
			kit.StatusTag(kindLabel(ap.Kind), "orange")
			if ap.Kind == "userInput" || ap.Kind == "elicitation" {
				kit.IconButtonSized(kit.Minus, 22, 14, design.Ink3, "收起表单", func() {
					ap.Minimized = true
					a.live.refreshTurn()
				}).Label("收起表单")
			}
			kit.IconButtonSized(kit.X, 22, 14, design.Ink3, "关闭", a.action(closeAnswer))
		})
		kit.Hairline()

		ui.Column().Style(s.Padding(13, 13, 12, 13), s.Gap(9)).Children(func() {
			switch ap.Kind {
			case "command":
				box := ui.Column().Style(s.Width(s.Fill), s.Radius(design.RadiusChip+4), s.Background(design.Inset), s.BorderWidth(1), s.BorderColor(design.Line), s.Padding(9, 11))
				box.Children(func() {
					ui.Text(ap.Detail).Style(s.Font(design.Mono), s.FontSize(11.6), s.TextColor(design.Ink), s.MaxLines(6), s.NoWrap(true)).Selectable()
				})
			case "fileChange", "permissions":
				if ap.Kind == "permissions" && ap.Detail != "" {
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(180)).ScrollbarStyle(design.PaneScrollbar).Children(func() {
						ui.Text(ap.Detail).Style(s.Font(design.Mono), s.FontSize(12), s.TextColor(design.Ink2)).Selectable()
					})
				} else if ap.Detail != "" {
					ui.Text(ap.Detail).Style(s.Font(design.Mono), s.FontSize(12), s.TextColor(design.Ink2), s.MaxLines(4)).Selectable()
				}
			}

			if ap.Reason != "" && ap.Reason != ap.Detail {
				ui.Text(ap.Reason).Style(s.FontSize(12), s.TextColor(design.Ink2), s.MaxLines(3))
			}

			if ap.CWD != "" {
				ui.Text(ap.CWD).Style(s.Font(design.Mono), s.FontSize(10.5), s.TextColor(design.Ink3), s.SingleLine(true))
			}

			if ap.Kind == "elicitation" {
				a.elicitationCard(ap)
				return
			}
			if ap.Kind == "userInput" {
				a.questionForm(ap)
				return
			}

			// The buttons are the decisions the server said it accepts, so the
			// card never offers a reply that would be refused.
			decisions := ap.Decisions
			if len(decisions) == 0 {
				decisions = []string{"accept", "decline"}
			}
			ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Margin(4, 0, 0, 0)).Children(func() {
				// Secondary decisions first, the primary "allow" last, as
				// macOS puts the default button at the right end.
				for _, d := range decisions {
					decision := d
					if decision == "accept" {
						continue
					}
					kit.PillButton(decisionLabel(decision), false, a.action(func() { a.answer(ap, decision) }))
				}
				for _, d := range decisions {
					decision := d
					if decision != "accept" {
						continue
					}
					kit.PillButton(decisionLabel(decision), true, a.action(func() { a.answer(ap, decision) }))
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
