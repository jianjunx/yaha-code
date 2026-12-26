package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-codex/internal/workspace"

	s "github.com/egoist/mygo/style"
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
	refs, err := workspace.ReadBranches(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	a.branches, a.remotes, a.branchTips = refs.Local, refs.Remote, refs.Tips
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

func renderBranchPicker(t *testing.T, tt *ui.Tester, file string) {
	t.Helper()
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		f, err := os.Create(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := pngEncode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBranchPickerShowsCommitDetails(t *testing.T) {
	dir := gitRepoWithRemote(t)
	if out, err := exec.Command("git", "-C", dir, "-c", "user.name=张三", "-c", "user.email=t@example.com", "commit", "--allow-empty", "-m", "更新分支列表").CombinedOutput(); err != nil {
		t.Fatalf("commit: %v: %s", err, out)
	}
	a, tt := gitPanelApp(t, dir)
	if err := tt.Click("切换分支"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	renderBranchPicker(t, tt, "branch-picker.png")
	if os.Getenv("MYCODEX_RENDER") != "" {
		a.themeMode = "dark"
		a.refresh()
		tt.Frame()
		renderBranchPicker(t, tt, "branch-picker-dark.png")
	}
	for _, name := range []string{"feature/jj1127", "origin/topic"} {
		tip := a.branchTips[name]
		if tip.When.IsZero() || tip.Short == "" || !tt.HasText(relativeTime(tip.When)) || !tt.HasText(tip.Author+" • "+tip.Short+" • "+tip.Subject) {
			t.Fatalf("missing details for %s: %+v", name, tip)
		}
	}
	if a.branchTips["feature/jj1127"].Subject != "更新分支列表" || a.branchTips["origin/topic"].Subject != "first" {
		t.Fatal("wrong branch tips")
	}
}

func TestBranchPickerActions(t *testing.T) {
	a, tt := gitPanelApp(t, gitRepoWithBranch(t))
	for _, action := range []struct{ label, verb string }{{"创建分支", "new"}, {"合并…", "merge"}} {
		if err := tt.Click("切换分支"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		create, ok := tt.Find("创建分支")
		merge, found := tt.Find("合并…")
		branch, visible := tt.Find("main")
		if !ok || !found || !visible || create.Y >= merge.Y || merge.Y >= branch.Y {
			t.Fatal("expected create and merge above the branches")
		}
		if err := tt.Click(action.label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.gitQuick == nil || a.gitQuick.verb != action.verb {
			t.Fatalf("%s opened %v", action.label, a.gitQuick)
		}
		tt.Type("test")
		tt.Frame()
		if a.gitQuick.value != "test" {
			t.Fatal("branch field did not receive focus")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
}

func TestBranchPickerActionsScrollWithBranches(t *testing.T) {
	a, tt := gitPanelApp(t, gitRepoWithBranch(t))
	a.panelW = panelMin
	a.git.Ahead = 1
	for i := 0; i < 20; i++ {
		name := fmt.Sprintf("topic-%d", i)
		a.branches = append(a.branches, name)
		a.branchTips[name] = a.branchTips["main"]
	}
	a.refresh()
	tt.Frame()
	if err := tt.Click("切换分支"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	row, ok := tt.Find("创建分支")
	if !ok {
		t.Fatal("missing create action")
	}
	anchor, found := tt.Find("切换分支")
	if !found || row.X < anchor.X || row.X+row.W > anchor.X+panelMin {
		t.Fatalf("branch list outside narrow panel: anchor=%v row=%v", anchor, row)
	}
	tt.Scroll(ui.Point{X: row.X + 10, Y: row.Y + 10}, 0, 150)
	tt.Frame()
	renderBranchPicker(t, tt, "branch-scroll.png")
	if after, visible := tt.Find("创建分支"); visible && after.H > 0 && after.Y >= row.Y {
		t.Fatalf("create action stayed pinned: %v -> %v", row, after)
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
	a.refresh()
	tt.Frame()
	tt.Frame()
	if a.gitQuick != nil || a.gitQuickOpen {
		t.Fatal("picker stayed open without its branch row")
	}

	a.git.Repo = true
	a.refresh()
	tt.Frame()
	if err := tt.Click("切换分支"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.gitQuickOpen {
		t.Fatal("picker did not reopen on the rebuilt branch row")
	}
}

func TestGitBranchRowShowsActionsForDivergence(t *testing.T) {
	a, tt := gitPanelApp(t, gitRepoWithBranch(t))
	a.git.Upstream = "origin/main"
	for _, state := range []struct {
		name          string
		ahead, behind int
	}{
		{name: "up to date"},
		{name: "ahead", ahead: 2},
		{name: "behind", behind: 3},
		{name: "diverged", ahead: 2, behind: 3},
	} {
		t.Run(state.name, func(t *testing.T) {
			a.git.Ahead, a.git.Behind = state.ahead, state.behind
			a.refresh()
			tt.Frame()
			for _, check := range []struct {
				label string
				want  bool
			}{
				{"2 个未推送的提交", state.ahead > 0},
				{"3 个可拉取的提交", state.behind > 0},
				{"推送", state.ahead > 0},
				{"拉取", state.behind > 0},
				{"同步", state.ahead > 0 && state.behind > 0},
				{"分支操作", false},
			} {
				if _, got := tt.Find(check.label); got != check.want {
					t.Errorf("%q visible = %t, want %t", check.label, got, check.want)
				}
			}
		})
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
	menu := tt.Texts()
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
	if item, ok := tt.AccessNamed("拉取"); !ok || !item.Disabled {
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
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	a := New()
	a.cwd = t.TempDir()
	a.conn = ConnReady
	a.themeMode = "light"
	tt := ui.NewTester(a.view, 1180, 820)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("帮我批准") || a.turnOptions(nil).Reviewer != "auto_review" {
		t.Fatal("Codex should default to automatic review")
	}
	if err := tt.Click("权限模式"); err != nil {
		t.Fatalf("clicking the chip: %v", err)
	}
	tt.Frame()
	if !tt.HasText("请求批准") {
		t.Fatal("the chip opened no menu on a left click")
	}
	if err := tt.Click("请求批准"); err != nil {
		t.Fatal(err)
	}
	if a.approvalReviewer != "user" {
		t.Fatal("manual approval was not selected")
	}
	if err := tt.Click("权限模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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
	tt.ClickAt(ui.Point{X: 120, Y: 600})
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

func TestUntrackedFilesOfferDiscard(t *testing.T) {
	a := New()
	a.git = workspace.Status{Repo: true, Root: t.TempDir(), Untracked: []workspace.Change{{Path: "new.txt", Untracked: true}}}
	if paths := a.discardablePaths(); len(paths) != 1 || paths[0] != "new.txt" {
		t.Fatalf("bulk discard omitted untracked files: %v", paths)
	}
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.gitSectionHead(gitUntracked, len(a.git.Untracked))
			a.gitRow(a.git.Untracked[0], gitUntracked)
		})
	}, 380, 200)
	if _, ok := tt.Find("全部丢弃…"); !ok {
		t.Fatal("untracked section has no bulk discard")
	}
	row, ok := tt.Find("new.txt")
	if !ok {
		t.Fatal("untracked file row missing")
	}
	tt.MoveTo(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	tt.Frame()
	if _, ok := tt.Find("丢弃改动"); !ok {
		t.Fatalf("untracked row has no discard button: row=%+v texts=%v", row, tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	if !tt.HasText("丢弃改动…") {
		t.Fatalf("untracked context menu has no discard: %v", tt.Texts())
	}
}

func TestGitHistoryStaysAtBottomAndCapsHeight(t *testing.T) {
	t.Setenv("MYCODEX_STATE", filepath.Join(t.TempDir(), "state.json"))
	a := New()
	a.cwd = t.TempDir()
	t.Cleanup(flushState)
	a.git = workspace.Status{Repo: true, Root: a.cwd, Branch: "main"}
	for index := 0; index < 80; index++ {
		a.git.Changed = append(a.git.Changed, workspace.Change{Path: fmt.Sprintf("changed-%d.go", index)})
		a.git.Untracked = append(a.git.Untracked, workspace.Change{Path: fmt.Sprintf("new-%d.go", index), Untracked: true})
	}
	for index := 0; index < 20; index++ {
		a.gitLog = append(a.gitLog, workspace.CommitEntry{Short: "abcdef", Subject: fmt.Sprintf("Commit %d", index)})
	}
	if a.gitHistoryOpen {
		t.Fatal("history must default to collapsed")
	}
	for _, height := range []float32{520, 260} {
		tt := ui.NewTester(a.mount(a.gitBody), 360, float32(height))
		footer, ok := tt.Find("最近提交区域")
		if !ok {
			t.Fatal("history footer was pushed out of the panel")
		}
		if footer.Y+footer.H > height+1 || footer.Y+footer.H < height-1 {
			t.Fatalf("collapsed history is not at bottom: footer=%+v height=%v", footer, height)
		}
		if err := tt.Click("最近提交"); err != nil {
			t.Fatal(err)
		}
		footer, ok = tt.Find("最近提交区域")
		if !ok || footer.H > 300 || footer.Y+footer.H > height+1 || footer.Y+footer.H < height-1 {
			t.Fatalf("expanded history exceeds panel or maximum: footer=%+v height=%v", footer, height)
		}
		if err := tt.Click("最近提交"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCommitWithoutPromptHonorsIndex(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	for _, staged := range []bool{false, true} {
		dir := gitRepoWithBranch(t)
		for _, name := range []string{"one", "two"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if staged {
			if err := exec.Command("git", "-C", dir, "add", "one").Run(); err != nil {
				t.Fatal(err)
			}
		}
		a, tt := gitPanelApp(t, dir)
		a.commitDraft = "direct commit"
		a.refresh()
		tt.Frame()
		if err := tt.Click("提交"); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			out, err := exec.Command("git", "-C", dir, "ls-tree", "--name-only", "HEAD").Output()
			if err == nil && len(out) > 0 {
				want := "one\ntwo\n"
				if staged {
					want = "one\n"
				}
				if string(out) != want {
					t.Fatalf("staged=%v got %q", staged, out)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("commit did not finish")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func TestBranchFilterKeepsCaretDuringRefresh(t *testing.T) {
	a, tt := gitPanelApp(t, gitRepoWithBranch(t))
	if err := tt.Click("切换分支"); err != nil {
		t.Fatal(err)
	}
	tt.Type("man")
	tt.Key(0, ui.KeyLeft)
	a.refresh()
	tt.Frame()
	tt.Type("i")
	if a.gitQuick == nil || a.gitQuick.value != "main" || !tt.HasText("main") {
		t.Fatalf("branch filter lost its caret or results: %+v", a.gitQuick)
	}
}

func TestPaneResizeTracksPointer(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(flushState)
	a := New()
	a.collapsed = false
	a.panel = PanelGit
	tt := ui.NewTester(a.view, 1180, 820)
	for _, side := range []bool{true, false} {
		label, x := "收起侧栏", a.sideW
		if !side {
			label, x = "源代码管理", 1180-railWidth-a.panelW
		}
		before, ok := tt.Find(label)
		if !ok {
			t.Fatal(label)
		}
		tt.PressButton(ui.Point{X: x, Y: 200}, 0, 1)
		to := ui.Point{X: x + 30, Y: 200}
		tt.MoveTo(to)
		during, ok := tt.Find(label)
		if !ok || during.X < before.X+29 || during.X > before.X+31 {
			t.Fatalf("%s during drag: %v -> %v", label, before, during)
		}
		tt.ReleaseButton(to, 0)
		after, ok := tt.Find(label)
		if !ok || after.X < during.X-1 || after.X > during.X+1 {
			t.Fatalf("%s on release: %v -> %v", label, during, after)
		}
	}
}
