package agent

import (
	"fmt"
	"strings"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type InputQuestion struct {
	ID       string
	Header   string
	Question string
	IsSecret bool
	Options  []InputOption
	Answer   string `json:"-"`
	Skipped  bool   `json:"-"`
}

type InputOption struct {
	Label       string
	Description string
}

func questionAnswers(questions []InputQuestion, submit bool) map[string]map[string][]string {
	answers := make(map[string]map[string][]string)
	if submit {
		for _, q := range questions {
			if answer := strings.TrimSpace(q.Answer); q.ID != "" && answer != "" {
				answers[q.ID] = map[string][]string{"answers": {answer}}
			}
		}
	}
	return answers
}

func (a *App) questionForm(ap *Approval) {
	if len(ap.Questions) == 0 {
		kit.PillButton("跳过", false, a.action(func() { a.answer(ap, "") }))
		return
	}
	ap.QuestionIndex = max(0, min(ap.QuestionIndex, len(ap.Questions)-1))
	q := &ap.Questions[ap.QuestionIndex]
	answer := a.inputSignal(&q.Answer)
	ui.ScrollView().Style(s.MaxHeight(240)).Children(func() {
		ui.Column().Key(fmt.Sprintf("%d:%s", ap.QuestionIndex, q.ID)).Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
			if q.Header != "" {
				ui.Text(q.Header).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(design.Muted))
			}
			ui.Text(q.Question).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(design.Ink))
			for _, opt := range q.Options {
				a.settingsRadio(opt.Label, opt.Description, q.Answer == opt.Label, func() {
					q.Answer = opt.Label
					q.Skipped = false
					if len(ap.Questions) > 1 && ap.QuestionIndex < len(ap.Questions)-1 {
						ap.QuestionIndex++
					}
				})
			}

			input := ui.TextInput(answer).Password(q.IsSecret).Placeholder("输入自定义答案").Style(s.Width(s.Percent(100))).Label("回答：" + q.Question)
			input.OnChange(func() { q.Skipped = false })
		})
	})
	advance := func(skip bool) {
		if skip {
			q.Answer = ""
			q.Skipped = true
		}
		if ap.QuestionIndex+1 < len(ap.Questions) {
			ap.QuestionIndex++
			return
		}
		a.answer(ap, "submit")
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Textf("%d / %d", ap.QuestionIndex+1, len(ap.Questions)).Style(s.Font(design.Mono), s.FontSize(11), s.TextColor(design.Muted))
		ui.Spacer().Style(s.Grow(1))
		if ap.QuestionIndex > 0 {
			kit.PillButton("上一步", false, a.action(func() { ap.QuestionIndex-- }))
		}
		kit.PillButton("跳过", false, a.action(func() { advance(true) }))
		label := "继续"
		if ap.QuestionIndex == len(ap.Questions)-1 {
			label = "提交答案"
		}
		kit.PillButton(label, true, a.action(func() { advance(false) })).Disabled(func() bool { return strings.TrimSpace(answer.Get()) == "" })
	})
}
