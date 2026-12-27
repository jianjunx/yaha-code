package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
)

const predictionUpdate = `{"threadId":"chat","sourceTurnId":"one","result":{"type":"completed","text":"运行测试并检查结果"}}`

func predictionChat(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := New()
	a.conn, a.panel, a.page = ConnReady, PanelNone, PageChat
	a.agent = agentapi.KindClaude
	a.cli = stubEngine{a.agent}
	a.backends = map[agentapi.Kind]agentapi.Backend{a.agent: a.cli}
	a.preferences = map[agentapi.Kind]agentapi.Preferences{}
	a.current = a.ensureSession(codex.SessionInfo{ID: "chat", Agent: string(a.agent)})
	tt := ui.NewTesterWith(a.view, 1024, 590, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	if err := tt.Focus("描述你要做的事"); err != nil {
		t.Fatal(err)
	}
	a.onNotify("turn/started", json.RawMessage(`{"threadId":"chat","turn":{"id":"one"}}`))
	a.onNotify("turn/completed", json.RawMessage(`{"threadId":"chat","turn":{"id":"one","status":"completed"}}`))
	tt.Frame()
	t.Cleanup(a.dismissPrediction)
	return a, tt
}

func TestPredictionTabInsertsEditableDraft(t *testing.T) {
	a, tt := predictionChat(t)
	field := a.composition.element
	a.onNotify("thread/prediction/updated", json.RawMessage(predictionUpdate))
	tt.Frame()
	if !tt.HasText("运行测试并检查结果") || !tt.HasText("Tab") || !field.Valid() || !field.Focused() || a.draft != "" || a.composition.editor.Buffer.Len() != 0 {
		t.Fatalf("preview or focus: %v, draft=%q", tt.Texts(), a.draft)
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if a.draft != "运行测试并检查结果" || a.prediction != nil || a.current.Active || len(a.current.Items) != 0 {
		t.Fatalf("accept: %q, active=%v", a.draft, a.current.Active)
	}
	tt.Type("。")
	if a.draft != "运行测试并检查结果。" {
		t.Fatal(a.draft)
	}
}

func TestPredictionDismissal(t *testing.T) {
	for _, mode := range []string{"escape", "typing", "ime", "switch", "late", "new turn", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := predictionChat(t)
			update := func() { a.onNotify("thread/prediction/updated", json.RawMessage(predictionUpdate)); tt.Frame() }
			if mode != "late" && mode != "disabled" {
				update()
			}
			switch mode {
			case "escape":
				tt.Key(0, ui.KeyEscape)
			case "typing", "late":
				tt.Type("@")
			case "ime":
				tt.Compose("ni", 2)
			case "switch":
				a.resetThread()
				a.refresh()
			case "new turn":
				a.onNotify("turn/started", json.RawMessage(`{"threadId":"chat","turn":{"id":"two"}}`))
			case "disabled":
				off := false
				a.preferences[a.agent] = agentapi.Preferences{PromptSuggestions: &off}
			}
			tt.Frame()
			update()
			if tt.HasText("运行测试并检查结果") || a.prediction != nil {
				t.Fatal("a stale prediction survived", tt.Texts())
			}
			if mode == "ime" {
				if _, _, marked := a.composition.editor.MarkedRange(); !marked {
					t.Fatal("IME interrupted")
				}
			}
			if mode == "escape" && (a.draft != "" || a.composition.editor.Placeholder != composerPlaceholder) {
				t.Fatal("placeholder not restored")
			}
		})
	}
}

func TestPredictionIgnoresWrongTurnAndEmptyResult(t *testing.T) {
	a, tt := predictionChat(t)
	for _, data := range []string{strings.Replace(predictionUpdate, "one", "old", 1), strings.Replace(predictionUpdate, "chat", "other", 1)} {
		a.onNotify("thread/prediction/updated", json.RawMessage(data))
		tt.Frame()
		if a.prediction == nil || a.prediction.text != "" {
			t.Fatal("wrong prediction consumed")
		}
	}
	a.onNotify("thread/prediction/updated", json.RawMessage(`{"threadId":"chat","sourceTurnId":"one","result":{"type":"completed","text":null}}`))
	if a.prediction != nil {
		t.Fatal("empty result")
	}
}

func TestPredictionHarnessContext(t *testing.T) {
	session := &Session{sessionChoice: engineChoice{Model: "chosen"}, Items: []*codex.Item{
		{TurnID: "old", Kind: codex.KindAgentMessage, Text: "previous"},
		{ID: "local-1", Kind: codex.KindUserMessage, Text: "check"},
		{TurnID: "one", Kind: codex.KindCommand, Output: "tool"},
		{TurnID: "one", Kind: codex.KindAgentMessage, Text: strings.Repeat("好", 1500)},
	}}
	req := predictionInput(session, "one")
	if req == nil || req.Model != "chosen" || req.User != "check" || req.Reply != strings.Repeat("好", 1200) {
		t.Fatal(req)
	}
	if predictionInput(session, "next") != nil {
		t.Fatal("wrong turn")
	}
}

func TestPredictionSettingsPersistPerAgent(t *testing.T) {
	a, tt := newSettingsWindow(t, agentapi.KindCodex, agentapi.KindClaude, dshKind)
	for _, kind := range engineKinds {
		if a.preferences[kind].SuggestionsEnabled(kind) != (kind != dshKind) {
			t.Fatalf("unexpected default for %s", kind)
		}
	}
	for _, kind := range []agentapi.Kind{agentapi.KindClaude, dshKind} {
		clickSetting(t, tt, agentLabel(kind))
		clickSetting(t, tt, "连接")
		clickSetting(t, tt, "预测下一条输入")
	}
	flushState()
	prefs := New().preferences
	if !prefs[agentapi.KindCodex].SuggestionsEnabled(agentapi.KindCodex) || prefs[agentapi.KindClaude].SuggestionsEnabled(agentapi.KindClaude) || !prefs[dshKind].SuggestionsEnabled(dshKind) {
		t.Fatal("settings did not persist independently")
	}
}
