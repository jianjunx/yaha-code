package agent

import (
	"context"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"

	"github.com/egoist/mygo/ui"
)

// stubEngine is a backend that starts nothing: the UI tests only need to
// know an engine is ready and which one the composer picked.
type stubEngine struct{ kind agentapi.Kind }

func (s stubEngine) Kind() agentapi.Kind                                { return s.kind }
func (s stubEngine) Label() string                                      { return agentLabel(s.kind) }
func (s stubEngine) BinaryPath() string                                 { return "" }
func (s stubEngine) Stderr() string                                     { return "" }
func (s stubEngine) Done() <-chan struct{}                              { return nil }
func (s stubEngine) Close() error                                       { return nil }
func (s stubEngine) Initialize(context.Context, codex.ClientInfo) error { return nil }
func (s stubEngine) SetHooks(func(string, json.RawMessage), func(codex.ServerRequest), func(string)) {
}
func (s stubEngine) ListThreads(context.Context, bool, int) ([]codex.SessionInfo, error) {
	return nil, nil
}
func (s stubEngine) ListModels(context.Context) ([]codex.Model, error) { return nil, nil }
func (s stubEngine) ReadAccount(context.Context) (codex.Account, bool, error) {
	return codex.Account{}, false, nil
}
func (s stubEngine) ReadConfig(context.Context) (codex.Config, error) { return codex.Config{}, nil }
func (s stubEngine) ReadRateLimits(context.Context) (codex.RateLimits, error) {
	return codex.RateLimits{}, nil
}
func (s stubEngine) StartThread(context.Context, codex.ThreadOptions) (codex.SessionInfo, error) {
	return codex.SessionInfo{}, nil
}
func (s stubEngine) ResumeThread(context.Context, string, codex.ResumeOptions) (codex.SessionInfo, []codex.Turn, error) {
	return codex.SessionInfo{}, nil, nil
}
func (s stubEngine) OpenThread(context.Context, string) (codex.SessionInfo, []codex.Turn, bool, error) {
	return codex.SessionInfo{}, nil, false, nil
}
func (s stubEngine) ListTurns(context.Context, string, int) ([]codex.Turn, error) {
	return nil, nil
}
func (s stubEngine) StartTurn(context.Context, string, string, codex.TurnOptions) (string, error) {
	return "", nil
}
func (s stubEngine) SteerTurn(context.Context, string, string, string, codex.TurnOptions) error {
	return nil
}
func (s stubEngine) InterruptTurn(context.Context, string, string) error { return nil }
func (s stubEngine) SetThreadName(context.Context, string, string) error { return nil }
func (s stubEngine) ArchiveThread(context.Context, string, bool) error   { return nil }
func (s stubEngine) DeleteThread(context.Context, string) error          { return nil }
func (s stubEngine) Respond(int64, any) error                            { return nil }
func (s stubEngine) RespondError(int64, int, string) error               { return nil }

func TestPickAgentFallbacks(t *testing.T) {
	both := map[agentapi.Kind]agentapi.Backend{
		agentapi.KindCodex:  stubEngine{agentapi.KindCodex},
		agentapi.KindClaude: stubEngine{agentapi.KindClaude},
	}
	onlyClaude := map[agentapi.Kind]agentapi.Backend{agentapi.KindClaude: stubEngine{agentapi.KindClaude}}
	onlyCodex := map[agentapi.Kind]agentapi.Backend{agentapi.KindCodex: stubEngine{agentapi.KindCodex}}

	cases := []struct {
		name  string
		want  agentapi.Kind
		ready map[agentapi.Kind]agentapi.Backend
		got   agentapi.Kind
	}{
		{"default is codex", agentapi.KindNone, both, agentapi.KindCodex},
		{"saved claude wins", agentapi.KindClaude, both, agentapi.KindClaude},
		{"codex missing falls to claude", agentapi.KindNone, onlyClaude, agentapi.KindClaude},
		{"claude missing falls to codex", agentapi.KindClaude, onlyCodex, agentapi.KindCodex},
		{"neither installed", agentapi.KindNone, map[agentapi.Kind]agentapi.Backend{}, agentapi.KindNone},
	}
	for _, c := range cases {
		if got := pickAgent(c.want, c.ready); got != c.got {
			t.Errorf("%s: pickAgent = %q, want %q", c.name, got, c.got)
		}
	}
}

func TestAgentChipSwitchesEngine(t *testing.T) {
	a := New()
	a.collapsed = true
	a.conn = ConnReady
	a.themeMode = "light"
	a.backends = map[agentapi.Kind]agentapi.Backend{
		agentapi.KindCodex:  stubEngine{agentapi.KindCodex},
		agentapi.KindClaude: stubEngine{agentapi.KindClaude},
	}
	a.agent = agentapi.KindCodex
	a.cli = a.backends[agentapi.KindCodex]

	tt := ui.NewTester(a.home, 1000, 760)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Codex") {
		t.Fatalf("the new-task bar should name the picked engine: %v", tt.Texts())
	}

	if err := tt.Click("选择 Agent"); err != nil {
		t.Fatalf("open the agent picker: %v", err)
	}
	if !tt.HasText("Claude Code") {
		t.Fatalf("the picker should list Claude Code: %v", tt.Texts())
	}
	if dir := os.Getenv("MYCODEX_AGENT_RENDER"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, theme := range []string{"light", "dark"} {
			a.themeMode = theme
			tt.Frame()
			img := ui.Render(a.view, 1000, 760, 1)
			f, err := os.Create(filepath.Join(dir, "agent-menu-"+theme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, img); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
	if err := tt.Click("Claude Code"); err != nil {
		t.Fatalf("pick Claude Code: %v", err)
	}
	if a.agent != agentapi.KindClaude {
		t.Fatalf("agent = %q", a.agent)
	}
	if a.cli != a.backends[agentapi.KindClaude] {
		t.Fatal("the composer still points at Codex")
	}
	if got := a.currentProjectOptions().Agent; got != string(agentapi.KindClaude) {
		t.Fatalf("project options agent = %q", got)
	}

	tt.Frame()
	tt.Frame()
	if !tt.HasText("Claude Code") {
		t.Fatalf("the chip should show the new engine: %v", tt.Texts())
	}
	if dir := os.Getenv("MYCODEX_AGENT_RENDER"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, theme := range []string{"light", "dark"} {
			a.themeMode = theme
			img := ui.Render(a.view, 1180, 860, 1)
			f, err := os.Create(filepath.Join(dir, "agent-chip-"+theme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, img); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
}

// A Codex thread must stay Codex: the list says who owns it, and a row that
// never learned its owner keeps the composer it was drafted on.
func TestThreadOwnershipStaysWithItsEngine(t *testing.T) {
	a := New()
	a.backends = map[agentapi.Kind]agentapi.Backend{
		agentapi.KindCodex:  stubEngine{agentapi.KindCodex},
		agentapi.KindClaude: stubEngine{agentapi.KindClaude},
	}
	a.agent = agentapi.KindClaude
	a.cli = a.backends[agentapi.KindClaude]

	// Drafted, not started: it belongs to whatever the composer shows.
	draft := a.ensureSession(codex.SessionInfo{CWD: "/tmp", UpdatedAt: time.Now()})
	if got := a.backendForSession(draft).Kind(); got != agentapi.KindClaude {
		t.Fatalf("an unstarted row routed to %q", got)
	}
	// A stored thread whose owner predates the second engine is Codex's.
	old := a.ensureSession(codex.SessionInfo{ID: "codex-0", CWD: "/tmp", UpdatedAt: time.Now()})
	if got := a.backendForSession(old).Kind(); got != agentapi.KindCodex {
		t.Fatalf("an ownerless stored row routed to %q", got)
	}

	// The listing teaches an already-loaded row its owner, and it stays.
	live := a.ensureSession(codex.SessionInfo{ID: "codex-1", CWD: "/tmp", UpdatedAt: time.Now()})
	if live.Info.Agent != "" {
		t.Fatalf("a row just listed has no owner yet: %q", live.Info.Agent)
	}
	a.ensureSession(codex.SessionInfo{ID: "codex-1", Agent: string(agentapi.KindCodex), UpdatedAt: time.Now()})
	if got := live.Info.Agent; got != string(agentapi.KindCodex) {
		t.Fatalf("owner = %q, want codex", got)
	}
	if got := a.backendForSession(live).Kind(); got != agentapi.KindCodex {
		t.Fatalf("a codex thread routed to %q", got)
	}
}

// The titles say which engine a conversation belongs to: the sidebar row
// leads with its mark, and the tab strip reuses it.
func TestConversationTitlesMarkTheirEngine(t *testing.T) {
	a := New()
	a.conn = ConnReady
	a.collapsed = false
	a.themeMode = "light"
	a.backends = map[agentapi.Kind]agentapi.Backend{
		agentapi.KindCodex:  stubEngine{agentapi.KindCodex},
		agentapi.KindClaude: stubEngine{agentapi.KindClaude},
	}
	a.agent = agentapi.KindCodex
	a.cli = a.backends[agentapi.KindCodex]

	dir := "/Users/jj/Documents/projects/my-codex"
	now := time.Now()
	a.ensureSession(codex.SessionInfo{ID: "codex-1", Name: "把会话列表接上两个引擎", CWD: dir,
		UpdatedAt: now, Preview: "看看 Codex 侧的改动", Agent: string(agentapi.KindCodex)})
	a.ensureSession(codex.SessionInfo{ID: "claude-1", Name: "Claude 适配：权限映射", CWD: dir,
		UpdatedAt: now.Add(-time.Minute), Preview: "三档权限怎么落到 CLI", Agent: string(agentapi.KindClaude)})
	a.order = []string{"claude-1", "codex-1"}

	tt := ui.NewTester(a.view, 1180, 860)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Claude 适配：权限映射") || !tt.HasText("把会话列表接上两个引擎") {
		t.Fatalf("rows missing: %v", tt.Texts())
	}
	if !tt.HasText("Codex") {
		t.Fatalf("the composer should still name the engine: %v", tt.Texts())
	}

	a.openThread("claude-1")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Claude 适配：权限映射") {
		t.Fatalf("the opened conversation should own its tab: %v", tt.Texts())
	}

	if out := os.Getenv("MYCODEX_AGENT_RENDER"); out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		// One row running, so the shot shows the state the icon carries.
		a.sessions["claude-1"].Active = true
		tt.Frame()
		for _, theme := range []string{"light", "dark"} {
			a.themeMode = theme
			img := ui.Render(a.view, 1180, 860, 1)
			f, err := os.Create(filepath.Join(out, "agent-titles-"+theme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, img); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
}

// The composer's permission chip speaks the picked engine's language: Claude
// Code's own modes, not Codex's policy pair.
func TestClaudePermissionMenuIsClaudesOwn(t *testing.T) {
	a := New()
	a.conn = ConnReady
	a.collapsed = true
	a.themeMode = "light"
	a.backends = map[agentapi.Kind]agentapi.Backend{
		agentapi.KindCodex:  stubEngine{agentapi.KindCodex},
		agentapi.KindClaude: stubEngine{agentapi.KindClaude},
	}
	a.agent = agentapi.KindClaude
	a.cli = a.backends[agentapi.KindClaude]
	a.claudeMode = "default"

	tt := ui.NewTester(a.home, 1000, 800)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("逐项询问") {
		t.Fatalf("the chip should name the Claude mode: %v", tt.Texts())
	}
	if err := tt.Click("权限模式"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"自动接受编辑", "计划模式", "完全访问"} {
		if !tt.HasText(want) {
			t.Fatalf("the Claude menu is missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("请求批准") {
		t.Fatalf("Codex's wording leaked into the Claude menu: %v", tt.Texts())
	}
	if err := tt.Click("计划模式"); err != nil {
		t.Fatal(err)
	}
	if a.claudeMode != "plan" {
		t.Fatalf("claudeMode = %q", a.claudeMode)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("计划模式") {
		t.Fatalf("the chip should show the new mode: %v", tt.Texts())
	}
	if out := os.Getenv("MYCODEX_AGENT_RENDER"); out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		img := ui.Render(a.view, 1180, 860, 1)
		f, err := os.Create(filepath.Join(out, "claude-permission.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

func TestAgentChipMarksMissingEngine(t *testing.T) {
	a := New()
	a.collapsed = true
	a.conn = ConnReady
	a.themeMode = "light"
	a.backends = map[agentapi.Kind]agentapi.Backend{agentapi.KindClaude: stubEngine{agentapi.KindClaude}}
	a.agent = agentapi.KindClaude
	a.cli = a.backends[agentapi.KindClaude]

	tt := ui.NewTester(a.home, 1000, 760)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("选择 Agent"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Codex（未安装）") {
		t.Fatalf("a missing engine should say so, not offer itself: %v", tt.Texts())
	}
}

func TestMissingEnginesNameBoth(t *testing.T) {
	a := New()
	a.collapsed = true
	a.conn = ConnFailed
	a.engineMissing = true
	a.agent = agentapi.KindNone
	a.themeMode = "light"
	tt := ui.NewTester(a.home, 1000, 820)
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"安装 Codex 或 Claude Code 后即可开始", "npm install -g @openai/codex", "npm install -g @anthropic-ai/claude-code"} {
		if !tt.HasText(want) {
			t.Fatalf("install guide missing %q: %v", want, tt.Texts())
		}
	}
	// The chip is a choice, not a button that lies: it stays disabled when
	// there is nothing to choose.
	if !tt.HasText("选择 Agent") {
		t.Fatalf("agent chip missing: %v", tt.Texts())
	}
}

// recordingEngine keeps what the page answered, so a test can see the payload
// an engine would receive.
type recordingEngine struct {
	stubEngine
	answers chan any
}

func (r *recordingEngine) Respond(id int64, result any) error {
	r.answers <- result
	return nil
}

// Claude Code's CLI answers with a decision word. The Codex-shaped payloads
// for permissions and forms carry none, and the engine has to refuse what it
// cannot read — so the decision has to reach it.
func TestClaudeApprovalsAnswerWithADecision(t *testing.T) {
	rec := &recordingEngine{stubEngine{agentapi.KindClaude}, make(chan any, 4)}
	a := New()
	for _, tc := range []struct{ kind, value string }{
		{"permissions", "decline"},
		{"permissions", "accept"},
		{"command", "acceptForSession"},
	} {
		ap := &Approval{
			ReqID: 42, Kind: tc.kind, cli: rec,
			Raw: json.RawMessage(`{"permissions":{"fs":{"read":["/"]}}}`),
		}
		a.answer(ap, tc.value)
		select {
		case got := <-rec.answers:
			m, ok := got.(map[string]any)
			if !ok || m["decision"] != tc.value {
				t.Fatalf("%s/%s: answer = %#v, want decision %q", tc.kind, tc.value, got, tc.value)
			}
			if _, hasPermissions := m["permissions"]; hasPermissions {
				t.Fatalf("%s/%s: the Codex permissions shape went to Claude: %#v", tc.kind, tc.value, got)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s/%s: no answer reached the engine", tc.kind, tc.value)
		}
	}
}

// A question is not an approval: its tool is waiting for the answers, so the
// answers themselves have to reach the engine, and an unanswered form is a
// refusal rather than an empty one.
func TestClaudeQuestionsAnswerWithTheAnswers(t *testing.T) {
	rec := &recordingEngine{stubEngine{agentapi.KindClaude}, make(chan any, 4)}
	a := New()
	answered := &Approval{ReqID: 7, Kind: "userInput", cli: rec, Questions: []InputQuestion{
		{ID: "用哪个库？", Question: "用哪个库？", Answer: "fmt"},
	}}
	a.answer(answered, "submit")
	select {
	case got := <-rec.answers:
		m, ok := got.(map[string]any)
		if !ok {
			t.Fatalf("answer = %#v", got)
		}
		if _, isDecision := m["decision"]; isDecision {
			t.Fatalf("a question went across as a decision: %#v", got)
		}
		answers, _ := m["answers"].(map[string]map[string][]string)
		if len(answers["用哪个库？"]["answers"]) != 1 || answers["用哪个库？"]["answers"][0] != "fmt" {
			t.Fatalf("answers = %#v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no answer reached the engine")
	}

	skipped := &Approval{ReqID: 8, Kind: "userInput", cli: rec, Questions: []InputQuestion{{ID: "哪个？", Question: "哪个？"}}}
	a.answer(skipped, "submit")
	select {
	case got := <-rec.answers:
		m, ok := got.(map[string]any)
		if !ok {
			t.Fatalf("answer = %#v", got)
		}
		if _, isDecision := m["decision"]; !isDecision {
			t.Fatalf("an unanswered form must be a refusal: %#v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no answer reached the engine")
	}
}

// A skill is listed as both a command and a skill; the panel shows it once.
func TestCatalogItemsDoNotRepeatNames(t *testing.T) {
	items := catalogItems(engineCatalog{
		Commands: []string{"ponytail:ponytail", "doctor"},
		Skills:   []string{"ponytail:ponytail", "deep-research"},
	})
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	seen := map[string]string{}
	for _, item := range items {
		if seen[item.Name] != "" {
			t.Fatalf("%q appears twice", item.Name)
		}
		seen[item.Name] = item.Type
	}
	if seen["ponytail:ponytail"] != "skill" || seen["doctor"] != "command" {
		t.Fatalf("seen = %+v", seen)
	}
}

// The agent menu names each engine with its logo, styled as a template image
// so it takes the item's own text color, and made once rather than per open.
func TestAgentMenuCarriesEngineLogos(t *testing.T) {
	for _, kind := range []agentapi.Kind{agentapi.KindCodex, agentapi.KindClaude} {
		icon := menuEngineIcon(kind)
		if icon == nil || icon.PlatformMenuIcon() == nil {
			t.Fatalf("%s has no menu icon", kind)
		}
		if again := menuEngineIcon(kind); again != icon {
			t.Fatalf("%s was rebuilt instead of reused", kind)
		}
	}
}
