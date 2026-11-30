package agent

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"my-codex/internal/codex"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestConversationDock(t *testing.T) {
	a := New()
	s := a.ensureSession(codex.SessionInfo{ID: "chat"})
	a.current = s
	s.Items = []*codex.Item{
		{ID: "reasoning", Kind: codex.KindReasoning, Summary: []string{"A reasoning step"}},
		{ID: "command", Kind: codex.KindCommand, Command: "A tool step"},
		{ID: "reply", Kind: codex.KindAgentMessage, Text: "An answer", Complete: true},
	}
	a.onNotify("turn/plan/updated", json.RawMessage(`{
		"threadId":"chat", "turnId":"turn", "plan":[{"step":"A pending task","status":"pending"}]
	}`))
	a.onRequest(codex.ServerRequest{ID: 7, Method: "item/tool/requestUserInput", Params: json.RawMessage(`{
		"threadId":"chat", "questions":[{"id":"first","question":"First question"},{"id":"second","question":"Second question"}]
	}`)})
	a.collapsed = true
	tt := ui.NewTester(a.chat, 620, 600)
	form, found := tt.Find("需要你的回答")
	input, inputFound := tt.Find("描述你要做的事")
	if !found || !inputFound || form.Y+form.H >= input.Y || input.H < 45 {
		t.Fatalf("form should float above a three-line input: form=%+v input=%+v", form, input)
	}
	if !tt.HasText("Second question") || tt.HasText("A tool step") || tt.HasText("A pending task") {
		t.Fatalf("form fields, activity or task visibility: %v", tt.Texts())
	}
	if err := tt.Click("待办任务"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("A pending task") {
		t.Fatal("expanded task list is missing its task")
	}
	if err := tt.Click("思考与工具 · 2 项"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("A tool step") {
		t.Fatal("expanded activity group is missing its command")
	}
}

func TestConversationAnswers(t *testing.T) {
	answers := questionAnswers([]InputQuestion{
		{ID: "one", Answer: "first choice"}, {ID: "two", Answer: " free text "},
	}, true)
	want := map[string]map[string][]string{
		"one": {"answers": {"first choice"}}, "two": {"answers": {"free text"}},
	}
	if !reflect.DeepEqual(answers, want) {
		t.Fatalf("answers = %#v", answers)
	}
	form, err := parseElicitation(json.RawMessage(`{
		"mode":"form","requestedSchema":{"required":["count"],"properties":{
			"count":{"type":"integer","minimum":1},
			"enabled":{"type":"boolean","default":false},
			"items":{"type":"array","items":{"enum":["a","b"]},"default":["b"]}
		}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := form.content(); err == nil {
		t.Fatal("accepted an empty required field")
	}
	form.Fields[0].Text = "2"
	values, err := form.content()
	wantValues := map[string]any{"count": float64(2), "enabled": false, "items": []string{"b"}}
	if err != nil || !reflect.DeepEqual(values, wantValues) {
		t.Fatalf("form response = %#v, %v", values, err)
	}
}

func TestComposerMentionToken(t *testing.T) {
	draft := "查看一下　@main.go"
	start, query, ok := mentionToken(draft)
	if !ok || query != "main.go" || draft[:start] != "查看一下　" {
		t.Fatalf("mention parsed as start=%d query=%q ok=%v", start, query, ok)
	}
}

func TestComposerPastesImage(t *testing.T) {
	a := New()
	tt := ui.NewTester(a.composer, 520, 220)
	var png = []byte{137, 80, 78, 71, 13, 10, 26, 10}
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, png))))
	if err := tt.Click("描述你要做的事"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyV)
	if len(a.attachments) != 1 || !a.attachments[0].Image {
		t.Fatalf("pasted attachments: %+v", a.attachments)
	}
	path := a.attachments[0].Path
	t.Cleanup(func() { _ = os.Remove(path) })
	if got, err := os.ReadFile(path); err != nil || !reflect.DeepEqual(got, png) {
		t.Fatalf("clipboard image bytes: %v, %v", got, err)
	}
}
