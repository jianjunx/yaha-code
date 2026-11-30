package workspace

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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

// writeFiles lays n tracked-to-be files under src/ and returns their paths.
func writeFiles(t *testing.T, dir string, n int) []string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, n)
	for i := 0; i < n; i++ {
		p := filepath.Join("src", fmt.Sprintf("f%03d.go", i))
		if err := os.WriteFile(filepath.Join(dir, p), []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return paths
}

// gitRun runs one git command in dir, failing the test on its error.
func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// commitAll records whatever is in the tree.
func commitAll(t *testing.T, dir, message string) {
	t.Helper()
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", message)
}

// TestStageManyMovesTheBatch: a group of files goes in and comes back out
// with one command per batch, and every path lands on the side asked for.
func TestStageManyMovesTheBatch(t *testing.T) {
	dir := gitRepo(t)
	ctx := context.Background()
	paths := writeFiles(t, dir, 40)
	commitAll(t, dir, "base")
	for _, p := range paths {
		if err := os.WriteFile(filepath.Join(dir, p), []byte("package a\n\nvar _ = 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	st := ReadStatus(ctx, dir)
	if len(st.Changed) != len(paths) {
		t.Fatalf("the tree shows %d changed files, want %d", len(st.Changed), len(paths))
	}
	if err := StageMany(ctx, st, paths, true); err != nil {
		t.Fatalf("StageMany(stage): %v", err)
	}
	if st := ReadStatus(ctx, dir); len(st.Staged) != len(paths) || len(st.Changed) != 0 {
		t.Fatalf("after staging: %d staged, %d changed", len(st.Staged), len(st.Changed))
	}
	if err := StageMany(ctx, st, paths, false); err != nil {
		t.Fatalf("StageMany(unstage): %v", err)
	}
	if st := ReadStatus(ctx, dir); len(st.Staged) != 0 || len(st.Changed) != len(paths) {
		t.Fatalf("after unstaging: %d staged, %d changed", len(st.Staged), len(st.Changed))
	}
}

// TestStageManyNamesThePathItCannotStage: a path Git refuses costs that path
// alone — the rest of the batch still lands, and the error says which one.
func TestStageManyNamesThePathItCannotStage(t *testing.T) {
	dir := gitRepo(t)
	ctx := context.Background()
	paths := writeFiles(t, dir, 3)
	commitAll(t, dir, "base")
	for _, p := range paths {
		if err := os.WriteFile(filepath.Join(dir, p), []byte("package a\n\nvar _ = 2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	st := ReadStatus(ctx, dir)
	err := StageMany(ctx, st, append(append([]string{}, paths...), "src/never-written.go"), true)
	if err == nil {
		t.Fatal("staging a path that is not there reported success")
	}
	if !strings.Contains(err.Error(), "never-written.go") {
		t.Fatalf("the error does not name the path: %v", err)
	}
	if st := ReadStatus(ctx, dir); len(st.Staged) != len(paths) {
		t.Fatalf("the good paths were left behind: %d of %d staged", len(st.Staged), len(paths))
	}
}

// TestDiscardManyRevertsTheBatch: the batch gets back the file HEAD has,
// whether or not the change was staged first.
func TestDiscardManyRevertsTheBatch(t *testing.T) {
	dir := gitRepo(t)
	ctx := context.Background()
	paths := writeFiles(t, dir, 6)
	commitAll(t, dir, "base")
	for _, p := range paths {
		if err := os.WriteFile(filepath.Join(dir, p), []byte("package a\n\nvar _ = 3\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st := ReadStatus(ctx, dir)
	if err := StageMany(ctx, st, paths[:3], true); err != nil {
		t.Fatalf("StageMany: %v", err)
	}

	st = ReadStatus(ctx, dir)
	if err := DiscardMany(ctx, st, paths); err != nil {
		t.Fatalf("DiscardMany: %v", err)
	}
	if st := ReadStatus(ctx, dir); st.Dirty() {
		t.Fatalf("the tree is still dirty: %d staged, %d changed", len(st.Staged), len(st.Changed))
	}
	body, err := os.ReadFile(filepath.Join(dir, paths[0]))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "package a\n" {
		t.Fatalf("the file came back as %q", body)
	}
}

// TestBatchesFitTheCommandLine: splitting never loses a path, never makes an
// empty batch, and never crosses the byte budget one command may carry.
func TestBatchesFitTheCommandLine(t *testing.T) {
	var paths []string
	for i := 0; i < 300; i++ {
		paths = append(paths, strings.Repeat("a", 300)+strconv.Itoa(i))
	}
	batches := batches(paths)
	if len(batches) < 2 {
		t.Fatalf("%d bytes of paths went into %d batch", 300*303, len(batches))
	}
	total := 0
	for _, batch := range batches {
		if len(batch) == 0 {
			t.Fatal("an empty batch")
		}
		size := 0
		for _, p := range batch {
			size += len(p) + 3
		}
		if size > batchBudget {
			t.Fatalf("a batch carries %d bytes, over the %d budget", size, batchBudget)
		}
		total += len(batch)
	}
	if total != len(paths) {
		t.Fatalf("the batches hold %d paths, want %d", total, len(paths))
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
