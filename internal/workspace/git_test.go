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

func TestReadBranchesNewestFirst(t *testing.T) {
	t.Setenv("GIT_COMMITTER_DATE", "2025-01-01T00:00:00Z")
	dir := gitRepo(t)
	gitRun(t, dir, "switch", "-c", "z-new")
	t.Setenv("GIT_COMMITTER_DATE", "2025-01-02T00:00:00Z")
	gitRun(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com",
		"commit", "--allow-empty", "-m", "second")
	gitRun(t, dir, "branch", "a-old", "main")
	gitRun(t, dir, "update-ref", "refs/remotes/origin/main", "main")
	gitRun(t, dir, "update-ref", "refs/remotes/origin/z-new", "z-new")
	gitRun(t, dir, "switch", "main")

	list, err := ReadBranches(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(list.Local, ",") != "z-new,a-old,main" ||
		strings.Join(list.Remote, ",") != "origin/z-new,origin/main" {
		t.Fatalf("unexpected branch order: local=%v remote=%v", list.Local, list.Remote)
	}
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

// gitIn runs one git command and fails the test if it does not succeed.
func gitIn(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// bareRemote makes an empty bare repository to publish into.
func bareRemote(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, "init", "-q", "--bare", dir)
	return dir
}

// TestPushPublishesToTheRepositorysRemote: a branch that was never pushed
// goes to the remote the repo has, which need not be called origin, and
// remembers it. A hardcoded "origin" here is git's own fatal instead.
func TestPushPublishesToTheRepositorysRemote(t *testing.T) {
	dir := gitRepo(t)
	remote := bareRemote(t)
	gitIn(t, "-C", dir, "remote", "add", "github", remote)

	ctx := context.Background()
	st := ReadStatus(ctx, dir)
	if !st.Repo || st.Upstream != "" {
		t.Fatalf("a fresh repo has no upstream: %+v", st)
	}
	if _, err := Push(ctx, st); err != nil {
		t.Fatalf("Push: %v", err)
	}
	if st = ReadStatus(ctx, dir); st.Upstream != "github/main" {
		t.Fatalf("after publishing the upstream is %q, want github/main", st.Upstream)
	}
}

// TestPushPrefersOriginAmongSeveralRemotes: with more than one remote the
// convention decides, not the order they were added in.
func TestPushPrefersOriginAmongSeveralRemotes(t *testing.T) {
	dir := gitRepo(t)
	gitIn(t, "-C", dir, "remote", "add", "backup", bareRemote(t))
	gitIn(t, "-C", dir, "remote", "add", "origin", bareRemote(t))

	ctx := context.Background()
	if _, err := Push(ctx, ReadStatus(ctx, dir)); err != nil {
		t.Fatalf("Push: %v", err)
	}
	if st := ReadStatus(ctx, dir); st.Upstream != "origin/main" {
		t.Fatalf("the upstream is %q, want origin/main", st.Upstream)
	}
}

// TestPushSaysWhatIsMissing: no remote is a state the panel has to word,
// not a git fatal about a remote named origin that nobody configured.
func TestPushSaysWhatIsMissing(t *testing.T) {
	dir := gitRepo(t)
	ctx := context.Background()
	if _, err := Push(ctx, ReadStatus(ctx, dir)); err == nil {
		t.Fatal("Push into a repo with no remote succeeded")
	} else if !strings.Contains(err.Error(), "远端") || strings.Contains(err.Error(), "origin") {
		t.Fatalf("the message is git's, not ours: %v", err)
	}

	// Several remotes and no origin: name them rather than pick one.
	gitIn(t, "-C", dir, "remote", "add", "work", bareRemote(t))
	gitIn(t, "-C", dir, "remote", "add", "mirror", bareRemote(t))
	if _, err := Push(ctx, ReadStatus(ctx, dir)); err == nil {
		t.Fatal("Push with two remotes and no origin picked one anyway")
	} else if !strings.Contains(err.Error(), "work") || !strings.Contains(err.Error(), "mirror") {
		t.Fatalf("the message does not name the remotes: %v", err)
	}
}

func TestDiscardUntrackedMovesFilesToTrash(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := gitRepo(t)
	ctx := context.Background()
	tracked := writeFiles(t, dir, 1)[0]
	commitAll(t, dir, "base")
	if err := os.WriteFile(filepath.Join(dir, tracked), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	paths := []string{tracked}
	for _, parent := range []string{"a", "b", "c"} {
		path := filepath.Join(parent, "new[1].txt")
		if err := os.MkdirAll(filepath.Join(dir, parent), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(parent), 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	st := ReadStatus(ctx, dir)
	if err := DiscardMany(ctx, st, paths); err != nil {
		t.Fatal(err)
	}
	if fresh := ReadStatus(ctx, dir); fresh.Dirty() {
		t.Fatal("discard left changes in the repository")
	}
	entries, err := os.ReadDir(filepath.Join(home, ".Trash"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected all 3 untracked files in Trash, got %d", len(entries))
	}
	contents := map[string]bool{}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(home, ".Trash", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		contents[string(data)] = true
	}
	for _, want := range []string{"a", "b", "c"} {
		if !contents[want] {
			t.Fatalf("untracked file %q was overwritten", want)
		}
	}
	outside := filepath.Join(filepath.Dir(dir), "outside.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Discard(ctx, st, "../outside.txt"); err == nil {
		t.Fatal("outside path was accepted")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("outside file was removed")
	}
}

func TestDiscardAbortsBeforeChangingFilesWhenTrackingChanges(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := gitRepo(t)
	ctx := context.Background()
	paths := writeFiles(t, dir, 2)
	commitAll(t, dir, "base")
	for _, path := range paths {
		if err := os.WriteFile(filepath.Join(dir, path), []byte("keep my changes"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "rm", "--cached", "--", paths[1])
	confirmed := ReadStatus(ctx, dir)
	if len(confirmed.Untracked) != 1 || confirmed.Untracked[0].Path != paths[1] {
		t.Fatalf("test did not capture an untracked file: %+v", confirmed.Untracked)
	}
	gitRun(t, dir, "add", "--", paths[1])
	if err := DiscardMany(ctx, confirmed, paths); err == nil || !strings.Contains(err.Error(), "跟踪状态已变化") {
		t.Fatalf("expected discard to request confirmation again, got %v", err)
	}
	for _, path := range paths {
		data, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil || string(data) != "keep my changes" {
			t.Fatalf("discard changed %s before confirmation: %q, %v", path, data, err)
		}
	}
	if st := ReadStatus(ctx, dir); len(st.Staged) != 1 || st.Staged[0].Path != paths[1] {
		t.Fatal("discard modified the index before confirmation")
	}
}

func TestFetchUpstreamUpdatesDivergenceWithoutPulling(t *testing.T) {
	remote := gitRepo(t)
	dir := t.TempDir()
	gitRun(t, dir, "clone", "-q", remote, ".")
	writeFiles(t, remote, 1)
	commitAll(t, remote, "upstream")
	ctx := context.Background()
	if err := FetchUpstream(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if st := ReadStatus(ctx, dir); st.Behind != 1 || st.Ahead != 0 || st.Dirty() {
		t.Fatalf("unexpected local status %+v", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "src")); !os.IsNotExist(err) {
		t.Fatal("fetch changed working tree")
	}
}
