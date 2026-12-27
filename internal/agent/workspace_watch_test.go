package agent

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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

func TestAgentFileChangeRefreshesTreeAndCleanEditors(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	a.gitBusy = true
	a.treeBusy[a.cwd] = true
	a.ensureSession(codex.SessionInfo{ID: "thread", CWD: a.cwd})
	for _, name := range []string{"clean.md", "dirty.md"} {
		path := filepath.Join(a.cwd, name)
		ed := a.codeState(path, 0, false, "old")
		a.tabs = append(a.tabs, Tab{Kind: TabFile, Path: path, Ed: ed, saved: ed.Buffer.Version()})
	}
	clean, dirty := &a.tabs[len(a.tabs)-2], &a.tabs[len(a.tabs)-1]
	dirty.Ed.Buffer.Set("unsaved")
	a.onNotify("item/completed", json.RawMessage(`{"threadId":"thread","item":{"id":"change","type":"fileChange","status":"completed","changes":[{"path":"clean.md","kind":"update"}]}}`))
	first := clean.fileRead
	if !a.treePending[a.cwd] || first == nil || dirty.fileRead != nil {
		t.Fatal("missing reload or dirty editor reloaded")
	}
	a.applyWorkspaceHints([]mygo.FileEvent{{Path: "."}})
	latest := clean.fileRead
	if latest == nil || latest == first {
		t.Fatal("missing newer request")
	}
	a.finishFileRead(first, "stale error", nil, nil, "")
	if clean.Err != "" {
		t.Fatal("stale result applied")
	}
	a.finishFileRead(latest, "", a.codeState(clean.Path, 0, false, "new"), nil, "new")
	if clean.Body != "new" || clean.Ed.Buffer.String() != "new" || clean.dirty() {
		t.Fatal("preview or editor stale")
	}
	a.applyWorkspaceHints([]mygo.FileEvent{{Path: "clean.md"}})
	clean.Ed.Buffer.Set("typing")
	a.finishFileRead(clean.fileRead, "", a.codeState(clean.Path, 0, false, "external"), nil, "external")
	if clean.Ed.Buffer.String() != "typing" || dirty.Ed.Buffer.String() != "unsaved" {
		t.Fatal("edits lost")
	}
}

func TestBackgroundAgentKeepsFileComposition(t *testing.T) {
	a, tt, _ := editorApp(t)
	a.ensureSession(codex.SessionInfo{ID: "background"})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Compose("wen", 3)
	a.onNotify("turn/started", json.RawMessage(`{"threadId":"background","turn":{"id":"turn"}}`))
	a.onNotify("item/agentMessage/delta", json.RawMessage(`{"threadId":"background","itemId":"message","delta":"Hello"}`))
	a.live.git.refresh()
	tt.Frame()
	a.onNotify("turn/completed", json.RawMessage(`{"threadId":"background","turn":{"id":"turn","status":"completed"}}`))
	tt.Frame()
	if _, _, ok := a.tabs[0].Ed.MarkedRange(); !ok {
		t.Fatal("background updates interrupted composition in the file")
	}
	tt.Type("文")
	if got := a.tabs[0].Ed.Buffer.String(); got != "文" {
		t.Fatalf("editor = %q", got)
	}
}

func TestGitRefreshKeepsCommitComposition(t *testing.T) {
	a := New()
	a.cwd, a.panel, a.conn = t.TempDir(), PanelGit, ConnReady
	a.git = workspace.Status{Repo: true, Root: a.cwd, Branch: "main"}
	tt := ui.NewTester(a.view, 1180, 720)
	if err := tt.Click("提交信息（↵ 在 “main” 提交）"); err != nil {
		t.Fatal(err)
	}
	tt.Type("修改")
	tt.Compose("wenjian", 7)
	a.git.Untracked = []workspace.Change{{Path: "new.go"}}
	a.markChanges()
	a.live.git.refresh()
	tt.Frame()
	if !tt.HasText("new.go") {
		t.Fatal("missing new file in source control")
	}
	tt.Type("文件")
	if a.commitDraft != "修改文件" {
		t.Fatalf("commit draft = %q", a.commitDraft)
	}
}

func TestGitDirectoryMarksFollowStatus(t *testing.T) {
	a := New()
	root := t.TempDir()
	a.git = workspace.Status{Repo: true, Root: root,
		Staged:    []workspace.Change{{Path: "src/lib/staged.go"}},
		Changed:   []workspace.Change{{Path: "src/lib/changed.go"}},
		Untracked: []workspace.Change{{Path: "src-other/new.go"}},
	}
	a.markChanges()
	has := func(path string) bool { return a.dirChanged(filepath.Join(root, path)) }
	if !has("src") || !has("src/lib") || !has("src-other") || has("src/l") || has("src/lib/staged.go") {
		t.Fatal(a.gitDirs)
	}
	a.git.Staged, a.git.Changed = nil, nil
	a.markChanges()
	if has("src") || has("src/lib") || !has("src-other") || len(a.gitMarks) != 1 {
		t.Fatal("stale marks after removing files", a.gitDirs)
	}
	a.git = workspace.Status{}
	a.markChanges()
	if len(a.gitDirs) != 0 || len(a.gitMarks) != 0 {
		t.Fatal("marks survived leaving repository")
	}
}
