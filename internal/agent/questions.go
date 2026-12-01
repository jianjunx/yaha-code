package agent

import (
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
	ui.Scroll(c).MaxHeight(240).Children(func() {
		ui.Column(c).Gap(12).FillWidth().Children(func() {
			for i := range ap.Questions {
				q := &ap.Questions[i]
				ui.Column(c).Key(q.ID).Gap(5).FillWidth().Children(func() {
					if q.Header != "" {
						ui.Text(c, q.Header).FontSize(11).FontWeight(600).TextColor(design.Muted)
					}
					ui.Text(c, q.Question).FontSize(13).TextColor(design.Ink)
					for _, opt := range q.Options {
						settingsRadio(c, opt.Label, opt.Description, q.Answer == opt.Label, func() {
							q.Answer = opt.Label
						})
					}
					input := ui.TextInput(c, &q.Answer).WidthPercent(100).
						Placeholder("输入自定义答案").Label(q.Question)
					if q.IsSecret {
						input.Password()
					}
				})
			}
		})
	})
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		kit.PillButton(c, "跳过", false, func() { a.answer(ap, "") })
		kit.PillButton(c, "提交答案", true, func() { a.answer(ap, "submit") })
	})
}
