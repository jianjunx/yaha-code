package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"my-codex/internal/codex"
)

func TestSidebarProjectFoldsSurviveRestart(t *testing.T) {
	t.Setenv("MYCODEX_STATE", filepath.Join(t.TempDir(), "state.json"))
	root := filepath.Join(t.TempDir(), "fold-project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(flushState)
	a := New()
	a.cwd = root
	for index := 0; index < 7; index++ {
		id := fmt.Sprintf("chat-%d", index)
		a.ensureSession(codex.SessionInfo{ID: id, CWD: root, Name: id})
		a.order = append(a.order, id)
	}
	tt := ui.NewTester(a.sessionList, 360, 500)
	if err := tt.Click("更多 2 个"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("fold-project"); err != nil {
		t.Fatal(err)
	}
	flushState()
	b := New()
	if !b.folded[root] || !b.groupExpanded[root] {
		t.Fatal("sidebar fold and show-more states did not survive restart")
	}
	b.sessions, b.order = a.sessions, a.order
	tt = ui.NewTester(b.sessionList, 360, 500)
	if err := tt.Click("fold-project"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("收起"); err != nil {
		t.Fatal(err)
	}
	flushState()
	c := New()
	if c.folded[root] || c.groupExpanded[root] {
		t.Fatal("reopening the project or collapsing show-more was not saved")
	}
}

func TestGitHistoryCollapsedDefaultMigratesOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("MYCODEX_STATE", path)
	root := t.TempDir()
	t.Cleanup(flushState)
	old := state{Workspace: root, GitHistoryOpen: true, Projects: map[string]projectTabs{
		root: {View: &projectViewState{GitHistoryOpen: true}},
	}}
	data, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	a := New()
	if a.gitHistoryOpen {
		t.Fatal("old expanded default was not migrated")
	}
	a.gitHistoryOpen = true
	a.saveState()
	flushState()
	if !New().gitHistoryOpen {
		t.Fatal("an explicit choice after migration was discarded")
	}
}

func TestSidebarHeaderToggle(t *testing.T) {
	a := New()
	a.themeMode = "light"
	a.collapsed = false
	tt := ui.NewTester(a.view, 1180, 820)
	if err := tt.Click("收起侧栏"); err != nil {
		t.Fatal(err)
	}
	if !a.collapsed {
		t.Fatal("sidebar remained expanded")
	}
	if err := tt.Click("展开侧栏"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Yaha！"); a.collapsed || !ok {
		t.Fatal("sidebar brand did not return")
	}
}
