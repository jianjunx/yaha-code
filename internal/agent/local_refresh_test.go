package agent

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"my-codex/internal/codex"
	"my-codex/internal/workspace"
)

// Count rebuilds even when the other scroll views happen to be at offset
// zero and restoring them wouldn't paint a visible scroll indicator.
func TestLocalActionsKeepWindowMounted(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(flushState)
	window := func(t *testing.T, a *App) (*ui.Tester, func(string)) {
		a.conn = ConnReady
		builds := 0
		tt := ui.NewTesterWith(a.mount(func() {
			builds++
			a.windowContent()
		}), 1280, 800, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		return tt, func(label string) {
			t.Helper()
			before := builds
			pick(t, tt, label)
			if builds != before {
				t.Errorf("%s rebuilt the window %d times", label, builds-before)
			}
		}
	}

	t.Run("chat", func(t *testing.T) {
		a := New()
		a.panel, a.page = PanelNone, PageChat
		s := a.ensureSession(codex.SessionInfo{ID: "chat"})
		a.current = s
		s.Items = []*codex.Item{{ID: "cmd", TurnID: "turn", Kind: codex.KindCommand, Command: "go test", Status: "completed"}}
		s.finishTurn("turn", "completed", 0)
		s.Plan = []codex.TurnPlanStep{{Step: "Run tests"}}
		tt, click := window(t, a)
		editor := a.composition.element
		click("本轮过程")
		if !tt.HasText("go test") {
			t.Fatal("missing command")
		}
		click("待办任务")
		if !tt.HasText("Run tests") || !editor.Valid() {
			t.Fatal("missing checklist or composer remounted")
		}
	})

	t.Run("git", func(t *testing.T) {
		a := New()
		a.cwd, a.panel = t.TempDir(), PanelGit
		a.git = workspace.Status{Repo: true, Root: a.cwd, Branch: "main", Changed: []workspace.Change{{Path: "example.go"}}}
		a.gitLog = []workspace.CommitEntry{{Short: "abc123", Subject: "Change example"}}
		a.gitHistoryOpen = false
		tt, click := window(t, a)
		click("更改")
		if tt.HasExactText("example.go") {
			t.Fatal("still expanded")
		}
		click("最近提交")
		if !tt.HasText("Change example") {
			t.Fatal("missing commit")
		}
	})

	t.Run("search", func(t *testing.T) {
		a := New()
		a.cwd, a.panel = t.TempDir(), PanelSearch
		a.findQuery = "example"
		a.findRes = workspace.Result{Query: a.findQuery, Files: 1, Hits: []workspace.Hit{{Path: "match.go", Line: 3, Text: "example"}}}
		tt, click := window(t, a)
		click("match.go")
		if !a.findFolded["match.go"] || tt.HasExactText("match.go:3") {
			t.Fatal("search results did not fold")
		}
		click("替换")
		tt.Type("ac")
		tt.Key(0, ui.KeyLeft)
		click("包含与排除")
		tt.Type("b")
		if !a.findFiltersOpen || a.findReplace != "abc" {
			t.Fatalf("filters or caret lost, replacement=%q", a.findReplace)
		}
		click("清空")
		if a.findQuery != "" || tt.HasExactText("match.go") {
			t.Fatal("search input or results did not clear")
		}
		click("区分大小写")
		if !a.findOpts.CaseSensitive {
			t.Fatal("search mode did not change")
		}
	})

	t.Run("editor", func(t *testing.T) {
		a := New()
		a.panel = PanelNone
		path := filepath.Join(t.TempDir(), "example.md")
		ed := a.codeState(path, 0, false, "# Test")
		a.tabs = []Tab{{Kind: TabFile, Path: path, Ed: ed, saved: ed.Buffer.Version(), Body: "# Test"}}
		a.tabIndex = 0
		a.focusCode = a.tabs[0].key()
		tt, click := window(t, a)
		click("自动折行")
		if !ed.SoftWrap || !ed.Focused() {
			t.Fatalf("wrap=%t focused=%t", ed.SoftWrap, ed.Focused())
		}
		click("预览 Markdown")
		if !tt.HasExactText("预览") {
			t.Fatal("preview did not open")
		}
	})

	t.Run("diff", func(t *testing.T) {
		a := New()
		a.panel = PanelNone
		a.tabs, a.tabIndex = []Tab{{Kind: TabTurnDiff, Path: "code.go"}}, 0
		_, click := window(t, a)
		click("并排对比")
		click("自动折行")
		if !a.tabs[0].Split || !a.tabs[0].Wrap {
			t.Fatal("diff options did not change")
		}
	})

	t.Run("sidebar and terminal", func(t *testing.T) {
		a := New()
		a.panel, a.collapsed, a.termOpen, a.termIndex = PanelNone, false, true, 0
		a.terms = []*termTab{{Name: "one", Term: terminalFixture(t, "> ")}, {Name: "two", Term: terminalFixture(t, "> ")}}
		tt, click := window(t, a)
		click("搜索任务")
		tt.Type("abc")
		if a.search != "abc" {
			t.Fatal("sidebar search did not take focus")
		}
		click("关闭搜索")
		click("终端 two")
		if a.searching || a.termIndex != 1 {
			t.Fatal("search did not close or terminal did not switch")
		}
		click("终端  ⌃`")
		if a.termOpen || tt.HasExactText("终端 two") {
			t.Fatal("terminal did not close")
		}
	})

	t.Run("settings", func(t *testing.T) {
		a := New()
		a.panel = PanelNone
		a.openSettings(settingsAppearance)
		_, click := window(t, a)
		click("编辑器")
		if a.settingsTab != settingsEditor {
			t.Fatal("settings page not selected")
		}
	})
}
