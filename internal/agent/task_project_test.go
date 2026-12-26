package agent

import (
	"os"
	"path/filepath"
	"testing"

	"my-codex/internal/codex"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo/ui"
)

func TestNewTaskProjectPicker(t *testing.T) {
	a := New()
	root := t.TempDir()
	first, second := filepath.Join(root, "alpha-project"), filepath.Join(root, "beta-project")
	for _, path := range []string{first, second} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	a.cwd = second
	a.ensureSession(codex.SessionInfo{ID: "first", CWD: first})
	s := a.ensureSession(codex.SessionInfo{ID: "second", CWD: second})
	a.order = []string{"first", "second"}
	a.projectTabs[second] = projectTabs{Index: 0, Tabs: []tabState{{Kind: "thread", ID: s.Info.ID}}}
	a.newThread()
	if a.cwd != first || a.page != PageHome {
		t.Fatalf("expected the first project on the new-task page, got %q", a.cwd)
	}

	a.draft = "keep this draft"
	tt := ui.NewTester(a.mount(a.home), 1000, 680)
	if _, ok := tt.Find("选择任务分支"); ok {
		t.Fatal("branch picker should be hidden before Git initialization")
	}
	if err := tt.Click("选择项目"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("搜索项目"); err != nil {
		t.Fatal(err)
	}
	tt.Type("beta")
	if err := tt.Click("beta-project"); err != nil {
		t.Fatal(err)
	}
	if a.cwd != second || a.page != PageHome || a.tabIndex != -1 || a.draft != "" {
		t.Fatalf("project picker did not isolate the draft page: cwd=%s page=%v tabs=%d draft=%q", a.cwd, a.page, a.tabIndex, a.draft)
	}
	if saved := a.projectTabs[first].View; saved == nil || saved.Draft != "keep this draft" {
		t.Fatal("switching projects lost the original draft")
	}
	a.gitWorkdir = second
	a.git = workspace.Status{Root: second, Repo: true, Branch: "main"}
	a.branches = []string{"main", "experiment"}
	a.refresh()
	tt.Frame()
	if err := tt.Click("选择任务分支"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("experiment") {
		t.Fatalf("expected local branches in the picker, got %v", tt.Texts())
	}
}
