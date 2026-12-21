package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadDir(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "b.txt"), "b")
	mustWrite(t, filepath.Join(dir, "a.md"), "a")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("got %d entries", len(entries))
	}
	if !entries[0].Dir || entries[0].Name != "sub" {
		t.Fatalf("folders come first: %+v", entries[0])
	}
	if entries[1].Name != "a.md" {
		t.Fatalf("then files by name: %+v", entries[1])
	}
}

func TestReadDirHidesGitDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, ".gitignore"), "build/")
	entries, err := ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != ".gitignore" || !entries[0].Hidden {
		t.Fatalf("unexpected tree entries: %+v", entries)
	}
}

func TestSearchFindsLines(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "one.go"), "package one\nfunc hello() {}\n")
	mustWrite(t, filepath.Join(dir, "two.md"), "# doc\nfunc hello again\n")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res := Search(ctx, dir, "func hello", SearchOptions{}, 50)
	if res.Err != "" {
		t.Fatalf("search: %s", res.Err)
	}
	if len(res.Hits) != 2 || res.Files != 2 {
		t.Fatalf("hits %d files %d: %+v", len(res.Hits), res.Files, res.Hits)
	}
	if res.Hits[0].Line != 2 {
		t.Fatalf("line number %d", res.Hits[0].Line)
	}
	if !strings.Contains(res.Hits[0].Text, "func hello") {
		t.Fatalf("text %q", res.Hits[0].Text)
	}
}

func TestSearchFilters(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "one.go"), "package one\nHello there\n")
	mustWrite(t, filepath.Join(dir, "two.md"), "hello again\n")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Case-sensitive: only the lower-case line remains.
	res := Search(ctx, dir, "hello", SearchOptions{CaseSensitive: true}, 50)
	if len(res.Hits) != 1 || res.Hits[0].Path != "two.md" {
		t.Fatalf("case: %+v", res.Hits)
	}
	// Include: only Go files.
	res = Search(ctx, dir, "hello", SearchOptions{Include: "*.go"}, 50)
	if len(res.Hits) != 1 || res.Hits[0].Path != "one.go" {
		t.Fatalf("include: %+v", res.Hits)
	}
	// Regex, whole word.
	res = Search(ctx, dir, "hel+o", SearchOptions{Regex: true, WholeWord: true}, 50)
	if len(res.Hits) != 2 {
		t.Fatalf("regex: %+v", res.Hits)
	}
}

func TestGlobFilter(t *testing.T) {
	f := compileFilter([]string{"src/**", "*.go"}, []string{"gen"})
	cases := []struct {
		path string
		want bool
	}{
		{"src/util/io.go", true}, // ** reaches into folders
		{"src/top.go", true},
		{"src/readme.md", true}, // src/** keeps every file under src
		{"main.go", true},       // *.go names a file wherever it sits
		{"main.md", false},
		{"gen/deep/x.go", false}, // gen excludes the folder it names
	}
	for _, c := range cases {
		if got := f.match(c.path); got != c.want {
			t.Errorf("match(%q) = %v, want %v", c.path, got, c.want)
		}
	}
	// "**/" also stands for no folder at all, so a file at the top of the
	// tree is found.
	deep := compileFilter([]string{"**/*.go"}, nil)
	if !deep.match("main.go") || !deep.match("a/b/main.go") {
		t.Errorf("**/*.go: %v %v", deep.match("main.go"), deep.match("a/b/main.go"))
	}
	if deep.match("main.md") {
		t.Error("**/*.go matched a .md file")
	}
}

func TestReplace(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "one.go"), "foo bar foo\n")
	mustWrite(t, filepath.Join(dir, "two.md"), "FOO\n")

	res := Replace(context.Background(), dir, "foo", "baz", SearchOptions{CaseSensitive: true})
	if res.Err != "" || res.Count != 2 || res.Files != 1 {
		t.Fatalf("replace: %+v", res)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "one.go"))
	if string(data) != "baz bar baz\n" {
		t.Fatalf("body %q", data)
	}
	// Regex keeps groups.
	res = Replace(context.Background(), dir, "(b)az", "${1}anana", SearchOptions{Regex: true})
	if res.Err != "" || res.Count != 2 {
		t.Fatalf("regex replace: %+v", res)
	}
	data, _ = os.ReadFile(filepath.Join(dir, "one.go"))
	if string(data) != "banana bar banana\n" {
		t.Fatalf("body %q", data)
	}
	// An include with a folder in it means the same thing to a replace as
	// it did to the search: "src/**" reaches into src/util, and leaves the
	// file beside the folder alone.
	sub := filepath.Join(dir, "src", "util")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(sub, "io.go"), "needle\n")
	mustWrite(t, filepath.Join(dir, "top.md"), "needle\n")
	res = Replace(context.Background(), dir, "needle", "pin", SearchOptions{Include: "src/**"})
	if res.Err != "" || res.Count != 1 || res.Files != 1 {
		t.Fatalf("filtered replace: %+v", res)
	}
	if data, _ := os.ReadFile(filepath.Join(sub, "io.go")); string(data) != "pin\n" {
		t.Fatalf("inside src: %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "top.md")); string(data) != "needle\n" {
		t.Fatalf("outside src: %q", data)
	}
}

func TestStatusOfTempRepo(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "git", "init", "-q")
	run(t, dir, "git", "symbolic-ref", "HEAD", "refs/heads/main")
	mustWrite(t, filepath.Join(dir, "a.txt"), "one\n")
	run(t, dir, "git", "add", "a.txt")
	run(t, dir, "git", "-c", "user.email=t@t", "-c", "user.name=T", "commit", "-qm", "first")
	mustWrite(t, filepath.Join(dir, "a.txt"), "one\ntwo\n")
	mustWrite(t, filepath.Join(dir, "b.txt"), "new\n")
	run(t, dir, "git", "add", "b.txt")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st := ReadStatus(ctx, dir)
	if !st.Repo {
		t.Fatalf("not a repo: %+v", st)
	}
	if st.Branch != "main" {
		t.Fatalf("branch %q", st.Branch)
	}
	if len(st.Staged) != 1 || st.Staged[0].Path != "b.txt" {
		t.Fatalf("staged %+v", st.Staged)
	}
	if len(st.Changed) != 1 || st.Changed[0].Path != "a.txt" || st.Changed[0].Adds != 1 {
		t.Fatalf("changed %+v", st.Changed)
	}
	diff, err := Diff(ctx, st, "a.txt", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "+two") {
		t.Fatalf("diff %q", diff)
	}
	if _, err := Commit(ctx, st, "second"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	commits, err := Log(ctx, dir, 5)
	if err != nil || len(commits) != 2 || commits[0].Subject != "second" {
		t.Fatalf("log: %v %+v", err, commits)
	}
	patch, err := Show(ctx, dir, commits[0].Hash)
	if err != nil || !strings.Contains(patch, "diff --git") {
		t.Fatalf("show: %v %q", err, patch)
	}
	names, err := Branches(ctx, dir)
	if err != nil || len(names) != 1 || names[0] != "main" {
		t.Fatalf("branches: %v %+v", err, names)
	}

	// The two sides of a change: the index against the working tree, then
	// HEAD against the index once it is staged.
	mustWrite(t, filepath.Join(dir, "a.txt"), "one\ntwo\nthree\n")
	old, nw, err := Sides(ctx, st, "a.txt", false, false)
	if err != nil || old != "one\n" || nw != "one\ntwo\nthree\n" {
		t.Fatalf("sides: %v %q %q", err, old, nw)
	}
	run(t, dir, "git", "add", "a.txt")
	if old, nw, err = Sides(ctx, st, "a.txt", true, false); err != nil || old != "one\n" || nw != "one\ntwo\nthree\n" {
		t.Fatalf("staged sides: %v %q %q", err, old, nw)
	}
	if old, nw, err = Sides(ctx, st, "c.txt", false, true); err != nil || old != "" || nw != "" {
		t.Fatalf("untracked sides: %v %q %q", err, old, nw)
	}
	// A new binary file reads as a binary change, not as a page of
	// replacement characters.
	mustWrite(t, filepath.Join(dir, "blob.bin"), "\x89PNG\x00\x01binary")
	untracked, err := Diff(ctx, st, "blob.bin", false, true)
	if err != nil || !strings.Contains(untracked, "Binary files") {
		t.Fatalf("untracked binary: %v %q", err, untracked)
	}
}

func TestPaste(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	for _, d := range []string{src, dst} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(src, "a.txt"), "one\n")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(src, "nested", "b.txt"), "two\n")

	// A copy leaves the original and keeps the folder's shape.
	path, err := Paste(src, dst, false)
	if err != nil || path != filepath.Join(dst, "src") {
		t.Fatalf("copy: %v %q", err, path)
	}
	if mustRead(t, filepath.Join(dst, "src", "nested", "b.txt")) != "two\n" {
		t.Fatal("copy lost a nested file")
	}
	if mustRead(t, filepath.Join(src, "a.txt")) != "one\n" {
		t.Fatal("copy moved the original")
	}
	// Pasting the same name again is refused rather than replacing.
	if _, err := Paste(src, dst, false); err == nil {
		t.Fatal("paste replaced an existing folder")
	}
	// A cut moves it.
	other := filepath.Join(dir, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Paste(src, other, true); err != nil {
		t.Fatalf("cut: %v", err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("cut left the original")
	}
	// A folder cannot be pasted into itself.
	if _, err := Paste(dst, filepath.Join(dst, "src"), false); err == nil {
		t.Fatal("pasted a folder into itself")
	}
}

// TestImportOfWhatIsAlreadyThere: a drop back into the folder the file
// came from copies nothing — Import hands the source back, so the caller
// can tell a no-op from an import and not count it.
func TestImportOfWhatIsAlreadyThere(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "here.md")
	mustWrite(t, src, "stay\n")
	got, err := Import(src, dir)
	if err != nil || got != src {
		t.Fatalf("import of its own folder: %q %v", got, err)
	}
	if mustRead(t, src) != "stay\n" {
		t.Fatal("the no-op touched the file")
	}
	// A folder dropped into itself is a no-op too, not a copy of itself
	// inside itself.
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := Import(sub, sub); err != nil || got != sub {
		t.Fatalf("import of a folder into itself: %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(sub, "sub")); !os.IsNotExist(err) {
		t.Fatal("the folder copied itself inside itself")
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}
