package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Change is one file Git reports.
type Change struct {
	Path      string // relative to the repository root
	OrigPath  string // the old name of a rename
	XY        string // the two status letters, as porcelain prints them
	Staged    bool
	Untracked bool
	Conflict  bool
	Adds      int
	Dels      int
	Binary    bool
}

// Letter is the one-character status shown beside a file.
func (c Change) Letter() string {
	switch {
	case c.Conflict:
		return "!"
	case c.Untracked:
		return "U"
	}
	x, y := byte(' '), byte(' ')
	if len(c.XY) == 2 {
		x, y = c.XY[0], c.XY[1]
	}
	if c.Staged {
		if x == ' ' {
			x = y
		}
		return string(rune(x))
	}
	if y != ' ' {
		return string(rune(y))
	}
	return string(rune(x))
}

// Status is what `git status` says about a folder.
type Status struct {
	Repo      bool
	Root      string
	Branch    string
	Upstream  string
	Ahead     int
	Behind    int
	Staged    []Change
	Changed   []Change
	Untracked []Change
	Err       string
}

// Dirty reports whether there is anything to commit.
func (s Status) Dirty() bool {
	return len(s.Staged) > 0 || len(s.Changed) > 0 || len(s.Untracked) > 0
}

// ReadStatus asks Git about dir. A folder outside any repository comes back
// with Repo false and no error.
func ReadStatus(ctx context.Context, dir string) Status {
	st := Status{Root: dir}
	if dir == "" {
		st.Err = "没有工作目录"
		return st
	}
	root, err := gitOutput(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return st
	}
	st.Repo = true
	st.Root = strings.TrimSpace(root)

	out, err := gitOutput(ctx, st.Root, "status", "--porcelain=v1", "-z", "--branch", "--untracked-files=all")
	if err != nil {
		st.Err = err.Error()
		return st
	}
	tokens := strings.Split(out, "\x00")
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "" {
			continue
		}
		if strings.HasPrefix(tok, "## ") {
			st.Branch, st.Upstream, st.Ahead, st.Behind = parseBranch(tok[3:])
			continue
		}
		if len(tok) < 4 {
			continue
		}
		xy := tok[:2]
		path := tok[3:]
		ch := Change{Path: path, XY: xy}
		if xy[0] == 'R' || xy[0] == 'C' {
			if i+1 < len(tokens) {
				ch.OrigPath = tokens[i+1]
				i++
			}
		}
		switch {
		case xy == "??":
			ch.Untracked = true
			st.Untracked = append(st.Untracked, ch)
			continue
		case xy[0] == 'U' || xy[1] == 'U' || xy == "AA" || xy == "DD":
			ch.Conflict = true
			st.Changed = append(st.Changed, ch)
			continue
		}
		if xy[0] != ' ' {
			ch.Staged = true
			st.Staged = append(st.Staged, ch)
		}
		if xy[1] != ' ' {
			c := ch
			c.Staged = false
			st.Changed = append(st.Changed, c)
		}
	}
	applyCounts(st.Staged, numstat(ctx, st.Root, true))
	applyCounts(st.Changed, numstat(ctx, st.Root, false))
	return st
}

func applyCounts(changes []Change, counts map[string][3]int) {
	for i := range changes {
		if c, ok := counts[changes[i].Path]; ok {
			changes[i].Adds, changes[i].Dels = c[0], c[1]
			changes[i].Binary = c[2] == 1
		}
	}
}

// numstat reads the added and removed line counts of a diff.
func numstat(ctx context.Context, root string, cached bool) map[string][3]int {
	args := []string{"diff", "--numstat", "--no-color"}
	if cached {
		args = append(args, "--cached")
	}
	out, err := gitOutput(ctx, root, args...)
	if err != nil {
		return nil
	}
	counts := map[string][3]int{}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		path := parts[2]
		if i := strings.LastIndex(path, " => "); i >= 0 {
			path = path[i+4:]
		}
		adds, errA := strconv.Atoi(parts[0])
		dels, errD := strconv.Atoi(parts[1])
		binary := 0
		if errA != nil || errD != nil {
			binary = 1
			adds, dels = 0, 0
		}
		counts[path] = [3]int{adds, dels, binary}
	}
	return counts
}

func parseBranch(s string) (branch, upstream string, ahead, behind int) {
	rest := s
	if i := strings.Index(rest, " ["); i >= 0 {
		info := rest[i+2:]
		rest = rest[:i]
		info = strings.TrimSuffix(info, "]")
		for _, part := range strings.Split(info, ",") {
			part = strings.TrimSpace(part)
			switch {
			case strings.HasPrefix(part, "ahead "):
				ahead, _ = strconv.Atoi(strings.TrimPrefix(part, "ahead "))
			case strings.HasPrefix(part, "behind "):
				behind, _ = strconv.Atoi(strings.TrimPrefix(part, "behind "))
			}
		}
	}
	if i := strings.Index(rest, "..."); i >= 0 {
		upstream = rest[i+3:]
		rest = rest[:i]
	}
	rest = strings.TrimPrefix(rest, "No commits yet on ")
	if rest == "HEAD (no branch)" {
		return "HEAD", upstream, ahead, behind
	}
	return rest, upstream, ahead, behind
}

// Diff is the patch of one file: the staged one, or the working copy.
func Diff(ctx context.Context, st Status, path string, staged, untracked bool) (string, error) {
	if untracked {
		return untrackedDiff(st.Root, path)
	}
	args := []string{"diff", "--no-color", "--no-ext-diff", "--", path}
	if staged {
		args = []string{"diff", "--no-color", "--no-ext-diff", "--cached", "--", path}
	}
	return gitOutput(ctx, st.Root, args...)
}

// SidesMax is the largest text Sides reads; a bigger file falls back to
// its patch.
const SidesMax = 2 << 20

// Sides is the old and the new text of a changed file, for a diff view
// that shows the file itself rather than its patch: the index against the
// working tree, or HEAD against the index when staged. A side is empty for
// a file added or deleted.
func Sides(ctx context.Context, st Status, path string, staged, untracked bool) (string, string, error) {
	if untracked {
		data, err := readSide(st.Root, path)
		return "", data, err
	}
	var old, nw string
	var err error
	if staged {
		if old, err = showBlob(ctx, st.Root, "HEAD:"+path); err != nil {
			return "", "", err
		}
		if nw, err = showBlob(ctx, st.Root, ":"+path); err != nil {
			return "", "", err
		}
	} else {
		if old, err = showBlob(ctx, st.Root, ":"+path); err != nil {
			return "", "", err
		}
		if nw, err = readSide(st.Root, path); err != nil && !os.IsNotExist(err) {
			return "", "", err
		}
	}
	if isBinary([]byte(old)) || isBinary([]byte(nw)) {
		// The patch says it better than a page of replacement characters.
		return "", "", fmt.Errorf("%s 是二进制文件", path)
	}
	return old, nw, nil
}

// showBlob is one side of a change as Git has it. Its size is read first,
// so a huge file is refused before it is pulled into memory; a missing
// revision is an empty side, which is how an added or deleted file reads.
func showBlob(ctx context.Context, root, rev string) (string, error) {
	size, err := gitOutput(ctx, root, "cat-file", "-s", rev)
	if err != nil {
		return "", nil
	}
	n, convErr := strconv.Atoi(strings.TrimSpace(size))
	if convErr != nil {
		return "", nil
	}
	if n > SidesMax {
		return "", fmt.Errorf("%s 太大，无法整篇对比", rev)
	}
	return gitOutput(ctx, root, "cat-file", "-p", rev)
}

// readSide reads a file of the working tree, empty when it is gone.
func readSide(root, path string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	if len(data) > SidesMax {
		return "", fmt.Errorf("%s 太大，无法整篇对比", path)
	}
	return string(data), nil
}

func untrackedDiff(root, path string) (string, error) {
	full := filepath.Join(root, path)
	info, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s 是一个目录", path)
	}
	if info.Size() > 512*1024 {
		return "", fmt.Errorf("%s 太大，无法预览", path)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	if isBinary(data) {
		// The same line Git prints, so the viewer says "binary" instead of
		// laying out a page of mojibake.
		return "diff --git a/" + path + " b/" + path + "\nnew file mode 100644\n" +
			"Binary files /dev/null and b/" + path + " differ\n", nil
	}
	var b strings.Builder
	b.WriteString("--- /dev/null\n+++ b/" + path + "\n")
	lines := strings.Split(string(data), "\n")
	if len(lines) > 800 {
		lines = lines[:800]
	}
	for _, line := range lines {
		b.WriteString("+" + line + "\n")
	}
	return b.String(), nil
}

// Stage adds a file to the index, or takes it back out.
func Stage(ctx context.Context, st Status, path string, stage bool) error {
	return stagePaths(ctx, st, []string{path}, stage)
}

// stagePaths is one `git` for whatever paths fit on its command line: `git
// add` takes many pathspecs, so a group of files costs one process, not one
// each.
func stagePaths(ctx context.Context, st Status, paths []string, stage bool) error {
	if len(paths) == 0 {
		return nil
	}
	if stage {
		_, err := gitOutput(ctx, st.Root, append([]string{"add", "--"}, paths...)...)
		return err
	}
	// restore is the modern spelling; reset -q is the one every Git since
	// forever has, for the case where the paths are not in the index.
	if _, err := gitOutput(ctx, st.Root, append([]string{"restore", "--staged", "--"}, paths...)...); err == nil {
		return nil
	}
	_, err := gitOutput(ctx, st.Root, append([]string{"reset", "-q", "HEAD", "--"}, paths...)...)
	return err
}

// Discard throws away a file's uncommitted changes, staged or not.
func Discard(ctx context.Context, st Status, path string) error {
	return DiscardMany(ctx, st, []string{path})
}

// discardPaths empties the index of these paths and then restores them from
// it: two commands for the batch instead of two per file.
func discardPaths(ctx context.Context, st Status, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	// The index first: a staged change is the one HEAD still disagrees
	// with, and restoring the worktree before it would resurrect the file
	// only to overwrite it again.
	if _, err := gitOutput(ctx, st.Root, append([]string{"--literal-pathspecs", "restore", "--staged", "--"}, paths...)...); err != nil {
		_, _ = gitOutput(ctx, st.Root, append([]string{"--literal-pathspecs", "reset", "-q", "HEAD", "--"}, paths...)...)
	}
	if _, err := gitOutput(ctx, st.Root, append([]string{"--literal-pathspecs", "restore", "--worktree", "--"}, paths...)...); err != nil {
		if _, err2 := gitOutput(ctx, st.Root, append([]string{"--literal-pathspecs", "checkout", "--"}, paths...)...); err2 != nil {
			return err2
		}
	}
	return nil
}

// Init makes a folder a repository.
func Init(ctx context.Context, root string) error {
	_, err := gitOutput(ctx, root, "init")
	return err
}

// Commit records the index with message and returns Git's reply.
func Commit(ctx context.Context, st Status, message string) (string, error) {
	return gitOutput(ctx, st.Root, "commit", "-m", message)
}

// gitOutput runs one git command in dir and returns its combined output.
func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	full := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_PAGER=cat")
	out, err := cmd.CombinedOutput()
	text := string(out)
	if err != nil {
		if text != "" {
			return text, fmt.Errorf("%s", strings.TrimSpace(text))
		}
		return text, err
	}
	return text, nil
}

// CommitEntry is one entry of the history.
type CommitEntry struct {
	Hash    string
	Short   string
	Subject string
	Author  string
	When    time.Time
}

// Log reads the branch's recent history, newest first.
func Log(ctx context.Context, root string, n int) ([]CommitEntry, error) {
	if n <= 0 {
		n = 20
	}
	out, err := gitOutput(ctx, root, "log", "-n", strconv.Itoa(n),
		"--date=iso-strict", "--pretty=format:%h%x1f%H%x1f%an%x1f%cI%x1f%s")
	if err != nil {
		return nil, err
	}
	var commits []CommitEntry
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.SplitN(line, "\x1f", 5)
		if len(f) < 5 {
			continue
		}
		when, _ := time.Parse(time.RFC3339, f[3])
		commits = append(commits, CommitEntry{
			Short: f[0], Hash: f[1], Author: f[2], When: when, Subject: f[4],
		})
	}
	return commits, nil
}

// Show is the patch of one commit, without Git's own commit header.
func Show(ctx context.Context, root, hash string) (string, error) {
	return gitOutput(ctx, root, "show", "--no-color", "--no-ext-diff",
		"--pretty=format:", "--patch", hash)
}

// BranchList holds names and their tip commits from the same ref scan.
type BranchList struct {
	Local, Remote []string
	Tips          map[string]CommitEntry
}

func ReadBranches(ctx context.Context, root string) (BranchList, error) {
	const format = "--format=%(refname)%00%(refname:short)%00%(objectname:short)%00%(objectname)%00%(authorname)%00%(committerdate:unix)%00%(subject)"
	// Git uses the last sort key first. Break timestamp ties by ref name.
	out, err := gitOutput(ctx, root, "for-each-ref", "--sort=refname", "--sort=-committerdate",
		format, "refs/heads", "refs/remotes")
	if err != nil {
		return BranchList{}, err
	}
	list := BranchList{Tips: make(map[string]CommitEntry)}
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\x00", 7)
		if len(f) != 7 {
			continue
		}
		name := f[1]
		if strings.HasPrefix(f[0], "refs/remotes/") {
			if strings.HasSuffix(name, "/HEAD") {
				continue
			}
			list.Remote = append(list.Remote, name)
		} else {
			list.Local = append(list.Local, name)
		}
		tip := CommitEntry{Short: f[2], Hash: f[3], Author: f[4], Subject: f[6]}
		if sec, err := strconv.ParseInt(f[5], 10, 64); err == nil {
			tip.When = time.Unix(sec, 0)
		}
		list.Tips[name] = tip
	}
	return list, nil
}

func Branches(ctx context.Context, root string) ([]string, error) {
	list, err := ReadBranches(ctx, root)
	return list.Local, err
}

func RemoteBranches(ctx context.Context, root string) ([]string, error) {
	list, err := ReadBranches(ctx, root)
	return list.Remote, err
}

// CheckoutRemote brings a remote branch into the working tree as a local
// branch that tracks it, which is what picking "origin/x" means: the work
// on x, not a detached HEAD. A local branch of that name already exists
// when --track refuses, so the plain switch — which lands on it — is the
// answer then.
func CheckoutRemote(ctx context.Context, root, ref string) error {
	local := ref
	if i := strings.Index(ref, "/"); i >= 0 {
		local = ref[i+1:]
	}
	if _, err := gitOutput(ctx, root, "switch", "--track", ref); err == nil {
		return nil
	}
	// No remote of that name is configured, so there is nothing to track:
	// start the local branch at the ref's commit instead.
	if _, err := gitOutput(ctx, root, "switch", "-c", local, ref); err == nil {
		return nil
	}
	// A local branch of that name is already here: it is where the choice
	// leads, tracking or not.
	_, err := gitOutput(ctx, root, "switch", local)
	return err
}

// Checkout switches the working tree to another branch.
func Checkout(ctx context.Context, root, branch string) error {
	if _, err := gitOutput(ctx, root, "switch", branch); err == nil {
		return nil
	}
	_, err := gitOutput(ctx, root, "checkout", branch)
	return err
}

// Pull brings the upstream's commits into the current branch the way the
// user's Git is configured to: a merge or a rebase, never a guess of ours.
func Pull(ctx context.Context, root string) (string, error) {
	return gitOutput(ctx, root, "pull")
}

// Remotes lists the repository's configured remote names, in Git's order.
func Remotes(ctx context.Context, root string) ([]string, error) {
	out, err := gitOutput(ctx, root, "remote")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			names = append(names, s)
		}
	}
	return names, nil
}

// Push sends the branch's commits away. A branch that has never been pushed
// goes to the repository's remote and remembers it, as an editor's "publish"
// does. That remote is origin only when origin is one of the names the repo
// actually has: pushing to a remote that is not there puts git's own
// "fatal: 'origin' does not appear to be a git repository" in the panel.
func Push(ctx context.Context, st Status) (string, error) {
	if st.Upstream != "" {
		return gitOutput(ctx, st.Root, "push")
	}
	remote, err := publishRemote(ctx, st.Root)
	if err != nil {
		return "", err
	}
	return gitOutput(ctx, st.Root, "push", "-u", remote, st.Branch)
}

// publishRemote is where a never-pushed branch goes: origin when the repo
// has one, the only remote when there is exactly one, and otherwise nothing —
// with several remotes and no origin there is no honest default to pick.
func publishRemote(ctx context.Context, root string) (string, error) {
	names, err := Remotes(ctx, root)
	if err != nil {
		return "", err
	}
	switch len(names) {
	case 0:
		return "", fmt.Errorf("这个仓库没有配置远端，先 git remote add 一个")
	case 1:
		return names[0], nil
	}
	for _, name := range names {
		if name == "origin" {
			return name, nil
		}
	}
	return "", fmt.Errorf("仓库有 %d 个远端（%s），没有 origin，不知道推哪一个",
		len(names), strings.Join(names, "、"))
}

// Sync pulls and then pushes, stopping after a failed pull so a rejection
// never leaves the remote with half of what the button promised.
func Sync(ctx context.Context, st Status) (string, error) {
	out, err := Pull(ctx, st.Root)
	if err != nil {
		return out, err
	}
	more, err := Push(ctx, st)
	return out + more, err
}

// Fetch reads the remote's branches and tags without touching the
// working tree, so the branch row's counts become true.
func Fetch(ctx context.Context, root string) (string, error) {
	return gitOutput(ctx, root, "fetch", "--all", "--prune")
}

// FetchUpstream follows Git's current branch configuration. Background
// checks must not prompt for credentials or overwrite a manual FETCH_HEAD.
func FetchUpstream(ctx context.Context, root string) error {
	cmd := exec.CommandContext(ctx, "git", "-C", root, "-c", "credential.interactive=false",
		"fetch", "--quiet", "--no-write-fetch-head", "--no-recurse-submodules", "--no-auto-maintenance")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never")
	return cmd.Run()
}

// CreateBranch starts a branch at HEAD and switches to it, which is what
// "new branch" means in an editor: the work you do next belongs to it.
func CreateBranch(ctx context.Context, root, name string) error {
	if _, err := gitOutput(ctx, root, "switch", "-c", name); err == nil {
		return nil
	}
	_, err := gitOutput(ctx, root, "checkout", "-b", name)
	return err
}

// RenameBranch renames a local branch without switching to it.
func RenameBranch(ctx context.Context, root, from, to string) error {
	_, err := gitOutput(ctx, root, "branch", "-m", from, to)
	return err
}

// DeleteBranch removes a local branch. force also removes one whose
// commits are on no other branch, which plain -d refuses.
func DeleteBranch(ctx context.Context, root, name string, force bool) error {
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, err := gitOutput(ctx, root, "branch", flag, name)
	return err
}

// Merge brings another branch into the current one.
func Merge(ctx context.Context, root, branch string) (string, error) {
	return gitOutput(ctx, root, "merge", "--no-edit", branch)
}

// StageAll puts every change in the working tree into the index in one
// pass — new files, edits, and deletions alike — which is what an
// editor's "stage all" does, without a command per file.
func StageAll(ctx context.Context, st Status) error {
	_, err := gitOutput(ctx, st.Root, "add", "-A")
	return err
}

// StageMany adds or removes several paths. They go in batches, as many
// pathspecs as one command line holds, rather than one `git` per file: a
// group of three hundred took twenty-six seconds to unstage that way, and
// did not finish inside the panel's timeout at all. A batch Git refuses
// falls back to one call per path, so an odd pathspec names itself in the
// error instead of failing the whole run.
func StageMany(ctx context.Context, st Status, paths []string, stage bool) error {
	return eachBatch(ctx, paths, func(ctx context.Context, batch []string) error {
		return stagePaths(ctx, st, batch, stage)
	})
}

// DiscardMany restores tracked changes and moves untracked files to the Trash.
func DiscardMany(ctx context.Context, st Status, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	for _, path := range paths {
		if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
			return fmt.Errorf("无法丢弃项目外的路径：%s", path)
		}
	}
	expectedUntracked := make(map[string]bool, len(st.Untracked))
	for _, change := range st.Untracked {
		expectedUntracked[change.Path] = true
	}
	var tracked, untracked []string
	// Validate the entire selection before applying either kind of discard.
	for _, batch := range batches(paths) {
		output, err := gitOutput(ctx, st.Root, append([]string{"--literal-pathspecs", "ls-files", "--others", "-z", "--"}, batch...)...)
		if err != nil {
			return err
		}
		current := make(map[string]bool)
		for _, path := range strings.Split(output, "\x00") {
			if path != "" {
				current[path] = true
			}
		}
		for _, path := range batch {
			if current[path] != expectedUntracked[path] {
				return fmt.Errorf("文件跟踪状态已变化，请重新确认后再丢弃：%s", path)
			}
			if current[path] {
				untracked = append(untracked, path)
			} else {
				tracked = append(tracked, path)
			}
		}
	}
	result := eachBatch(ctx, tracked, func(ctx context.Context, batch []string) error { return discardPaths(ctx, st, batch) })
	root, err := filepath.EvalSymlinks(st.Root)
	if err != nil {
		return errors.Join(result, err)
	}
	for _, path := range untracked {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		target := filepath.Join(st.Root, path)
		parent, err := filepath.EvalSymlinks(filepath.Dir(target))
		if err == nil {
			var relative string
			relative, err = filepath.Rel(root, parent)
			if err == nil && relative != "." && !filepath.IsLocal(relative) {
				err = fmt.Errorf("文件目录已移到项目之外：%s", path)
			}
		}
		if err == nil {
			err = Trash(target)
		}
		if err != nil {
			result = errors.Join(result, fmt.Errorf("%s: %w", path, err))
		}
	}
	return result
}

// eachBatch runs op over the paths in command-line-sized batches, and — when
// a batch fails as a whole — once more per path, so one bad name costs that
// name alone. The first error is returned; the rest of the work is done.
func eachBatch(ctx context.Context, paths []string, op func(context.Context, []string) error) error {
	if len(paths) == 0 {
		return nil
	}
	var first error
	for _, batch := range batches(paths) {
		if err := op(ctx, batch); err == nil {
			continue
		}
		for _, p := range batch {
			if err := op(ctx, []string{p}); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

// batchBudget is how many bytes of paths one `git` command may carry. A
// Windows command line stops at 32767 characters and a path can be a few
// hundred bytes, so the budget is counted in bytes and stays well under it.
const batchBudget = 24 << 10

// batches splits paths into commands that fit the budget, never splitting a
// path and never returning an empty batch.
func batches(paths []string) [][]string {
	var out [][]string
	var cur []string
	size := 0
	for _, p := range paths {
		n := len(p) + 3 // a quote either side and the separating space
		if len(cur) > 0 && size+n > batchBudget {
			out = append(out, cur)
			cur, size = nil, 0
		}
		cur = append(cur, p)
		size += n
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}
