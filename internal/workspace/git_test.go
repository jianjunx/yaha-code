package workspace

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

// gitRepo makes a temporary repository with one commit on main, or skips
// the test on a machine where git is not installed.
func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	runs := [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com",
			"commit", "-q", "--allow-empty", "-m", "first"},
	}
	for _, args := range runs {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// TestBranchOpsMoveTheHead is the panel's branch card, without the panel:
// a new branch is created and checked out, renamed, and another one is
// removed only once nothing needs it.
func TestBranchOpsMoveTheHead(t *testing.T) {
	dir := gitRepo(t)
	ctx := context.Background()

	if err := CreateBranch(ctx, dir, "feat/one"); err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	if st := ReadStatus(ctx, dir); st.Branch != "feat/one" {
		t.Fatalf("after CreateBranch the branch is %q", st.Branch)
	}

	// A commit of its own, so main stays unmerged and -d refuses to drop
	// it later on.
	cmd := exec.Command("git", "-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com",
		"commit", "-q", "--allow-empty", "-m", "second")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}

	if err := RenameBranch(ctx, dir, "feat/one", "feat/two"); err != nil {
		t.Fatalf("RenameBranch: %v", err)
	}
	names, err := Branches(ctx, dir)
	if err != nil {
		t.Fatalf("Branches: %v", err)
	}
	if len(names) != 2 || names[0] != "feat/two" || names[1] != "main" {
		t.Fatalf("after rename the branches are %v", names)
	}

	// main carries no commit feat/two lacks, so the safe delete takes it.
	if err := DeleteBranch(ctx, dir, "main", false); err != nil {
		t.Fatalf("DeleteBranch: %v", err)
	}
	if names, _ := Branches(ctx, dir); len(names) != 1 || names[0] != "feat/two" {
		t.Fatalf("after delete the branches are %v", names)
	}

	// Merging a branch that is already in the history is a no-op, not an
	// error, which is what the menu's merge leans on.
	if _, err := Merge(ctx, dir, "feat/two"); err != nil {
		t.Fatalf("Merge: %v", err)
	}
}

// TestRemoteBranchesAndCheckout: the picker's remote half reads the
// remote-tracking refs by name, leaves the symbolic HEAD out, and taking
// one brings it down as a local branch that tracks it rather than a
// detached HEAD.
func TestRemoteBranchesAndCheckout(t *testing.T) {
	dir := gitRepo(t)
	ctx := context.Background()
	remote := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "--bare", remote)
	run("-C", dir, "remote", "add", "origin", remote)
	run("-C", dir, "push", "-q", "origin", "main:main", "main:topic")
	run("-C", dir, "fetch", "-q", "origin")
	run("-C", dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")

	refs, err := RemoteBranches(ctx, dir)
	if err != nil {
		t.Fatalf("RemoteBranches: %v", err)
	}
	found := false
	for _, ref := range refs {
		if ref == "origin/HEAD" {
			t.Fatalf("the list kept the symbolic HEAD: %v", refs)
		}
		if ref == "origin/topic" {
			found = true
		}
	}
	if !found {
		t.Fatalf("origin/topic is missing from %v", refs)
	}

	if err := CheckoutRemote(ctx, dir, "origin/topic"); err != nil {
		t.Fatalf("CheckoutRemote: %v", err)
	}
	if st := ReadStatus(ctx, dir); st.Branch != "topic" {
		t.Fatalf("the tree is on %q, want topic", st.Branch)
	}
	out, err := exec.Command("git", "-C", dir, "config", "branch.topic.remote").Output()
	if err != nil || strings.TrimSpace(string(out)) != "origin" {
		t.Fatalf("topic does not track origin: %q %v", strings.TrimSpace(string(out)), err)
	}
}
