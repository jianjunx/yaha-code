package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// settingsApp is an app with one file tab open, for the sheet and the
// auto-save tests.
func settingsApp(t *testing.T, body string) (*App, *ui.Tester, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	a := New()
	a.cwd = dir
	a.conn = ConnReady
	a.themeMode = "light"
	a.panel = PanelNone
	ed := a.codeState(path, 0, false, body)
	a.tabs = []Tab{{Kind: TabFile, Path: path, Wrap: false, Ed: ed,
		saved: ed.Buffer.Version()}}
	a.tabIndex = 0
	a.activateTab(0)
	tt := ui.NewTester(a.view, 1180, 820)
	tt.Frame()
	tt.Frame()
	return a, tt, path
}

// TestCommaOpensSettingsAndEscapeLeaves: the sheet is a window-level
// affair — ⌘, from anywhere, Escape back — and while it is up the
// window's own shortcuts stand down, so ⌘W does not close a tab behind
// it.
func TestCommaOpensSettingsAndEscapeLeaves(t *testing.T) {
	a, tt, _ := settingsApp(t, editorBody)
	if a.settingsOpen {
		t.Fatal("the sheet opened by itself")
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if !a.settingsOpen {
		t.Fatal("⌘, did not open the settings sheet")
	}
	// The sheet is over the window: the key that closes a tab does
	// nothing while it is up.
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if len(a.tabs) != 1 {
		t.Fatalf("⌘W closed a tab behind the settings sheet: %d tabs", len(a.tabs))
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("Escape did not leave the settings sheet")
	}
	// And ⌘, again closes it: it is a toggle, not only an opener.
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("⌘, left the sheet open the second time")
	}
}

// TestSettingsPagesSwitch: the nav picks the page, and a page out of
// range falls back to the first rather than drawing nothing.
func TestSettingsPagesSwitch(t *testing.T) {
	a, _, _ := settingsApp(t, editorBody)
	a.openSettings(9)
	if a.settingsTab != 0 {
		t.Fatalf("a page out of range opened %d", a.settingsTab)
	}
	a.openSettings(2)
	if a.settingsTab != 2 || !a.settingsOpen {
		t.Fatalf("openSettings(2) left tab=%d open=%v", a.settingsTab, a.settingsOpen)
	}
	a.closeSettings()
	if a.settingsOpen {
		t.Fatal("closeSettings left the sheet open")
	}
}

// TestAutoSaveSurvivesALaunch: the choice is written to the state file and
// read back, the way every other window choice is.
func TestAutoSaveSurvivesALaunch(t *testing.T) {
	a, _, _ := settingsApp(t, editorBody)
	a.setAutoSave("delay")
	a.setAutoSaveDelay(1000)
	flushState()

	b := New()
	if b.autoSave != "delay" {
		t.Fatalf("the next launch reads autoSave %q, want delay", b.autoSave)
	}
	if b.autoSaveDelay != 1000 {
		t.Fatalf("the next launch reads a delay of %d ms, want 1000", b.autoSaveDelay)
	}
}

// TestAutoSaveValuesNormalize: a value the sheet does not offer — an old
// file, a hand-edited one — falls back to the safe reading.
func TestAutoSaveValuesNormalize(t *testing.T) {
	if got := normalizeAutoSave("whenever"); got != "off" {
		t.Fatalf("normalizeAutoSave(whatever) = %q", got)
	}
	if got := normalizeAutoSave("focus"); got != "focus" {
		t.Fatalf("normalizeAutoSave(focus) = %q", got)
	}
	if got := normalizeAutoSaveDelay(7); got != 3000 {
		t.Fatalf("normalizeAutoSaveDelay(7) = %d, want the 3 s default", got)
	}
	if got := normalizeAutoSaveDelay(10000); got != 10000 {
		t.Fatalf("normalizeAutoSaveDelay(10000) = %d", got)
	}
}

// TestOffAutoSaveWritesNothing: the default keeps the file untouched
// until ⌘S.
func TestOffAutoSaveWritesNothing(t *testing.T) {
	a, tt, path := settingsApp(t, editorBody)
	a.autoSave = "off"
	a.tabs[0].Ed.Buffer.Edit(editor.Edit{Start: 0, End: len(editorBody), Text: "package edited\n"})
	tt.Frame()
	tt.Frame()
	time.Sleep(50 * time.Millisecond)
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != editorBody {
		t.Fatalf("the file changed with auto-save off: %q", got)
	}
}

// Advance only the UI clock after typing. No mouse event or forced frame
// should be needed to write the file.
func TestTimedAutoSaveWritesAfterTheWait(t *testing.T) {
	a, tt, path := settingsApp(t, editorBody)
	a.setAutoSave("delay")
	a.setAutoSaveDelay(1000)
	buf := a.tabs[0].Ed.Buffer
	buf.Edit(editor.Edit{Start: 0, End: len(editorBody), Text: "package edit"})
	tt.Frame()
	tt.Advance(600 * time.Millisecond)
	lastEdit := tt.Now()
	buf.Edit(editor.Edit{Start: 12, End: 12, Text: "ed\n"})
	tt.Frame()
	// Both Frame and Advance render one extra refresh interval in MyGo 1.0.
	frame := tt.Now().Sub(lastEdit)
	tt.Advance(999*time.Millisecond - 2*frame)
	if got, err := os.ReadFile(path); err != nil || string(got) != editorBody {
		t.Fatalf("file changed before the last edit's deadline: %q, %v", got, err)
	}
	tt.Advance(time.Millisecond)
	waitForFile(t, path, "package edited\n")
}

// TestFocusAutoSaveWritesWhenTheKeyboardLeaves: switching tabs is the
// editor losing the keyboard for good, so the focus mode writes there.
func TestFocusAutoSaveWritesWhenTheKeyboardLeaves(t *testing.T) {
	a, tt, path := settingsApp(t, editorBody)
	dir := filepath.Dir(path)
	other := filepath.Join(dir, "other.go")
	if err := os.WriteFile(other, []byte("package other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ed := a.codeState(other, 0, false, "package other\n")
	a.tabs = append(a.tabs, Tab{Kind: TabFile, Path: other, Ed: ed, saved: ed.Buffer.Version()})
	a.setAutoSave("focus")
	const edited = "package edited\n"
	a.tabs[0].Ed.Buffer.Edit(editor.Edit{Start: 0, End: len(editorBody), Text: edited})
	// The tab is dirty and still on screen: no save yet.
	tt.Frame()
	if got, _ := os.ReadFile(path); string(got) == edited {
		t.Fatal("the file was saved while its editor still had the keyboard")
	}
	a.activateTab(1)
	waitForFile(t, path, edited)
}

// TestTheSheetKeepsTheKeyboardFromTheFileBehind: a file opens focused,
// so a sheet that let keystrokes through would edit the file behind it.
// The card takes the keyboard while it is up.
func TestTheSheetKeepsTheKeyboardFromTheFileBehind(t *testing.T) {
	a, tt, _ := settingsApp(t, editorBody)
	if !a.tabs[0].Ed.Focused() {
		t.Fatal("the file did not open focused")
	}
	before := a.tabs[0].Ed.Buffer.String()
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	tt.Type("X")
	tt.Frame()
	if got := a.tabs[0].Ed.Buffer.String(); got != before {
		t.Fatalf("typing with the sheet up reached the file behind it: %q", got)
	}
	// And the keyboard comes back to the editor when the sheet closes.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if !a.tabs[0].Ed.Focused() {
		t.Fatal("closing the sheet did not give the keyboard back to the editor")
	}
}

// waitForFile polls a file for the text an auto-save is expected to land:
// the write happens on a goroutine, off the UI thread.
func waitForFile(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got, err := os.ReadFile(path)
		if err == nil && string(got) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, _ := os.ReadFile(path)
	t.Fatalf("the file never held %q; it has %q", want, got)
}

func TestComposerEffortSlider(t *testing.T) {
	a := New()
	a.effort = "high"
	a.model = "gpt-6-luna"
	a.models = []codex.Model{
		{Model: "gpt-6-sol", DisplayName: "GPT-6 Sol"},
		{Model: a.model, DisplayName: "GPT-6 Luna"},
	}
	tt := ui.NewTester(a.mount(a.composer), 540, 220)
	if !tt.HasText("GPT-6 Luna 高") {
		t.Fatal("composer does not show the model and current effort")
	}
	if err := tt.Click("选择模型"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("高") {
		t.Fatal("selected model does not show its current effort")
	}
	slider, ok := tt.Find("推理强度")
	if !ok {
		t.Fatal("model menu does not contain the effort slider")
	}
	x, y := slider.X+slider.W/2, slider.Y+slider.H/2
	before := tt.Image().RGBAAt(int(x), int(slider.Y+1))
	tt.MoveTo(ui.Point{X: x, Y: y})
	if after := tt.Image().RGBAAt(int(x), int(slider.Y+1)); after != before {
		t.Fatalf("slider background changed on hover: %v to %v", before, after)
	}
	if err := tt.Click("推理强度"); err != nil {
		t.Fatal(err)
	}
	a.effort = "high"
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	if a.effort != "xhigh" {
		t.Fatalf("right arrow selected %q, want xhigh", a.effort)
	}
	tt.Frame()
	if a.effort != "xhigh" {
		t.Fatalf("selection changed after rebuilding: %q", a.effort)
	}
	if !tt.HasText("GPT-6 Luna 极高") || !tt.HasText("极高") {
		t.Fatal("composer label did not update after changing effort")
	}
}

func TestComposerCodexSpeed(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Setenv("MYCODEX_CWD", "")
	t.Cleanup(flushState)
	a := New()
	a.cwd = t.TempDir()
	a.agent, a.model, a.effort = agentapi.KindCodex, "model-a", "high"
	a.models = []codex.Model{
		{Model: "model-a", DisplayName: "Model A", ServiceTiers: []codex.ModelServiceTier{{ID: "priority", Name: "Fast"}}},
		{Model: "model-b", DisplayName: "Model B"},
	}
	a.engineInfos[a.agent] = engineInfo{cfg: codex.Config{ServiceTier: "priority"}}
	tt := ui.NewTester(a.mount(a.composer), 600, 400)
	indicator, shown := tt.Find("高速模式已开启")
	model, labeled := tt.Find("Model A 高")
	if !shown || !labeled || indicator.X+indicator.W > model.X || a.turnOptions(nil).ServiceTierForTurn != "priority" {
		t.Fatalf("expected fast indicator before model, got %+v and %+v", indicator, model)
	}
	if err := tt.Click("选择模型"); err != nil {
		t.Fatal(err)
	}
	bolt, found := tt.Find("高速模式")
	slider, hasSlider := tt.Find("推理强度")
	if !found || !hasSlider || bolt.X+bolt.W > slider.X || bolt.Y+bolt.H/2 != slider.Y+slider.H/2 || !tt.Checked("高速模式") {
		t.Fatalf("expected checked bolt left of effort slider, got %+v and %+v", bolt, slider)
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "codex-speed.png")
	}
	if err := tt.Click("高速模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "codex-speed-off.png")
	}
	if _, shown := tt.Find("高速模式已开启"); shown {
		t.Fatal("standard speed still shows the fast indicator")
	}
	if opts := a.turnOptions(nil); tt.Checked("高速模式") || opts.ServiceTierForTurn != "default" || opts.Effort != "high" || !tt.HasText("Model A 高") {
		t.Fatalf("failed to override priority: %+v, %v", opts, tt.Texts())
	}
	flushState()
	restarted := New()
	if restarted.codexSpeed != "default" {
		t.Fatal("project lost explicit standard speed on restart")
	}
	restarted.restoreProjectOptions(t.TempDir())
	if restarted.codexSpeed != "" {
		t.Fatal("speed override leaked to another project")
	}
	if err := tt.Click("高速模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, shown := tt.Find("高速模式已开启"); !shown || a.turnOptions(nil).ServiceTierForTurn != "priority" || !tt.HasText("Model A 高") {
		t.Fatal("failed to enable fast mode")
	}
	if err := tt.Click("Model B"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选择模型"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("高速模式"); ok || a.turnOptions(nil).ServiceTierForTurn != "" {
		t.Fatal("unsupported model offers priority")
	}
	a.agent, a.model = agentapi.KindClaude, "model-a"
	if a.turnOptions(nil).ServiceTierForTurn != "" {
		t.Fatal("Codex speed leaked into another engine")
	}
}

func TestCodexSpeedCatalog(t *testing.T) {
	a := New()
	a.agent, a.model = agentapi.KindCodex, "sample"
	a.models = []codex.Model{{Model: a.model, AdditionalSpeedTiers: []string{"fast"}}}
	if fast, tier := a.codexTiers(); fast != "priority" || tier != "" {
		t.Fatalf("legacy catalog should offer fast without enabling it: %q, %q", fast, tier)
	}
	a.models[0].ServiceTiers = []codex.ModelServiceTier{{ID: "ultrafast"}}
	if fast, _ := a.codexTiers(); fast != "" {
		t.Fatal("ultrafast was mistaken for fast")
	}
	a.models[0].ServiceTiers = append(a.models[0].ServiceTiers, codex.ModelServiceTier{ID: "priority"})
	a.models[0].DefaultServiceTier = "priority"
	if tier := a.turnOptions(nil).ServiceTierForTurn; tier != "priority" {
		t.Fatalf("ignored catalog default: %q", tier)
	}
}

func TestTurnOptionsUseSupportedModelEffort(t *testing.T) {
	a := New()
	a.model = "gpt-6.2-sol"
	if err := json.Unmarshal([]byte(`[{"model":"gpt-6.2-sol","defaultReasoningEffort":"medium",
		"supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"medium"},{"reasoningEffort":"high"},
		{"reasoningEffort":"xhigh"},{"reasoningEffort":"max"},{"reasoningEffort":"ultra"}]}]`), &a.models); err != nil {
		t.Fatal(err)
	}
	for saved, want := range map[string]string{"minimal": "low", "high": "high", "ultra": "max", "none": "medium"} {
		a.effort = saved
		if got := a.turnOptions(nil).Effort; got != want {
			t.Errorf("saved effort %q sent as %q, want %q", saved, got, want)
		}
	}
}

func TestExtensionSettingsScopes(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	a.hookEditor = hookEditorState{root: a.workdir(), loaded: true}
	for scope, event := range []string{"SessionStart", "Stop"} {
		path := filepath.Join(a.cwd, event+".json")
		if err := writeHookDraft(path, nil, hookDraft{group: -1, event: event, command: "private command", status: "可见说明"}, false); err != nil {
			t.Fatal(err)
		}
		a.hookEditor.docs[scope] = readHookDocument(path)
	}
	tt := ui.NewTester(a.mount(a.hookSettings), 680, 550)
	for _, label := range []string{"全局钩子", "项目钩子", "会话开始", "回复结束", "可见说明"} {
		if !tt.HasText(label) {
			t.Fatalf("missing %q in %v", label, tt.Texts())
		}
	}
	if tt.HasText("private command") {
		t.Fatal("raw hook command shown in the list")
	}
	a.extensionSettings.root = a.workdir()
	a.extensionSettings.section = 1
	if err := json.Unmarshal([]byte(`{"config":{"mcp_servers":{"mine":{"command":"mine"},"managed":{"url":"https://example.test"}}},"layers":[{"name":{"type":"user","file":"/config.toml","profile":"work"},"config":{"mcp_servers":{"managed":{"url":"https://example.test"}}}},{"name":{"type":"user","file":"/config.toml"},"config":{"mcp_servers":{"mine":{"command":"mine"}}}}]}`), &a.extensionSettings.config); err != nil {
		t.Fatal(err)
	}
	tt = ui.NewTester(a.mount(a.extensionsPage), 680, 550)
	for _, label := range []string{"mine", "managed", "由其他配置层管理", "添加 MCP"} {
		if !tt.HasText(label) {
			t.Fatalf("missing %q in %v", label, tt.Texts())
		}
	}
	if _, exists := a.extensionSettings.config.userMCP()["managed"]; exists {
		t.Fatal("profile-owned MCP server became editable through the base user layer")
	}
}

func TestHookFormPreservesExistingFieldsAndRejectsStaleSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	original := []byte(`{"version":1,"hooks":{"SessionStart":[{"meta":"keep","hooks":[{"type":"command","command":"old","async":true},{"type":"command","command":"sibling"}]}]}}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	draft := hookDraft{event: "SessionStart", group: 0, index: 0, command: "new", status: "启动", timeout: "8"}
	if err := writeHookDraft(path, original, draft, false); err != nil {
		t.Fatal(err)
	}
	doc := readHookDocument(path)
	if doc.err != nil {
		t.Fatal(doc.err)
	}
	handlers := doc.handlers("SessionStart", 0)
	if len(handlers) != 2 || hookString(handlers[0], "command") != "new" || string(handlers[0]["async"]) != "true" || hookString(handlers[1], "command") != "sibling" || hookString(doc.events["SessionStart"][0], "meta") != "keep" || string(doc.fields["version"]) != "1" {
		t.Fatal("editing a hook changed surrounding configuration")
	}
	if err := writeHookDraft(path, original, draft, true); err == nil {
		t.Fatal("stale deletion succeeded")
	}
	if err := writeHookDraft(path, doc.data, draft, true); err != nil {
		t.Fatal(err)
	}
	doc = readHookDocument(path)
	if rows := doc.handlers("SessionStart", 0); len(rows) != 1 || hookString(rows[0], "command") != "sibling" {
		t.Fatal("deleting a hook removed its sibling")
	}
}

func TestSettingsClickInsideAndOutside(t *testing.T) {
	a, tt, _ := settingsApp(t, editorBody)
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	title, ok := tt.Find("设置")
	if !ok {
		t.Fatal("settings header missing")
	}
	tt.ClickAt(ui.Point{X: title.X + title.W/2, Y: title.Y + title.H/2})
	if !a.settingsOpen {
		t.Fatal("clicking inside the settings header dismissed the modal")
	}
	if err := tt.Click("工作区"); err != nil {
		t.Fatal(err)
	}
	if !a.settingsOpen || a.settingsTab != 3 {
		t.Fatal("clicking settings navigation dismissed the modal")
	}
	tt.ClickAt(ui.Point{X: 24, Y: 110})
	if a.settingsOpen {
		t.Fatal("clicking outside did not dismiss the modal")
	}
}
