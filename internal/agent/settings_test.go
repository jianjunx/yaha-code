package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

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
	a, _, path := settingsApp(t, editorBody)
	a.autoSave = "off"
	a.tabs[0].Ed.Buffer.Edit(editor.Edit{Start: 0, End: len(editorBody), Text: "package edited\n"})
	a.autoSaveTick()
	a.autoSaveTick()
	time.Sleep(50 * time.Millisecond)
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != editorBody {
		t.Fatalf("the file changed with auto-save off: %q", got)
	}
}

// TestTimedAutoSaveWritesAfterTheWait: a keystroke starts the clock, the
// wait runs it down, and the next frame after it writes the file. The
// wait is the shortest one the sheet offers — a second — so the test
// stays honest about what a user picks.
func TestTimedAutoSaveWritesAfterTheWait(t *testing.T) {
	a, _, path := settingsApp(t, editorBody)
	a.setAutoSave("delay")
	a.setAutoSaveDelay(1000)
	const edited = "package edited\n"
	a.tabs[0].Ed.Buffer.Edit(editor.Edit{Start: 0, End: len(editorBody), Text: edited})
	a.autoSaveTick()
	a.autoSaveTick()
	// Still inside the wait: nothing on disk yet.
	time.Sleep(50 * time.Millisecond)
	a.autoSaveTick()
	if got, _ := os.ReadFile(path); string(got) == edited {
		t.Fatal("the file was saved before the wait ran out")
	}
	time.Sleep(1100 * time.Millisecond)
	a.autoSaveTick()
	waitForFile(t, path, edited)
}

// TestFocusAutoSaveWritesWhenTheKeyboardLeaves: switching tabs is the
// editor losing the keyboard for good, so the focus mode writes there.
func TestFocusAutoSaveWritesWhenTheKeyboardLeaves(t *testing.T) {
	a, _, path := settingsApp(t, editorBody)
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
	a.autoSaveTick()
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
	tt := ui.NewTester(a.composer, 540, 220)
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
	tt.Move(x, y)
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
