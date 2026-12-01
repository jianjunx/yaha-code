package agent

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"my-codex/internal/workspace"

	"github.com/egoist/mygo/ui"
)

// gitRepoWithBranch makes a temporary repository with a commit on main and
// a second branch checked out, or skips the test when git is missing.
func gitRepoWithBranch(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	runs := [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com",
			"commit", "-q", "--allow-empty", "-m", "first"},
		{"switch", "-q", "-c", "feature/jj1127"},
	}
	for _, args := range runs {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// gitPanelApp is a window showing the source control panel of a real
// repository, so a click goes through the same builders the window does.
func gitPanelApp(t *testing.T, dir string) (*App, *ui.Tester) {
	t.Helper()
	ctx := context.Background()
	a := New()
	a.cwd = dir
	a.conn = ConnReady
	a.themeMode = "light"
	a.panel = PanelGit
	a.git = workspace.ReadStatus(ctx, dir)
	a.branches, _ = workspace.Branches(ctx, dir)
	a.remotes, _ = workspace.RemoteBranches(ctx, dir)
	a.gitLog, _ = workspace.Log(ctx, a.git.Root, 5)
	tt := ui.NewTester(a.view, 1180, 820)
	tt.Frame()
	tt.Frame()
	return a, tt
}

// TestBranchRowOpensThePicker: a click on the branch's name opens the
// picker of every branch — the row used to answer only a menu, and the
// menu only offered switching from behind another step.
func TestBranchRowOpensThePicker(t *testing.T) {
	dir := gitRepoWithBranch(t)
	a, tt := gitPanelApp(t, dir)

	if err := tt.Click("切换分支"); err != nil {
		t.Fatalf("clicking the branch name: %v", err)
	}
	tt.Frame()
	if a.gitQuick == nil {
		t.Fatal("the branch name opened no picker")
	}
	if a.gitQuick.verb != "checkout" {
		t.Fatalf("the picker opened for %q", a.gitQuick.verb)
	}
	if got := len(a.gitQuickItems(a.gitQuick)); got != 2 {
		t.Fatalf("the picker lists %d branches, want both", got)
	}
}

func TestBranchPickerClosesWhenBranchRowDisappears(t *testing.T) {
	a, tt := gitPanelApp(t, gitRepoWithBranch(t))
	if err := tt.Click("切换分支"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.gitQuickOpen {
		t.Fatal("picker did not open")
	}

	a.git.Repo = false
	tt.Frame()
	tt.Frame()
	if a.gitQuick != nil || a.gitQuickOpen {
		t.Fatal("picker stayed open without its branch row")
	}

	a.git.Repo = true
	tt.Frame()
	if err := tt.Click("切换分支"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.gitQuickOpen {
		t.Fatal("picker did not reopen on the rebuilt branch row")
	}
}

// TestBranchChevronOpensTheMenu: the chevron beside the name is still the
// way to the operations that are not switching.
func TestBranchChevronOpensTheMenu(t *testing.T) {
	dir := gitRepoWithBranch(t)
	a, tt := gitPanelApp(t, dir)

	if err := tt.Click("分支操作"); err != nil {
		t.Fatalf("clicking the chevron: %v", err)
	}
	tt.Frame()
	if menu := tt.Menu(); len(menu) == 0 {
		t.Fatal("the chevron opened no menu")
	}
	if a.gitQuick != nil {
		t.Fatal("the chevron opened the picker instead of the menu")
	}
}

// TestGitPanelMenuOffersRemoteAndBranches: the header's "…" menu carries
// the remote's commands, the branch's, and the index's, and the remote's
// are disabled when the branch has no upstream rather than lying.
func TestGitPanelMenuOffersRemoteAndBranches(t *testing.T) {
	dir := gitRepoWithBranch(t)
	_, tt := gitPanelApp(t, dir)

	if err := tt.Click("面板操作"); err != nil {
		t.Fatalf("clicking the panel menu: %v", err)
	}
	tt.Frame()
	menu := tt.Menu()
	t.Logf("menu: %v", menu)
	for _, want := range []string{"拉取", "推送", "同步", "抓取", "切换分支…", "新建分支…", "删除分支…", "全部暂存"} {
		found := false
		for _, label := range menu {
			if label == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("the panel menu has no %q in %v", want, menu)
		}
	}
	// No upstream here: pulling would fail, so the item says so instead.
	if err := tt.ChooseMenuItem("拉取"); err == nil {
		t.Fatal("pull was live on a branch with no upstream")
	}
}

// TestCommitBoxTakesUnstagedChanges: an empty index no longer disables the
// button — the box asks to stage everything and commit, the way an editor
// does, instead of doing nothing at all.
func TestCommitBoxTakesUnstagedChanges(t *testing.T) {
	a := New()
	a.git = workspace.Status{
		Repo: true, Root: "/tmp",
		Changed:   []workspace.Change{{Path: "internal/agent/gitpanel.go"}},
		Untracked: []workspace.Change{{Path: "docs/new.md"}},
	}
	a.commitDraft = "fix: 提交框接受未暂存的改动"
	if !a.canCommit() {
		t.Fatal("the box refused a message with only unstaged changes")
	}
	a.commitDraft = "   "
	if a.canCommit() {
		t.Fatal("the box took a message of spaces")
	}
	a.commitDraft = "fix: x"
	a.git = workspace.Status{Repo: true, Root: "/tmp"}
	if a.canCommit() {
		t.Fatal("the box took a commit with nothing to record")
	}
}

// TestPromptChipOpensOnAClick: the chips over the prompt bar are menu
// buttons, so a plain click opens them; a context menu would answer only
// the secondary button and leave them looking dead.
func TestPromptChipOpensOnAClick(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	a.conn = ConnReady
	a.themeMode = "light"
	tt := ui.NewTester(a.view, 1180, 820)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("权限模式"); err != nil {
		t.Fatalf("clicking the chip: %v", err)
	}
	tt.Frame()
	if menu := tt.Menu(); len(menu) == 0 {
		t.Fatal("the chip opened no menu on a left click")
	}
	if err := tt.Click("帮我批准"); err != nil {
		t.Fatal(err)
	}
	if a.approvalPolicy != "on-request" || a.approvalReviewer != "auto_review" || a.sandbox != "workspace-write" {
		t.Fatal("automatic review did not select the workspace sandbox and reviewer")
	}
}

// TestChoosingABranchMovesTheTree: the whole way from a click on the
// branch's name to Git moving the working tree.
func TestChoosingABranchMovesTheTree(t *testing.T) {
	dir := gitRepoWithBranch(t)
	_, tt := gitPanelApp(t, dir)

	if err := tt.Click("切换分支"); err != nil {
		t.Fatalf("clicking the branch name: %v", err)
	}
	tt.Frame()
	if err := tt.Click("main"); err != nil {
		t.Fatalf("clicking the branch in the list: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		out, err := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output()
		if err == nil && strings.TrimSpace(string(out)) == "main" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the tree is on %q, want main", strings.TrimSpace(string(out)))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// gitRepoWithRemote is a repository with a real remote and one branch
// pushed to it, so the picker has an "origin/…" row to offer.
func gitRepoWithRemote(t *testing.T) string {
	t.Helper()
	dir := gitRepoWithBranch(t)
	remote := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "--bare", remote)
	run("-C", dir, "remote", "add", "origin", remote)
	run("-C", dir, "push", "-q", "origin", "main:topic")
	return dir
}

// TestPickerSwitchesToARemoteBranch: the picker lists the remote's
// branches beside the local ones, and choosing one brings it down as a
// local branch that tracks it, not a detached HEAD.
func TestPickerSwitchesToARemoteBranch(t *testing.T) {
	dir := gitRepoWithRemote(t)
	a, tt := gitPanelApp(t, dir)

	if err := tt.Click("切换分支"); err != nil {
		t.Fatalf("clicking the branch name: %v", err)
	}
	tt.Frame()
	found := false
	for _, it := range a.gitQuickItems(a.gitQuick) {
		if it.name == "origin/topic" && it.remote {
			found = true
		}
	}
	if !found {
		t.Fatalf("the picker does not offer origin/topic: %v", a.gitQuickItems(a.gitQuick))
	}

	if err := tt.Click("origin/topic"); err != nil {
		t.Fatalf("clicking the remote branch: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		out, err := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output()
		if err == nil && strings.TrimSpace(string(out)) == "topic" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the tree is on %q, want the local branch topic", strings.TrimSpace(string(out)))
		}
		time.Sleep(50 * time.Millisecond)
	}
	out, err := exec.Command("git", "-C", dir, "config", "branch.topic.remote").Output()
	if err != nil || strings.TrimSpace(string(out)) != "origin" {
		t.Fatalf("topic does not track origin: %q %v", strings.TrimSpace(string(out)), err)
	}
}

// TestPickerCreatesWhatWasTyped: a name the repository does not have yet
// becomes a branch from the picker, instead of a dead end where ↵ does
// nothing.
func TestPickerCreatesWhatWasTyped(t *testing.T) {
	dir := gitRepoWithBranch(t)
	_, tt := gitPanelApp(t, dir)

	if err := tt.Click("切换分支"); err != nil {
		t.Fatalf("clicking the branch name: %v", err)
	}
	tt.Frame()
	tt.Type("feat/typed")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)

	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "feat/typed").Run(); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the branch the picker offered was never created")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestPickerDismissesLikeADropdown: a press anywhere else, or Escape,
// puts the picker away — it is a dropdown, not a dialog the window has to
// be backed out of.
func TestPickerDismissesLikeADropdown(t *testing.T) {
	dir := gitRepoWithBranch(t)
	a, tt := gitPanelApp(t, dir)

	if err := tt.Click("切换分支"); err != nil {
		t.Fatalf("clicking the branch name: %v", err)
	}
	tt.Frame()
	if a.gitQuick == nil {
		t.Fatal("the picker did not open")
	}

	// Over the chat, far outside the panel and the row it hangs from.
	tt.ClickAt(120, 600)
	tt.Frame()
	if a.gitQuick != nil {
		t.Fatal("the picker stayed up after a press elsewhere")
	}

	if err := tt.Click("切换分支"); err != nil {
		t.Fatalf("clicking the branch name again: %v", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.gitQuick != nil {
		t.Fatal("the picker stayed up after Escape")
	}
}
