package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"my-codex/internal/codex"
	"my-codex/internal/workspace"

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

func TestComposerPicker(t *testing.T) {
	a := New()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Justify(ui.End).Padding(16).Children(func() {
			a.composer(c)
		})
	}, 620, 470)
	const field = "描述你要做的事"
	if err := tt.Click(field); err != nil {
		t.Fatal(err)
	}
	input, _ := tt.Find(field)
	tt.Type("/")
	option, shown := tt.Find("/new")
	if !shown || option.Y+option.H > input.Y {
		t.Fatalf("command picker is not above input: option=%+v input=%+v", option, input)
	}
	if after, _ := tt.Find(field); after != input {
		t.Fatal("opening the command picker changed the input layout")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if a.draft != "" || a.pickerOpen || a.notice != "还没有可复制的内容" {
		t.Fatalf("keyboard selection did not run /copy: draft=%q open=%v notice=%q", a.draft, a.pickerOpen, a.notice)
	}

	tt.Type("查看 @home")
	a.mentionFiles = []string{"internal/agent/home.go"}
	tt.Frame()
	if err := tt.Click("home.go"); err != nil {
		t.Fatal(err)
	}
	if a.draft != "查看 " || a.pickerOpen || len(a.attachments) != 1 || a.attachments[0].Name != "home.go" {
		t.Fatalf("file selection: draft=%q open=%v attachments=%+v", a.draft, a.pickerOpen, a.attachments)
	}

	tt.Type("@")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.pickerOpen || a.draft != "查看 @" {
		t.Fatalf("escape changed draft or kept picker open: draft=%q open=%v", a.draft, a.pickerOpen)
	}
}

func TestPaneScrollbarsReachDividers(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	a.panel, a.treeOpen, a.themeMode, a.collapsed = PanelExplorer, true, "light", false
	a.groupExpanded[a.cwd] = true
	s := a.ensureSession(codex.SessionInfo{ID: "chat", CWD: a.cwd})
	a.current, a.page = s, PageChat
	for i := range 30 {
		name := fmt.Sprintf("File %02d.go", i)
		a.tree[a.cwd] = append(a.tree[a.cwd], workspace.Entry{Name: name, Path: filepath.Join(a.cwd, name)})
		info := codex.SessionInfo{ID: name, Name: fmt.Sprintf("Conversation %d", i), CWD: a.cwd}
		a.ensureSession(info)
		a.order = append(a.order, info.ID)
		s.Items = append(s.Items, &codex.Item{ID: name, Kind: codex.KindAgentMessage, Text: "Conversation response", Complete: true})
	}
	const windowWidth = 1620
	const height = 490
	tt := ui.NewTester(a.view, windowWidth, height)
	response, hasResponse := tt.Find("Conversation response")
	input, hasInput := tt.Find("描述你要做的事")
	if gap := input.X - response.X; !hasResponse || !hasInput || gap < 12 || gap > 18 {
		t.Fatalf("reply and input no longer share the centered column: reply=%+v, input=%+v", response, input)
	}
	tt.Move(windowWidth-12, 60)
	before := tt.Image()

	for _, pane := range []struct {
		name  string
		right int
	}{
		{"sidebar", int(a.sideW)},
		{"conversation", windowWidth - int(a.panelW+railWidth)},
		{"explorer", windowWidth - int(railWidth)},
	} {
		tt.Move(float32(pane.right-28), 214)
		after := tt.Image()
		changed := 0
		for y := 68; y < height-76; y++ {
			if before.RGBAAt(pane.right-2, y) != after.RGBAAt(pane.right-2, y) {
				changed++
			}
		}
		if changed < 30 {
			t.Errorf("%s scrollbar did not reach the divider (%d changed pixels)", pane.name, changed)
		}
	}
}

func TestConversationScrollsBehindComposer(t *testing.T) {
	a := New()
	a.collapsed = true
	s := a.ensureSession(codex.SessionInfo{ID: "chat"})
	a.current = s
	for i := range 25 {
		line := fmt.Sprintf("Transcript message %d", i)
		s.Items = append(s.Items, &codex.Item{ID: line, Kind: codex.KindAgentMessage, Text: line, Complete: true})
	}
	const height = 520
	var transcript ui.Rect
	view := func(c *ui.Context) {
		a.chat(c)
		transcript = s.list.Bounds(c)
	}
	tt := ui.NewTesterWith(view, 820, height, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.Frame()
	if transcript.Y+transcript.H != height {
		t.Fatalf("transcript ends at %v, want the pane bottom", transcript.Y+transcript.H)
	}
	checkTail := func() {
		t.Helper()
		last, hasLast := tt.Find("Transcript message 24")
		input, hasInput := tt.Find("描述你要做的事")
		if !hasLast || !hasInput || last.Y+last.H >= input.Y-12 {
			t.Fatalf("last message is covered at the end: message=%+v input=%+v", last, input)
		}
	}
	checkTail()
	input, _ := tt.Find("描述你要做的事")
	a.draft = strings.Repeat("New line\n", 7)
	tt.Frame()
	taller, _ := tt.Find("描述你要做的事")
	if taller.Y >= input.Y {
		t.Fatalf("test composer did not grow: before=%+v after=%+v", input, taller)
	}
	checkTail()

	base := tt.Image()
	tt.Scroll(410, 180, 0, -350)
	for range 12 {
		tt.Scroll(410, 180, 0, -4)
		shot := tt.Image()
		for y := height - 16 - 12; y < height; y++ {
			for x := int(taller.X) - 15; x < int(taller.X+taller.W)+15; x++ {
				if shot.RGBAAt(x, y) != base.RGBAAt(x, y) {
					t.Fatalf("transcript painted through the bottom mask at (%d, %d)", x, y)
				}
			}
		}
	}
}
