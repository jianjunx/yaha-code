package agent

import (
	"fmt"
	"strings"

	"my-codex/internal/design"
	"my-codex/internal/kit"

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

func (a *App) questionForm(c *ui.Context, ap *Approval) {
	if len(ap.Questions) == 0 {
		kit.PillButton(c, "跳过", false, func() { a.answer(ap, "") })
		return
	}
	ap.QuestionIndex = max(0, min(ap.QuestionIndex, len(ap.Questions)-1))
	q := &ap.Questions[ap.QuestionIndex]
	ui.Scroll(c).MaxHeight(240).Children(func() {
		ui.Column(c).Key(fmt.Sprintf("%d:%s", ap.QuestionIndex, q.ID)).Gap(8).FillWidth().Children(func() {
			if q.Header != "" {
				ui.Text(c, q.Header).FontSize(11).FontWeight(600).TextColor(design.Muted)
			}
			ui.Text(c, q.Question).FontSize(13).FontWeight(500).TextColor(design.Ink)
			for _, opt := range q.Options {
				settingsRadio(c, opt.Label, opt.Description, q.Answer == opt.Label, func() {
					q.Answer = opt.Label
					q.Skipped = false
					if len(ap.Questions) > 1 && ap.QuestionIndex < len(ap.Questions)-1 {
						ap.QuestionIndex++
					}
				})
			}
			input := ui.TextInput(c, &q.Answer).WidthPercent(100).Placeholder("输入自定义答案").Label("回答：" + q.Question)
			input.OnChange(func() { q.Skipped = false })
			if q.IsSecret {
				input.Password()
			}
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
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf("%d / %d", ap.QuestionIndex+1, len(ap.Questions))).Font(design.Mono).FontSize(11).TextColor(design.Muted)
		ui.Spacer(c).Grow(1)
		if ap.QuestionIndex > 0 {
			kit.PillButton(c, "上一步", false, func() { ap.QuestionIndex-- })
		}
		kit.PillButton(c, "跳过", false, func() { advance(true) })
		label := "继续"
		if ap.QuestionIndex == len(ap.Questions)-1 {
			label = "提交答案"
		}
		kit.PillButton(c, label, true, func() { advance(false) }).Disabled(strings.TrimSpace(q.Answer) == "")
	})
}
