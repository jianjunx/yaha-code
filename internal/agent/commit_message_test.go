package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"my-codex/internal/agentapi"
	"my-codex/internal/workspace"
)

type commitMessageEngine struct {
	stubEngine
	path string
}

func (e commitMessageEngine) BinaryPath() string { return e.path }

func fakeCompletionCLI(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	path := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCommitMessageButton(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	dir := gitRepoWithBranch(t)
	if err := os.WriteFile(filepath.Join(dir, "welcome.txt"), []byte("hello world"), 0600); err != nil {
		t.Fatal(err)
	}
	path := fakeCompletionCLI(t, "grep -q 'hello world' || exit 1\necho '新增欢迎文案'")
	a := New()
	a.cwd, a.panel, a.conn, a.themeMode = dir, PanelGit, ConnReady, "light"
	a.agent, a.model = agentapi.KindCodex, "test"
	a.cli = commitMessageEngine{stubEngine{a.agent}, path}
	a.git = workspace.ReadStatus(t.Context(), dir)
	tt := ui.NewTester(a.mount(a.gitBody), 344, 272)
	tt.Frame()
	shot := func(name string) {
		if out := os.Getenv("MYCODEX_RENDER"); out != "" {
			writeActivityShot(t, tt, out, name+".png")
		}
	}
	shot("commit-message")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("生成提交信息")
	defer a.cancelCommitGeneration()
	for deadline := time.Now().Add(5 * time.Second); a.commitGen != nil && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
	if a.commitDraft != "新增欢迎文案" || !a.canCommit() || !tt.HasText(a.commitDraft) {
		t.Fatalf("draft=%q, enabled=%t", a.commitDraft, a.canCommit())
	}
	tt.MoveTo(ui.Point{X: 3, Y: 3})
	tt.Frame()
	shot("commit-message-filled")
	if st := workspace.ReadStatus(t.Context(), dir); len(st.Untracked) != 1 || len(st.Staged) != 0 {
		t.Fatal(st)
	}
	a.cli = commitMessageEngine{stubEngine{a.agent}, fakeCompletionCLI(t, "exec sleep 5")}
	click("生成提交信息")
	if a.commitGen == nil || a.canCommit() {
		t.Fatal("expected busy")
	}
	click("取消生成提交信息")
	if a.commitGen != nil || !a.canCommit() {
		t.Fatal("expected cancelled")
	}
	click("生成提交信息")
	tt.ClickAt(ui.Point{X: 64, Y: 54})
	tt.Type("测试")
	tt.Frame()
	if a.commitGen != nil || !strings.Contains(a.commitDraft, "测试") {
		t.Fatalf("typing didn't cancel: %q", a.commitDraft)
	}
	click("生成提交信息")
	tt.ClickAt(ui.Point{X: 64, Y: 54})
	tt.Compose("wen", 3)
	tt.Frame()
	if a.commitGen != nil {
		t.Fatal("composition didn't cancel generation")
	}
}

func TestCommitMessageFallbackAndStale(t *testing.T) {
	dir := gitRepoWithBranch(t)
	file := filepath.Join(dir, "example.go")
	if err := os.WriteFile(file, []byte("package hello\n"+strings.Repeat(" ", 2000)), 0600); err != nil {
		t.Fatal(err)
	}
	job := &commitGeneration{dir: dir, branch: "feature/jj1127"}
	generate := func(path string) string {
		msg, _ := generateCommitMessage(t.Context(), job, agentapi.KindClaude, path, "test")
		return msg
	}
	if msg := generate(""); msg != "新增 example.go" {
		t.Fatal(msg)
	}
	job.staged = true
	if msg := generate(""); msg != "" {
		t.Fatal("scope changed", msg)
	}
	job.staged = false
	job.draft = "原稿"
	if msg := generate(""); msg != "" {
		t.Fatal("overwrote draft", msg)
	}
	t.Setenv("TEST_CHANGE", file)
	if msg := generate(fakeCompletionCLI(t, "echo changed >> \"$TEST_CHANGE\"\necho '旧标题'")); msg != "" {
		t.Fatal("stale", msg)
	}
}
