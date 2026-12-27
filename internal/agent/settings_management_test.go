package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
)

func TestSettingsManageModelsAndMCP(t *testing.T) {
	a, tt := newSettingsWindow(t, engineKinds...)
	kind := agentapi.KindClaude
	click := func(label string) { t.Helper(); clickSetting(t, tt, label) }
	field := func(label, value string) { t.Helper(); click("输入" + label); tt.Type(value); tt.Frame() }
	click("Claude Code")
	click("添加模型")
	field("显示名称", "Swift")
	field("模型 ID", "gateway-v1")
	click("保存")
	if !tt.HasText("Swift") {
		t.Fatal(tt.Texts(), a.settingsForm)
	}
	click("Swift")
	click("编辑模型 Swift")
	field("模型 ID", "2")
	click("保存")
	if a.choiceFor(kind).Model != "gateway-v12" || len(a.visibleModels(agentapi.KindCodex, nil)) != 0 {
		t.Fatal(a.preferences)
	}
	click("MCP")
	click("添加 MCP")
	field("服务器名称", "docs")
	field("地址或命令", "https://example.org/mcp")
	click("保存")
	if !tt.HasText("docs") {
		t.Fatal(tt.Texts(), a.settingsForm)
	}
	click("编辑 MCP docs")
	field("地址或命令", "/v2")
	click("保存")
	click("docs 启用")
	flushState()
	p := New().preferences[kind]
	if len(p.Models) != 1 || p.Models[0].ID != "gateway-v12" || len(p.Servers) != 1 || p.Servers[0].URL != "https://example.org/mcp/v2" || !p.Servers[0].Disabled {
		t.Fatalf("restart lost changes: %+v", p)
	}
	click("DeepSeek Harness")
	click("MCP")
	if tt.HasText("docs") {
		t.Fatal("server leaked across agents")
	}
	click("Claude Code")
	click("删除模型 Swift")
	click("确认删除")
	click("MCP")
	click("删除 docs")
	click("确认删除")
	if p := a.preferences[kind]; len(p.Models) != 0 || len(p.Servers) != 0 || a.choiceFor(kind).Model != "" {
		t.Fatal(p)
	}
}

func TestSettingsCatalogAndValidation(t *testing.T) {
	a, _ := newSettingsWindow(t, engineKinds...)
	raw := []codex.Model{{Model: "first", IsDefault: true}, {Model: "second"}}
	kind := agentapi.KindCodex
	a.model = "second"
	old := &projectOptions{Agent: "claude", Model: "sonnet", EngineChoices: map[agentapi.Kind]engineChoice{kind: {Model: "second"}}}
	a.projectTabs["saved"] = projectTabs{Options: old}
	entry := agentapi.ModelEntry{ID: "second", Label: "Second", Hidden: true}
	if err := a.updateModel(kind, raw, "second", entry, false); err != nil {
		t.Fatal(err)
	}
	if saved := a.projectTabs["saved"].Options; saved.EngineChoices[kind].Model != "first" || saved.Model != "sonnet" || old.EngineChoices[kind].Model != "second" {
		t.Fatal("catalog update lost another engine or mutated an old state snapshot")
	}
	if len(a.visibleModels(kind, raw)) != 1 || a.model != "first" || len(raw) != 2 {
		t.Fatal(a.model, raw)
	}
	if err := a.updateModel(kind, raw, "", agentapi.ModelEntry{ID: "first", Custom: true}, false); err == nil {
		t.Fatal("accepted duplicate")
	}
	id, err := modelID(agentapi.KindDeepSeek, "deepseek-official/deepseek-v4-flash")
	if err != nil || id != `["deepseek-official","deepseek-v4-flash"]` {
		t.Fatal(id, err)
	}
	for _, input := range []string{"", "file:///tmp/service", "http://", "https://user:pw@example.com"} {
		if _, err := (&settingsForm{name: "x", target: input}).server(); err == nil {
			t.Fatalf("accepted invalid address %q", input)
		}
	}
	original := map[string]any{"command": "old", "args": []string{"one"}, "env": map[string]string{"NAME": "value"}, "enabled": false}
	next, err := replaceServerFields(original, map[string]any{"command": "new"})
	if err != nil || next["args"] != nil || next["command"] != "new" || !reflect.DeepEqual(original["env"], next["env"]) || next["enabled"] != false || original["command"] != "old" {
		t.Fatal(next, err)
	}
	if _, err := replaceServerFields(original, map[string]any{"url": "https://example.com"}); err == nil {
		t.Fatal("unexpected transport change")
	}
}

func TestSettingsSkillFiles(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DSH_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	for _, kind := range engineKinds {
		f := settingsForm{name: "review-code", target: "check: changes", detail: "Review a diff"}
		if err := saveSkill(kind, root, f); err != nil {
			t.Fatal(err)
		}
		if err := saveSkill(kind, root, f); err == nil {
			t.Fatal("overwrote an existing skill")
		}
		files, err := scanSkills(kind, root)
		if err != nil || len(files) != 1 {
			t.Fatal(kind, files, err)
		}
		path := files[0].Path
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), `description: "check: changes"`) {
			t.Fatal(err, string(data))
		}
		f.original, f.expected, f.detail = path, data, string(data)+"\nOne more step.\n"
		if err := saveSkill(kind, root, f); err != nil {
			t.Fatal(err)
		}
		if err := saveSkill(kind, root, f); err == nil {
			t.Fatal("stale write")
		}
		if removableSkill(kind, root, settingsSkill{Path: path, PluginID: "managed"}) != "" {
			t.Fatal("editable managed skill")
		}
		for _, other := range engineKinds {
			if other != kind && saveSkill(other, root, f) == nil {
				t.Fatal("cross-engine write")
			}
		}
	}
	if err := saveSkill(agentapi.KindClaude, root, settingsForm{name: "../escape", detail: "text", target: "test"}); err == nil {
		t.Fatal("traversal accepted")
	}
	other := t.TempDir()
	if err := os.Symlink(home, filepath.Join(other, ".claude")); err != nil {
		t.Fatal(err)
	}
	if err := saveSkill(agentapi.KindClaude, other, settingsForm{name: "bad", detail: "text", target: "test"}); err == nil {
		t.Fatal("followed symlink")
	}
}

func TestMCPServerEditKeepsCredentialsOnOriginalOrigin(t *testing.T) {
	original := map[string]any{
		"url":                  "https://gateway.example/mcp",
		"bearer_token_env_var": "GATEWAY_TOKEN",
		"http_headers":         map[string]string{"X-Service": "sample"},
		"env_http_headers":     map[string]string{"X-Key": "SERVICE_KEY"},
	}
	for _, target := range []string{"http://gateway.example/mcp", "https://other.example/mcp", "https://gateway.example:8443/mcp"} {
		if next, err := replaceServerFields(original, map[string]any{"url": target}); err == nil || next != nil {
			t.Errorf("unexpected cross-origin edit to %q", target)
		}
	}
	target := "https://GATEWAY.example:443/new"
	next, err := replaceServerFields(original, map[string]any{"url": target})
	if err != nil || next["url"] != target || original["url"] != "https://gateway.example/mcp" {
		t.Fatal("same-origin edit failed", err)
	}
	for _, key := range []string{"bearer_token_env_var", "http_headers", "env_http_headers"} {
		if !reflect.DeepEqual(next[key], original[key]) {
			t.Errorf("lost %s", key)
		}
	}
}
