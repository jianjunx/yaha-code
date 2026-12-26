package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"my-codex/internal/agentapi"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestUserInstalledPluginSources(t *testing.T) {
	for _, p := range []settingsPlugin{
		{ID: "browser@openai-bundled"},
		{ID: "preview@openai-bundled-alpha"},
		{ID: "documents@openai-primary-runtime"},
		{ID: "pages@openai-curated-remote", InstallPolicy: "INSTALLED_BY_DEFAULT"},
		{ID: "implicit@market", InstallPolicySource: "IMPLICIT_CANONICAL_APP"},
	} {
		if p.userInstalledSource() {
			t.Errorf("built-in plugin visible: %s", p.ID)
		}
	}
	for _, id := range []string{"ponytail@ponytail", "fal@openai-curated-remote", "local@my-market"} {
		if !(settingsPlugin{ID: id, InstallPolicy: "AVAILABLE"}).userInstalledSource() {
			t.Errorf("user plugin hidden: %s", id)
		}
	}
}

func TestExtensionSwitchWritesChangedValue(t *testing.T) {
	a := New()
	on, busy, calls := true, false, 0
	tt := ui.NewTester(a.mount(func() {
		a.extensionSwitch("启用测试钩子", on, busy, func(enabled bool) { on = enabled; calls++ })
	}), 200, 80)
	for _, want := range []bool{false, true} {
		if err := tt.Click("启用测试钩子"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		if on != want {
			t.Fatalf("switch value = %v, want %v", on, want)
		}
	}
	busy = true
	a.refresh()
	tt.Frame()
	_ = tt.Click("启用测试钩子")
	if !on || calls != 2 {
		t.Fatal("disabled switch changed the configuration")
	}
}

func TestComposerHookPanel(t *testing.T) {
	a := New()
	a.agent = agentapi.KindCodex
	a.cwd = t.TempDir()
	a.collapsed = true
	path := filepath.Join(a.cwd, ".codex", "hooks.json")
	a.hookReview = &hookReview{root: a.workdir(), hooks: []hookEntry{
		{Key: "first", Source: "project", SourcePath: path, EventName: "sessionStart", StatusMessage: "启动检查", Enabled: true},
		{Key: "second", Source: "project", SourcePath: path, EventName: "stop", StatusMessage: "结束检查"},
		{Key: "global", Source: "user", SourcePath: "/home/.codex/hooks.json", EventName: "stop", StatusMessage: "全局钩子不显示"},
		{Key: "plugin", Source: "plugin", SourcePath: path, EventName: "stop", StatusMessage: "插件钩子不显示"},
		{Key: "parent", Source: "project", SourcePath: filepath.Join(filepath.Dir(a.cwd), ".codex", "hooks.json"), EventName: "stop", StatusMessage: "父项目钩子不显示"},
	}}
	view := func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Spacer().Style(s.Grow(1))
			a.composer()
		})
	}
	tt := ui.NewTester(a.mount(view), 650, 500)
	if err := tt.Click("项目钩子"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"项目钩子", "会话开始", "回复结束", "会话开始 启用", "回复结束 启用"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing %s: %v", label, tt.Texts())
		}
	}
	for _, label := range []string{"全局钩子不显示", "插件钩子不显示", "父项目钩子不显示", "🪝"} {
		if tt.HasText(label) {
			t.Errorf("unexpected menu content: %s", label)
		}
	}
	permission, _ := tt.Find("权限模式")
	hook, _ := tt.Find("项目钩子")
	if hook.X < permission.X+permission.W {
		t.Fatal("hook button is not to the right of permissions")
	}
	label, _ := tt.Find("会话开始")
	toggle, _ := tt.Find("会话开始 启用")
	if toggle.X+toggle.W > label.X+label.W || toggle.X <= label.X {
		t.Fatal("hook switch is not at the right edge")
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "hook-panel.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := pngEncode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("回复结束 启用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.hookPanelOpen {
		t.Fatal("clicking a switch closed the menu")
	}
	if err := tt.Click("选择模型"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.hookPanelOpen || tt.HasText("会话开始") {
		t.Fatal("model menu did not replace the hook menu")
	}
	if err := tt.Click("项目钩子"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.hookPanelOpen || tt.HasText("会话开始") {
		t.Fatal("Escape did not close the hook menu")
	}
	if err := tt.Click("项目钩子"); err != nil {
		t.Fatal(err)
	}
	a.cwd = t.TempDir()
	a.refresh()
	tt.Frame()
	if _, exists := tt.Find("项目钩子"); exists || a.hookPanelOpen || tt.HasText("会话开始") {
		t.Fatal("previous project's hooks remained visible")
	}

}

func TestHookSettingsUseSwitchesAndDeleteIcons(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	path := filepath.Join(a.cwd, ".codex", "hooks.json")
	if err := writeHookDraft(path, nil, hookDraft{group: -1, event: "Stop", command: "true", status: "本地钩子"}, false); err != nil {
		t.Fatal(err)
	}
	a.hookEditor = hookEditorState{root: a.workdir(), loaded: true}
	a.hookEditor.docs[1] = readHookDocument(path)
	a.hookReview = &hookReview{root: a.workdir(), settings: true, hooks: []hookEntry{
		{Key: path + ":stop:0:0", SourcePath: path, Source: "project", EventName: "stop", Enabled: true},
		{Key: "custom:stop:0:0", Source: "plugin", PluginID: "custom@market", EventName: "sessionStart", Enabled: false},
	}}
	tt := ui.NewTester(a.mount(a.hookSettings), 680, 550)
	for _, label := range []string{"本地钩子", "custom@market", "回复结束 启用", "会话开始 启用", "删除钩子"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing %s: %v", label, tt.Texts())
		}
	}
	for _, label := range []string{"编辑", "删除", "插件与托管钩子"} {
		if slices.Contains(tt.Texts(), label) {
			t.Errorf("old control still visible: %s", label)
		}
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "hook-settings.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := pngEncode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProjectHookPathFilter(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	local := filepath.Join(root, ".codex", "hooks.json")
	for _, tc := range []struct {
		source, path  string
		managed, want bool
	}{
		{"project", local, false, true},
		{"project", filepath.Join(root, ".codex", "hooks", "custom.json"), false, true},
		{"project", filepath.Join(root, ".codex-other", "hooks.json"), false, false},
		{"project", filepath.Join(root, "nested", ".codex", "hooks.json"), false, false},
		{"project", filepath.Join(root, ".codex", "..", "hooks.json"), false, false},
		{"project", "", false, false},
		{"user", local, false, false},
		{"plugin", local, false, false},
		{"project", local, true, false},
	} {
		hook := hookEntry{Source: tc.source, SourcePath: tc.path, IsManaged: tc.managed}
		if hook.inProject(root) != tc.want {
			t.Errorf("inProject(%+v) != %v", hook, tc.want)
		}
	}
	a := New()
	a.agent = agentapi.KindCodex
	a.cwd = root
	for _, hooks := range [][]hookEntry{nil, {{Source: "user", SourcePath: local}}, {{Source: "project", SourcePath: filepath.Join(root, "nested", ".codex", "hooks.json")}}} {
		a.hookReview = &hookReview{root: root, hooks: hooks}
		tt := ui.NewTester(a.mount(a.composer), 650, 220)
		if _, exists := tt.Find("项目钩子"); exists {
			t.Fatal("icon visible without project hooks")
		}
	}
}

func TestProjectHookPresence(t *testing.T) {
	root := t.TempDir()
	if present, err := projectHookPresence(root); present || err != nil {
		t.Fatalf("empty project: %v, %v", present, err)
	}
	path := filepath.Join(root, ".codex", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{`{}`, `{"hooks":{"Stop":[]}}`, `{"hooks":{"Stop":[{"hooks":[]}]}}`} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if present, err := projectHookPresence(root); present || err != nil {
			t.Fatalf("empty configuration detected as hooks: %s, %v", content, err)
		}
	}
	for _, event := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "SubagentStart", "SubagentStop", "Stop"} {
		doc := readHookDocument(path)
		if err := writeHookDraft(path, doc.data, hookDraft{group: -1, event: event, command: "true"}, false); err != nil {
			t.Fatal(err)
		}
	}
	if present, err := projectHookPresence(root); !present || err != nil {
		t.Fatalf("seven project hooks not detected: %v, %v", present, err)
	}
	if err := os.WriteFile(path, []byte(`{"hooks":`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := projectHookPresence(root); err == nil {
		t.Fatal("invalid configuration error was lost")
	}
}

func TestLocalHooksKeepEntryOnRPCFailure(t *testing.T) {
	a := New()
	a.agent = agentapi.KindCodex
	a.cwd = t.TempDir()
	a.hookReview = &hookReview{root: a.cwd, local: true, err: "Codex 响应超时，可重试。"}
	tt := ui.NewTester(a.mount(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.End)).Children(func() { a.composer() })
	}), 650, 500)
	if err := tt.Click("项目钩子"); err != nil {
		t.Fatalf("local hooks hidden by RPC error: %v", err)
	}
	for _, label := range []string{"检测到本地钩子，Codex 暂未返回可管理状态", "Codex 响应超时，可重试。", "刷新钩子"} {
		if !tt.HasText(label) {
			t.Fatalf("missing %s: %v", label, tt.Texts())
		}
	}
	a.hookReview = &hookReview{root: a.cwd, local: true, hooks: []hookEntry{{Key: "stop", Source: "project", SourcePath: filepath.Join(a.cwd, ".codex", "hooks.json"), EventName: "stop", Enabled: true, CurrentHash: "hash", TrustStatus: "untrusted"}}}
	a.refresh()
	tt.Frame()
	for _, label := range []string{"回复结束 启用"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("untrusted hook missing %s: %v", label, tt.Texts())
		}
	}
	a.hookReview.local = false
	a.hookReview.hooks = nil
	a.refresh()
	tt.Frame()
	if _, ok := tt.Find("项目钩子"); ok || a.hookPanelOpen {
		t.Fatal("empty project kept the hook entry")
	}
}

func TestHookDetectionDoesNotPoll(t *testing.T) {
	var missing *hookReview
	if !missing.needsRefresh("/project") {
		t.Fatal("initial detection was skipped")
	}
	review := &hookReview{root: "/project", err: "timeout"}
	for range 100 {
		if review.needsRefresh("/project") {
			t.Fatal("same-project detection restarted without user action")
		}
	}
	if !review.needsRefresh("/other") {
		t.Fatal("switching projects did not start detection")
	}
}

func TestHookEnableTrustsOnlyTheSelectedVersion(t *testing.T) {
	hook := hookEntry{Enabled: true, TrustStatus: "untrusted", CurrentHash: "version/content"}
	if hook.active() {
		t.Fatal("enabled but untrusted hook was shown as running")
	}
	state, err := hook.enabledState(true)
	want := map[string]any{"enabled": true, "trusted_hash": "version", "trusted_content_hash": "content"}
	if err != nil || !reflect.DeepEqual(state, want) {
		t.Fatalf("enable state = %v, %v", state, err)
	}
	state, err = hook.enabledState(false)
	if err != nil || !reflect.DeepEqual(state, map[string]any{"enabled": false}) {
		t.Fatalf("disable changed trust state: %v, %v", state, err)
	}
	hook.TrustStatus = "trusted"
	if !hook.active() {
		t.Fatal("trusted enabled hook was shown as off")
	}
	hook.Enabled = false
	if hook.active() {
		t.Fatal("disabled trusted hook was shown as on")
	}
	hook.Enabled = true
	hook.TrustStatus = "modified"
	if hook.active() {
		t.Fatal("modified version was implicitly trusted")
	}
	hook.CurrentHash = ""
	if _, err = hook.enabledState(true); err == nil {
		t.Fatal("enabled a hook without identifying its version")
	}
}

func TestProjectHookMenuHasOneCompactRowPerHook(t *testing.T) {
	a := New()
	a.agent = agentapi.KindCodex
	a.cwd = t.TempDir()
	a.hookReview = &hookReview{root: a.cwd, local: true}
	for _, event := range []string{"preToolUse", "postToolUse", "sessionStart", "userPromptSubmit", "subagentStart", "subagentStop", "stop"} {
		a.hookReview.hooks = append(a.hookReview.hooks, hookEntry{Key: event, EventName: event, Source: "project", SourcePath: filepath.Join(a.cwd, ".codex", "hooks.json"), Enabled: true, CurrentHash: "version", TrustStatus: "untrusted"})
	}
	tt := ui.NewTester(a.mount(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.End)).Children(func() { a.composer() })
	}), 650, 700)
	if err := tt.Click("项目钩子"); err != nil {
		t.Fatal(err)
	}
	for _, hook := range a.hookReview.hooks {
		label := hookEventLabel(hook.EventName)
		text, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		toggle, ok := tt.Find(label + " 启用")
		if !ok || toggle.X+toggle.W > text.X+text.W || toggle.X <= text.X || toggle.H > 20 {
			t.Fatalf("bad toggle layout: text=%v, toggle=%v", text, toggle)
		}
	}
	if tt.HasText("尚未信任") || tt.HasText("信任此版本") {
		t.Fatal("duplicate trust controls remained in the menu")
	}
	first, _ := tt.Find("调用工具前")
	last, _ := tt.Find("刷新钩子")
	if last.Y-first.Y > 300 {
		t.Fatalf("seven-hook menu is too tall: %v", last.Y-first.Y)
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "hook-menu-compact.png"))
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
