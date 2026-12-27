package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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
	session := &Session{Info: codex.SessionInfo{Agent: string(dshKind)}, Items: []*codex.Item{
		{TurnID: "old", Kind: codex.KindAgentMessage, Text: "previous"},
		{ID: "local-1", Kind: codex.KindUserMessage, Text: "check"},
		{TurnID: "one", Kind: codex.KindCommand, Output: "tool"},
		{TurnID: "one", Kind: codex.KindAgentMessage, Text: strings.Repeat("好", 1500)},
	}}
	req := predictionInput(session, "one")
	if req == nil || req.User != "check" || req.Reply != strings.Repeat("好", 1200) {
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

type predictionCLI struct {
	path         string
	err          error
	thread, turn string
}

func (c *predictionCLI) RequestPrediction(_ context.Context, thread, turn string) error {
	c.thread, c.turn = thread, turn
	return c.err
}
func (c *predictionCLI) BinaryPath() string { return c.path }

func TestPredictionCodexFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PROBE", dir)
	client := &predictionCLI{err: &codex.RPCError{Code: -32601}, path: fakeCompletionCLI(t, `
echo "$@" > "$PROBE/args"
cat > "$PROBE/input"
echo '构建应用'
`)}
	a, tt := predictionChat(t)
	p := a.prediction
	p.kind = agentapi.KindCodex
	session := &Session{Items: []*codex.Item{
		{TurnID: "old", Kind: codex.KindAgentMessage, Text: "previous"},
		{TurnID: "one", Kind: codex.KindUserMessage, Text: strings.Repeat("测", 500) + "extra"},
		{TurnID: "one", Kind: codex.KindCommand, Output: "private"},
		{TurnID: "one", Kind: codex.KindAgentMessage, Text: "测试通过"},
	}}
	requestCodexPrediction(t.Context(), client, "chat", "one", "chosen", predictionInput(session, "one"), func(text string) { a.showPrediction(p, text) })
	tt.Frame()
	if client.thread != "chat" || client.turn != "one" || !tt.HasText("构建应用") || !tt.HasText("Tab") || a.draft != "" {
		t.Fatalf("native request or preview: %+v, %v", client, tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if a.draft != "构建应用" || a.current.Active || a.prediction != nil {
		t.Fatalf("accepted draft=%q, active=%v", a.draft, a.current.Active)
	}
	args, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil || !strings.Contains(string(args), "exec --ephemeral") || !strings.Contains(string(args), "--model chosen -") || strings.Contains(string(args), "测试") {
		t.Fatalf("CLI arguments: %s (%v)", args, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "input"))
	_, body, ok := strings.Cut(string(data), "\n\n")
	var excerpt predictionExcerpt
	if err != nil || !ok || json.Unmarshal([]byte(body), &excerpt) != nil || excerpt.User != strings.Repeat("测", 500) || excerpt.Reply != "测试通过" || strings.Contains(body, "private") || strings.Contains(body, "previous") {
		t.Fatalf("unexpected prediction input: %s (%v)", body, err)
	}
}

func TestPredictionCodexAvoidsExtraRequests(t *testing.T) {
	missing := &codex.RPCError{Code: -32601}
	input := &predictionExcerpt{User: "test", Reply: "done"}
	for _, tc := range []struct {
		name  string
		err   error
		input *predictionExcerpt
		model string
	}{
		{"native", nil, input, "chosen"},
		{"other RPC error", &codex.RPCError{Code: -32603}, input, "chosen"},
		{"timeout", context.DeadlineExceeded, input, "chosen"},
		{"cancelled", missing, input, "chosen"},
		{"missing text", missing, nil, "chosen"},
		{"missing model", missing, input, ""},
		{"no suggestion", missing, input, "chosen"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "called")
			t.Setenv("MARKER", marker)
			client := &predictionCLI{err: tc.err, path: fakeCompletionCLI(t, "echo called >> \"$MARKER\"\necho NONE")}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.name == "cancelled" {
				cancel()
			}
			delivered := false
			requestCodexPrediction(ctx, client, "chat", "one", tc.model, tc.input, func(text string) {
				delivered = true
				if text != "" {
					t.Errorf("unexpected suggestion %q", text)
				}
			})
			if delivered != (tc.err != nil) {
				t.Fatal("only native success should wait for an update")
			}
			data, err := os.ReadFile(marker)
			if tc.name == "no suggestion" {
				if string(data) != "called\n" {
					t.Fatalf("expected one fallback, got %q", data)
				}
			} else if !os.IsNotExist(err) {
				t.Fatal("unexpected fallback")
			}
		})
	}
}
