package agent

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"my-codex/internal/codex"
	"my-codex/internal/workspace"
)

func TestWorkspaceHintsOnlyReloadAffectedCachedDirectories(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	a.gitWorkdir = a.cwd
	a.gitBusy = true
	for _, name := range []string{".", "src", "src/nested", "unrelated"} {
		dir := filepath.Join(a.cwd, name)
		a.tree[dir] = []workspace.Entry{}
		a.treeBusy[dir] = true
	}
	a.applyWorkspaceHints([]mygo.FileEvent{{Op: mygo.FileHint, Path: "src", IsDir: true}, {Op: mygo.FileHint, Path: "src", IsDir: true}})
	for _, name := range []string{".", "src", "src/nested"} {
		if !a.treePending[filepath.Join(a.cwd, name)] {
			t.Errorf("did not reload %s", name)
		}
	}
	if a.treePending[filepath.Join(a.cwd, "unrelated")] {
		t.Fatal("unrelated directory was reloaded")
	}
	if !a.gitPending || a.gitPendingFull {
		t.Fatal("ordinary file change requested full Git history")
	}
	a.treePending = map[string]bool{}
	a.gitPending = false
	a.applyWorkspaceHints([]mygo.FileEvent{{Op: mygo.FileHint, Path: ".git", IsDir: true}})
	if len(a.treePending) != 0 || !a.gitPendingFull {
		t.Fatal("Git metadata change reloaded the file tree or skipped Git history")
	}
	a.gitPending, a.gitPendingFull = false, false
	a.applyWorkspaceHints([]mygo.FileEvent{{Op: mygo.FileHint, Path: ".", IsDir: true}})
	if !a.gitPending || !a.gitPendingFull {
		t.Fatal("a root hint may include Git metadata and must refresh history")
	}
}

func TestCommandCompletionRefreshesOnlyCurrentProjectGit(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	a.gitWorkdir = a.cwd
	a.gitBusy = true
	a.ensureSession(codex.SessionInfo{ID: "thread", CWD: a.cwd})
	for _, cwd := range []string{t.TempDir(), filepath.Join(a.cwd, "src")} {
		payload, err := json.Marshal(map[string]any{
			"threadId": "thread",
			"item":     map[string]any{"id": "command", "type": "commandExecution", "cwd": cwd, "status": "completed"},
		})
		if err != nil {
			t.Fatal(err)
		}
		a.onNotify("item/completed", payload)
		if a.gitPendingFull != (cwd == filepath.Join(a.cwd, "src")) {
			t.Fatalf("unexpected refresh request after command in %s", cwd)
		}
	}
}

func TestWatchExcludesDependencyAndBuildChurn(t *testing.T) {
	for _, path := range []string{"node_modules/pkg", "src/node_modules", ".git/objects/pack", ".git/logs/refs", ".mygo/dev", ".venv/lib", "__pycache__"} {
		if !ignoreWorkspacePath(path, true) {
			t.Errorf("watched %s", path)
		}
	}
	for _, path := range []string{"src", "docs", ".codex", ".git", ".git/refs/heads"} {
		if ignoreWorkspacePath(path, true) {
			t.Errorf("ignored project metadata %s", path)
		}
	}
}

func TestFileContentChangesDoNotInvalidateFilenameIndex(t *testing.T) {
	before := []workspace.Entry{{Name: "main.go", Size: 1}, {Name: "src", Dir: true}}
	after := []workspace.Entry{{Name: "main.go", Size: 200}, {Name: "src", Dir: true}}
	if !sameTreeNames(before, after) {
		t.Fatal("content size change invalidated filename catalog")
	}
	after[0].Name = "renamed.go"
	if sameTreeNames(before, after) {
		t.Fatal("rename did not invalidate filename catalog")
	}
}
