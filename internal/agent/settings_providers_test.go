package agent

import (
	"fmt"
	"testing"

	"my-codex/internal/codex"
	"my-codex/internal/deepseek"

	"github.com/egoist/mygo/ui"
)

func TestSettingsProviderNavigation(t *testing.T) {
	a, tt := newSettingsWindow(t, dshKind)
	p := deepseek.Provider{ID: "local", Name: "网关", Source: "web", URL: "https://example.com", API: "openai-completions", Models: []deepseek.ProviderModel{{ID: "first"}}}
	a.providers.data.Providers = []deepseek.Provider{p}
	click := func(label string) { t.Helper(); clickSetting(t, tt, label) }
	click("DeepSeek Harness")
	click("网关")
	click("first")
	if a.model != dshID("local", "first") {
		t.Fatal(a.model)
	}
	click("连接配置 local")
	if tt.HasText("模型列表 · 1") || tt.HasText("模型 ID") {
		t.Fatal(tt.Texts())
	}
	click("取消")
	click("添加模型 local")
	click("手动添加")
	click("输入模型 ID")
	tt.Type("another")
	tt.Frame()
	if a.settingsForm.provider.p.Models[0].ID != "another" {
		t.Fatal(a.settingsForm.provider.p)
	}
	click("思考档位")
	if len(a.settingsForm.provider.p.Models[0].Efforts) != 3 {
		t.Fatal("missing effort defaults")
	}
	click("思考档位")
	click("完成")
	click("添加模型")
	click("手动添加")
	click("输入模型 ID")
	tt.Type("third")
	tt.Frame()
	if len(a.settingsForm.provider.p.Models) != 3 || a.settingsForm.provider.p.Models[1].ID != "another" {
		t.Fatal(a.settingsForm.provider.p)
	}
	click("完成")
	click("删除模型 first")
	click("取消")
	if p.Models[0].ID != "first" || len(a.providers.data.Providers[0].Models) != 1 {
		t.Fatal("cancel mutated the model catalog")
	}
	click("添加提供商")
	if len(a.settingsForm.provider.p.Models) != 0 {
		t.Fatal("phantom model")
	}
	click("保存")
	if a.settingsForm.err == "" {
		t.Fatal("accepted empty ID")
	}
	click("取消")
	click("删除提供商 local")
	click("取消")
}
func TestProviderValidation(t *testing.T) {
	p := deepseek.Provider{ID: "team", URL: "https://example.com/v1", API: "openai-completions", Models: []deepseek.ProviderModel{{ID: "a/b"}}}
	if err := validateProvider(p, nil); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"", "file:///etc", "https://user:secret@example.com", "http://"} {
		bad := p
		bad.URL = address
		if validateProvider(bad, nil) == nil {
			t.Fatal(address)
		}
	}
	blank := p
	blank.Models = nil
	if err := validateProvider(blank, nil); err != nil {
		t.Fatal(err)
	}
	for _, models := range [][]deepseek.ProviderModel{{{ID: "a"}, {ID: "a"}}, {{ID: "a", MaxTokens: "-1"}}, {{ID: " a"}}} {
		if validateProviderModels(models) == nil {
			t.Fatal(models)
		}
	}
	var s providerSettings
	s.data.Providers = []deepseek.Provider{p}
	raw := []codex.Model{{Model: dshID("team", "old")}, {Model: dshID("team", "a/b"), DefaultEffort: "high"}}
	if got := s.models(raw); len(got) != 1 || got[0].DefaultEffort != "high" {
		t.Fatal(got)
	}
}

func TestSettingsProviderPicker(t *testing.T) {
	a, tt := newSettingsWindow(t, dshKind)
	p := deepseek.Provider{ID: "team", Source: "home", Models: []deepseek.ProviderModel{{ID: "already"}}}
	a.providers.data.Providers = []deepseek.Provider{p}
	click := func(label string) { t.Helper(); clickSetting(t, tt, label) }
	click("DeepSeek Harness")
	click("管理模型 team")
	click("添加模型")
	d := a.settingsForm.provider
	m := d.picker
	m.err = ""
	m.populate([]deepseek.ProviderModel{{ID: "already"}, {ID: "beta"}, {ID: "alpha"}, {ID: "beta"}, {ID: "alpha-next"}}, d.p.Models)
	a.refresh()
	tt.Frame()
	if len(m.rows) != 4 || !tt.HasText("已添加") {
		t.Fatal(tt.Texts())
	}
	click("beta")
	click("搜索可用模型")
	tt.Type("alpha")
	tt.Frame()
	click("全选搜索结果")
	click("加入列表 (3)")
	if d.picker != nil || len(d.p.Models) != 4 || d.p.Models[3].ID != "already" || d.p.Inherited {
		t.Fatal(d.p.Models)
	}
	click("取消")
	if len(a.providers.data.Providers[0].Models) != 1 {
		t.Fatal("draft leaked")
	}
}

func TestSettingsProviderSelect(t *testing.T) {
	a, tt := newSettingsWindow(t, dshKind)
	for i := range 55 {
		a.providers.data.Builtins = append(a.providers.data.Builtins, fmt.Sprintf("vendor-%02d", i))
	}
	click := func(label string) { t.Helper(); clickSetting(t, tt, label) }
	click("DeepSeek Harness")
	click("添加提供商")
	click("选择提供商")
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	d := a.settingsForm.provider
	if !d.preset || d.p.ID != "vendor-54" || d.p.API != "" {
		t.Fatal(d.p.ID, d.providerType, tt.Texts())
	}
	click("选择API 协议")
	click("anthropic-messages")
	if d.p.API != "anthropic-messages" {
		t.Fatal(d.p.API, tt.Texts())
	}
	click("选择提供商")
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if d.preset || d.p.ID != "" || d.p.API != "openai-completions" {
		t.Fatal(d.p.ID, d.protocol, tt.Texts())
	}
}

func TestSettingsDSHDefaultModel(t *testing.T) {
	a, _ := newSettingsWindow(t, dshKind)
	a.current = &Session{Info: codex.SessionInfo{ID: "dsh:1", Agent: string(dshKind)}}
	a.providers.data.Providers = []deepseek.Provider{{ID: "vendor", Name: "Team", Models: []deepseek.ProviderModel{{ID: "first"}, {ID: "second"}}}}
	a.model = ""
	chip := ui.NewTester(a.mount(a.modelChip), 600, 360)
	chip.Frame()
	first := dshID("vendor", "first")
	if !chip.HasText("Team / first") || a.turnOptions(nil).Model != first {
		t.Fatal(chip.Texts(), a.turnOptions(nil).Model)
	}
	clickSetting(t, chip, "选择模型")
	clickSetting(t, chip, "Team / second")
	if a.turnOptions(nil).Model != dshID("vendor", "second") {
		t.Fatal("manual selection lost")
	}
	a.providers.data.Providers[0].Models = a.providers.data.Providers[0].Models[:1]
	a.refresh()
	chip.Frame()
	if !chip.HasText("Team / first") || a.turnOptions(nil).Model != first {
		t.Fatal("missing fallback")
	}
}

func TestSettingsDSHControls(t *testing.T) {
	a, tt := newSettingsWindow(t, dshKind)
	a.providers.data.Providers = []deepseek.Provider{{ID: "gateway", Name: "Team", Models: []deepseek.ProviderModel{{ID: "first", Efforts: []string{"low", "high"}}, {ID: "second"}}}}
	chip := ui.NewTester(a.mount(a.modelChip), 600, 400)
	chip.Frame()
	clickSetting(t, chip, "选择模型")
	slider, ok := chip.Find("推理强度")
	if !ok || !chip.HasText("默认") {
		t.Fatal(chip.Texts())
	}
	// The minimum stop must not paint an accent crescent outside the knob.
	img := chip.Image()
	for _, dy := range []int{-7, 6} {
		x, y := int(slider.X+(slider.W-152)/2), int(slider.Y+slider.H/2)+dy
		edge, track := img.RGBAAt(x+1, y), img.RGBAAt(x+25, y)
		if delta := int(edge.R) - int(track.R); delta < -50 || delta > 50 {
			t.Fatalf("unexpected minimum fill at %d: %v vs %v", dy, edge, track)
		}
	}
	chip.ClickAt(ui.Point{X: slider.X + slider.W - 12, Y: slider.Y + slider.H/2})
	chip.Frame()
	if a.turnOptions(nil).Effort != "high" {
		t.Fatal(a.turnOptions(nil))
	}
	chip.ClickAt(ui.Point{X: slider.X + 12, Y: slider.Y + slider.H/2})
	chip.Frame()
	if a.turnOptions(nil).Effort != "" {
		t.Fatal(a.turnOptions(nil))
	}
	clickSetting(t, chip, "Team / second")
	if opts, _ := a.modelEfforts(); len(opts) > 0 {
		t.Fatal(opts)
	}
	clickSetting(t, tt, "DeepSeek Harness")
	clickSetting(t, tt, "协作")
	clickSetting(t, tt, "开启智能体团队协作")
	if a.turnOptions(nil).DSHTeam != "on" || a.currentProjectOptions().DSHTeam != "on" {
		t.Fatal(a.dshTeam)
	}
	team := ui.NewTester(a.mount(a.teamChip), 120, 48)
	team.Frame()
	if !team.Checked("关闭智能体团队协作") {
		t.Fatal("team switch should be on")
	}
	clickSetting(t, team, "关闭智能体团队协作")
	if team.Checked("开启智能体团队协作") || a.turnOptions(nil).DSHTeam != "off" {
		t.Fatal(a.dshTeam)
	}
	clickSetting(t, team, "开启智能体团队协作")
	if a.turnOptions(nil).DSHTeam != "on" {
		t.Fatal(a.dshTeam)
	}
	clickSetting(t, tt, "恢复跟随 Harness")
	if a.turnOptions(nil).DSHTeam != "" {
		t.Fatal(a.dshTeam)
	}
	a.dshPlugins.entries = []deepseek.Plugin{{ID: "one", Title: "插件一"}, {ID: "two", Title: "工具二", Tool: true}}
	clickSetting(t, tt, "插件")
	if !tt.HasText("插件一") || tt.HasText("工具二") {
		t.Fatal(tt.Texts())
	}
	clickSetting(t, tt, "内置工具")
	if !tt.HasText("工具二") || tt.HasText("插件一") {
		t.Fatal(tt.Texts())
	}
}
