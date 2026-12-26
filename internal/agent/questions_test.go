package agent

import (
	"fmt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"my-codex/internal/codex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestApprovalCardShowsOneQuestionAndKeepsAnswers(t *testing.T) {
	a := New()
	ap := &Approval{Kind: "userInput", Title: "需要你的回答", Questions: []InputQuestion{
		{ID: "one", Question: "选择需求编号", Options: []InputOption{{Label: "p26_125734"}}},
		{ID: "two", Question: "填写 PRD 路径"},
		{ID: "three", Question: "是否评审原型", Options: []InputOption{{Label: "yes"}, {Label: "no"}}},
	}}
	tt := ui.NewTester(a.mount(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.End)).Children(func() { a.approvalCard(ap) })
	}), 700, 550)
	if !tt.HasText("1 / 3") || !tt.HasText("选择需求编号") || tt.HasText("填写 PRD 路径") {
		t.Fatalf("not a step card: %v", tt.Texts())
	}
	_ = tt.Click("继续")
	if ap.QuestionIndex != 0 {
		t.Fatal("advanced without an answer")
	}
	if err := tt.Click("p26_125734"); err != nil {
		t.Fatal(err)
	}
	if ap.QuestionIndex != 1 || !tt.HasText("2 / 3") || tt.HasText("选择需求编号") {
		t.Fatal("question did not advance")
	}
	if err := tt.Click("回答：填写 PRD 路径"); err != nil {
		t.Fatal(err)
	}
	tt.Type("docs/prd/需求.md")
	if err := tt.Click("上一步"); err != nil {
		t.Fatal(err)
	}
	if ap.Questions[0].Answer != "p26_125734" || ap.Questions[1].Answer != "docs/prd/需求.md" {
		t.Fatalf("answers lost: %+v", ap.Questions)
	}
	_ = tt.Click("p26_125734")
	_ = tt.Click("继续")
	if !tt.HasText("3 / 3") || !tt.HasText("提交答案") || !tt.HasText("是否评审原型") {
		t.Fatalf("last question missing: %v", tt.Texts())
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		tt.Advance(300 * time.Millisecond)
		f, err := os.Create(filepath.Join(dir, "approval-question-steps.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := pngEncode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSkippingOneQuestionPreservesOtherAnswers(t *testing.T) {
	a := New()
	ap := &Approval{Kind: "userInput", Questions: []InputQuestion{{ID: "one", Question: "Optional", Answer: "old"}, {ID: "two", Question: "Required", Answer: "kept"}}}
	tt := ui.NewTester(a.mount(func() { a.questionForm(ap) }), 600, 350)
	if err := tt.Click("跳过"); err != nil {
		t.Fatal(err)
	}
	if ap.QuestionIndex != 1 || ap.Questions[0].Answer != "" || !ap.Questions[0].Skipped || ap.Questions[1].Answer != "kept" {
		t.Fatalf("skip lost answers: %+v", ap)
	}
	if text := encodeAsyncAnswers(ap.Questions); text == "" {
		t.Fatal("skipped asynchronous question prevented submission")
	}
	answers := questionAnswers(ap.Questions, true)
	if len(answers) != 1 || len(answers["two"]["answers"]) != 1 {
		t.Fatal("native question reply included a skipped answer")
	}
}

func TestOptionChoicesAdvanceButNeverSubmitAutomatically(t *testing.T) {
	a := New()
	s := a.ensureSession(codex.SessionInfo{ID: "questions"})
	a.current = s
	ap := &Approval{Kind: "userInput", AsyncItem: "async-form", ThreadID: s.Info.ID, Questions: []InputQuestion{
		{ID: "one", Question: "第一题", Options: []InputOption{{Label: "选项一"}}},
		{ID: "two", Question: "第二题", Options: []InputOption{{Label: "选项二"}}},
		{ID: "three", Question: "第三题", Options: []InputOption{{Label: "选项三"}}},
	}}
	a.approvals = []*Approval{ap}
	tt := ui.NewTester(a.mount(func() { a.questionForm(ap) }), 650, 400)
	for i, label := range []string{"选项一", "选项二", "选项三"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if ap.QuestionIndex != min(i+1, 2) {
			t.Fatalf("wrong page after selecting %s: %d", label, ap.QuestionIndex)
		}
		if ap.Busy || a.notice != "" || len(a.approvals) != 1 {
			t.Fatal("selecting an option submitted the form")
		}
	}
	if !tt.HasText("提交答案") || ap.Questions[2].Answer != "选项三" {
		t.Fatal("last answer was not left for manual submission")
	}
	ap.Questions = ap.Questions[:1]
	ap.QuestionIndex = 0
	a.refresh()
	tt.Frame()
	if err := tt.Click("选项一"); err != nil {
		t.Fatal(err)
	}
	if ap.QuestionIndex != 0 || a.notice != "" || ap.Busy {
		t.Fatal("single-question form submitted automatically")
	}
}

func TestFormMinimizesToRightWithoutLosingAnswers(t *testing.T) {
	a := New()
	a.collapsed = true
	s := a.ensureSession(codex.SessionInfo{ID: "minimize"})
	a.current = s
	for i := range 18 {
		text := fmt.Sprintf("正文段落 %d", i)
		s.Items = append(s.Items, &codex.Item{ID: text, Kind: codex.KindAgentMessage, Text: text, Complete: true})
	}
	ap := &Approval{Kind: "userInput", Title: "需要你的回答", ThreadID: s.Info.ID, Questions: []InputQuestion{
		{ID: "one", Question: "选择方案", Options: []InputOption{{Label: "方案 A"}}},
		{ID: "two", Question: "补充说明"},
	}}
	a.approvals = []*Approval{ap}
	tt := ui.NewTesterWith(a.mount(a.chat), 800, 650, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	if err := tt.Click("方案 A"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("回答：补充说明"); err != nil {
		t.Fatal(err)
	}
	tt.Type("保留这个答案")
	if err := tt.Click("收起表单"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !ap.Minimized || tt.HasText("补充说明") || len(a.approvals) != 1 {
		t.Fatal("minimizing dismissed the request or left the form open")
	}
	button, hasButton := tt.Find("展开表单")
	input, hasInput := tt.Find("描述你要做的事")
	paragraph, hasParagraph := tt.Find("正文段落 17")
	if !hasButton || !hasInput || !hasParagraph || button.X < input.X+input.W-60 || button.Y+button.H >= input.Y || button.W > 36 || paragraph.Y+paragraph.H >= button.Y {
		t.Fatalf("minimized form covered content or moved from the right corner: button=%v input=%v paragraph=%v", button, input, paragraph)
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "form-minimized-right.png")
	}
	if err := tt.Click("展开表单"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ap.Minimized || ap.QuestionIndex != 1 || ap.Questions[0].Answer != "方案 A" || ap.Questions[1].Answer != "保留这个答案" || !tt.HasText("补充说明") {
		t.Fatalf("restored form lost its current question or answers: %+v", ap)
	}
}

func TestApprovalAnswerSurvivesIncomingUpdate(t *testing.T) {
	a := New()
	ap := &Approval{Questions: []InputQuestion{{ID: "one", Question: "地址"}, {ID: "two", Question: "下一题"}}}
	tt := ui.NewTester(a.mount(func() { a.questionForm(ap) }), 600, 320)
	if err := tt.Click("回答：地址"); err != nil {
		t.Fatal(err)
	}
	tt.Type("AB")
	tt.Key(0, ui.KeyLeft)
	a.refresh()
	tt.Frame()
	tt.Type("中")
	if got := ap.Questions[0].Answer; got != "A中B" {
		t.Fatalf("answer after refresh: %q", got)
	}
	if err := tt.Click("继续"); err != nil {
		t.Fatal(err)
	}
	if ap.QuestionIndex != 1 || a.inputs[&ap.Questions[0].Answer] != nil {
		t.Fatal("previous question still mounted")
	}
}
