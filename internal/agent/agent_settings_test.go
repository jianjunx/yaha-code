package agent

import (
	"path/filepath"
	"testing"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"

	"github.com/egoist/mygo/ui"
)

func newSettingsWindow(t *testing.T, installed ...agentapi.Kind) (*App, *ui.Tester) {
	t.Helper()
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Setenv("MYCODEX_CWD", "")
	t.Cleanup(flushState)
	a := New()
	a.cwd = t.TempDir()
	a.conn = ConnReady
	for _, kind := range installed {
		a.backends[kind] = stubEngine{kind}
	}
	a.agent = pickAgent(agentapi.KindNone, a.backends)
	a.cli = a.backends[a.agent]
	a.openSettings(settingsAppearance)
	tt := ui.NewTester(a.mount(a.settingsModal), 960, 560)
	tt.Frame()
	return a, tt
}

func clickSetting(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %s: %v, visible: %v", label, err, tt.Texts())
	}
	tt.Frame()
}

func TestSettingsInstalledAgentNavigation(t *testing.T) {
	a, tt := newSettingsWindow(t)
	if !tt.HasText("软件设置") || !tt.HasText("Agent 设置") || tt.HasText("智能体") || tt.HasText("钩子") || tt.HasText("插件") {
		t.Fatal(tt.Texts())
	}
	for _, kind := range engineKinds {
		if tt.HasText(agentLabel(kind)) {
			t.Fatalf("missing agent shown: %s", kind)
		}
	}
	a.backends[agentapi.KindDeepSeek] = stubEngine{agentapi.KindDeepSeek}
	a.refresh()
	tt.Frame()
	clickSetting(t, tt, "DeepSeek Harness")
	if tt.HasText("Codex") || tt.HasText("Claude Code") || tt.HasText("钩子") || !tt.HasText("MCP") || !tt.HasText("Skills") {
		t.Fatal(tt.Texts())
	}
	a.backends[agentapi.KindCodex] = stubEngine{agentapi.KindCodex}
	a.refresh()
	tt.Frame()
	if a.settingsEngine(a.settingsTab) != agentapi.KindDeepSeek || !tt.HasText("Codex") {
		t.Fatal("installing another agent changed the selected settings page")
	}
	delete(a.backends, agentapi.KindDeepSeek)
	a.refresh()
	tt.Frame()
	if a.settingsTab != settingsAppearance || tt.HasText("DeepSeek Harness") {
		t.Fatal("stale settings page after engine disappeared")
	}
}

func TestSettingsEditInactiveEngine(t *testing.T) {
	a, tt := newSettingsWindow(t, engineKinds...)
	a.model, a.effort = "gpt", "high"
	a.models = []codex.Model{{Model: "gpt", DisplayName: "Codex model"}}
	a.account, a.signedIn = codex.Account{Email: "test@example.org"}, true
	a.engineInfos[agentapi.KindClaude] = engineInfo{models: []codex.Model{
		{DisplayName: "默认", IsDefault: true}, {Model: "opus", DisplayName: "Opus"},
	}}
	s := &Session{Info: codex.SessionInfo{Agent: "codex", ID: "active"}}
	a.current, a.draft = s, "keep my draft"
	clickSetting(t, tt, "Claude Code")
	if tt.HasText("Codex model") || tt.HasText("test@example.org") || tt.HasText("钩子") || tt.HasText("插件") {
		t.Fatalf("Codex settings leaked: %v", tt.Texts())
	}
	clickSetting(t, tt, "Opus")
	clickSetting(t, tt, "权限")
	if tt.HasText("审批策略") || tt.HasText("沙盒") {
		t.Fatal(tt.Texts())
	}
	clickSetting(t, tt, "计划模式")
	if a.claudeMode != "plan" || a.approvalPolicy != "on-request" || a.sandbox != "workspace-write" {
		t.Fatal("permissions were not isolated")
	}
	if a.current != s || a.draft != "keep my draft" || a.agent != agentapi.KindCodex || a.cli != a.backends[agentapi.KindCodex] || a.model != "gpt" || a.effort != "high" {
		t.Fatal("editing the inactive Agent changed the open conversation")
	}
	clickSetting(t, tt, "Codex")
	if !tt.HasText("Codex model") || !tt.HasText("钩子") || !tt.HasText("MCP") || !tt.HasText("Skills") || tt.HasText("Opus") {
		t.Fatal(tt.Texts())
	}
	clickSetting(t, tt, "连接")
	if !tt.HasText("test@example.org") {
		t.Fatal(tt.Texts())
	}
	clickSetting(t, tt, "权限")
	if !tt.HasText("审批策略") || !tt.HasText("沙盒") || tt.HasText("计划模式") {
		t.Fatal(tt.Texts())
	}
	clickSetting(t, tt, "关于")
	if tt.HasText("test@example.org") || tt.HasText("钩子") || tt.HasText("引擎") {
		t.Fatal("Agent details leaked into software settings")
	}

	flushState()
	b := New()
	if b.agent != agentapi.KindCodex || b.model != "gpt" || b.effort != "high" || b.claudeMode != "plan" || b.choiceFor(agentapi.KindClaude).Model != "opus" {
		t.Fatalf("missing choices after restart: %v %v", b.model, b.engineChoices)
	}
	b.restoreProjectOptions(t.TempDir())
	if b.claudeMode != "default" || b.choiceFor(agentapi.KindClaude).Model != "" {
		t.Fatal("agent settings leaked to another workspace")
	}
	b.restoreProjectOptions(a.cwd)
	b.backends[agentapi.KindClaude] = stubEngine{agentapi.KindClaude}
	b.switchEngine(agentapi.KindClaude)
	if b.model != "opus" || b.choiceFor(agentapi.KindCodex).Model != "gpt" {
		t.Fatal("engine switch did not restore the edited settings")
	}
}

func TestSettingsCodexToolsUseCodexBackend(t *testing.T) {
	a, tt := newSettingsWindow(t, engineKinds...)
	a.agent, a.cli = agentapi.KindClaude, a.backends[agentapi.KindClaude]
	client := new(codex.Client)
	a.backends[agentapi.KindCodex] = codexEngine{client}
	clickSetting(t, tt, "Codex")
	if a.settingsCodexClient() != client || a.codexClient() != nil {
		t.Fatal("Codex settings and active conversation clients must be independent")
	}
	a.hookReview = &hookReview{root: a.cwd, local: true, settings: true}
	chip := ui.NewTester(a.mount(a.hookChip), 500, 100)
	if _, visible := chip.Find("项目钩子"); visible {
		t.Fatal("Codex hooks shown in Claude Code composer")
	}
}

func TestSettingsDeepSeekModelsStayWithSession(t *testing.T) {
	a, tt := newSettingsWindow(t, agentapi.KindDeepSeek)
	a.current = &Session{Info: codex.SessionInfo{Agent: "deepseek", ID: "dsh:1"}}
	a.models = []codex.Model{{Model: "one", DisplayName: "DSH One"}, {Model: "two", DisplayName: "DSH Two"}}
	a.model = "one"
	clickSetting(t, tt, "DeepSeek Harness")
	if tt.HasText("推理强度") || tt.HasText("沙盒") || tt.HasText("计划模式") {
		t.Fatal(tt.Texts())
	}
	clickSetting(t, tt, "DSH Two")
	if a.model != "two" || a.current.sessionChoice.Model != "two" || a.effort != "" {
		t.Fatal("DSH session model not updated")
	}
}

func TestSettingsDeepSeekPermissions(t *testing.T) {
	a, tt := newSettingsWindow(t, dshKind)
	if a.turnOptions(nil).Permission != "workspace-write" {
		t.Fatal("expected default approval")
	}
	clickSetting(t, tt, "DeepSeek Harness")
	clickSetting(t, tt, "权限")
	for _, label := range []string{"跟随 DSH", "只读", "请求批准", "完全访问"} {
		if !tt.HasText(label) {
			t.Fatal(tt.Texts())
		}
	}
	sandbox, policy, claude := a.sandbox, a.approvalPolicy, a.claudeMode
	clickSetting(t, tt, "只读")
	if a.turnOptions(nil).Permission != "read-only" || a.sandbox != sandbox || a.approvalPolicy != policy || a.claudeMode != claude {
		t.Fatal("permission isolation")
	}
	flushState()
	restored := New()
	restored.restoreProjectOptions(a.cwd)
	if restored.dshMode != "read-only" {
		t.Fatal("missing project permission")
	}
	restored.restoreProjectOptions(t.TempDir())
	if restored.dshMode != "workspace-write" {
		t.Fatal("permission leaked into another project")
	}
	chip := ui.NewTester(a.mount(a.permissionChip), 380, 220)
	chip.Frame()
	clickSetting(t, chip, "权限模式")
	if chip.HasText("帮我批准") {
		t.Fatal("unsupported Codex auto-approval")
	}
	clickSetting(t, chip, "请求批准")
	if a.turnOptions(nil).Permission != "workspace-write" {
		t.Fatal(a.turnOptions(nil))
	}
	tt.Frame()
	clickSetting(t, tt, "跟随 DSH")
	if a.turnOptions(nil).Permission != "" {
		t.Fatal("did not clear override")
	}
	flushState()
	b := New()
	b.restoreProjectOptions(a.cwd)
	if b.dshMode != "inherit" {
		t.Fatal("lost explicit follow DSH choice")
	}
}

func TestSettingsDraftSurvivesBackgroundRefresh(t *testing.T) {
	a, tt := newSettingsWindow(t, agentapi.KindClaude)
	clickSetting(t, tt, "Claude Code")
	clickSetting(t, tt, "添加模型")
	clickSetting(t, tt, "输入显示名称")
	tt.Type("AB")
	tt.Key(0, ui.KeyLeft)
	for range 3 {
		a.refresh()
		tt.Frame()
	}
	tt.Type("中")
	if got := a.settingsForm.name; got != "A中B" {
		t.Fatalf("draft or caret lost after refresh: %q", got)
	}
	field := &a.settingsForm.name
	clickSetting(t, tt, "取消")
	if a.inputs[field] != nil {
		t.Fatal("discarded form still owns an input binding")
	}
}

// Check the smallest supported window, where the Agent tabs have the least room.
func TestSettingsHeaderStaysAligned(t *testing.T) {
	a, tt := newSettingsWindow(t, engineKinds...)
	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		return r
	}
	closeButton := bounds("关闭设置")
	if bounds("设置").Center().Y != closeButton.Center().Y {
		t.Fatal("navigation title and close button are not on the same row")
	}
	for _, label := range []string{"编辑器", "工作区", "关于", "Codex", "Claude Code", "DeepSeek Harness", "外观"} {
		clickSetting(t, tt, label)
		if got := bounds("关闭设置"); got != closeButton {
			t.Fatalf("close button moved on %s: %v, want %v", label, got, closeButton)
		}
		if a.settingsEngine(a.settingsTab) != agentapi.KindNone {
			if r := bounds("连接"); r.X+r.W > closeButton.X {
				t.Fatalf("section tabs exceed the available width on %s: %v", label, r)
			}
		}
	}
	clickSetting(t, tt, "关闭设置")
	if a.settingsOpen {
		t.Fatal("header close button did not dismiss settings")
	}
}
