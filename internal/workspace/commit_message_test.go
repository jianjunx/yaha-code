package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadCommitInput(t *testing.T) {
	dir := gitRepo(t)
	read := func() CommitInput {
		t.Helper()
		input, err := ReadCommitInput(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		return input
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ReadCommitInput(t.Context(), dir); err == nil {
		t.Fatal("expected no changes")
	}
	write("welcome.txt", "initial")
	commitAll(t, dir, "seed")
	write("welcome.txt", "staged text")
	gitRun(t, dir, "add", "welcome.txt")
	write("welcome.txt", "working copy")
	write("new.go", "package hello")
	input := read()
	if !input.Staged || !strings.Contains(input.Changes, "+staged text") || strings.Contains(input.Changes, "working copy") || strings.Contains(input.Changes, "new.go") {
		t.Fatal(input)
	}
	gitRun(t, dir, "restore", "--staged", "welcome.txt")
	write(".env.local", "private text")
	write("image.png", "\x00private text")
	input = read()
	if input.Staged || !strings.Contains(input.Changes, "+working copy") || !strings.Contains(input.Changes, "package hello") || !strings.Contains(input.Changes, ".env.local") || strings.Contains(input.Changes, "private text") {
		t.Fatal(input)
	}
	gitRun(t, dir, "add", "-A")
	write("welcome.txt", strings.Repeat("abcde\n", 5000))
	gitRun(t, dir, "add", "welcome.txt")
	if got := read().Changes; strings.Contains(got, "private text") || len(got) > 14<<10 || !strings.Contains(got, "…") {
		t.Fatalf("unsafe or unbounded input (%d bytes)", len(got))
	}
}

func TestCommitFingerprintCoversOmittedChanges(t *testing.T) {
	dir := gitRepo(t)
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func() CommitInput {
		t.Helper()
		input, err := ReadCommitInput(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		return input
	}
	check := func(before CommitInput) {
		t.Helper()
		after := read()
		if before.Changes != after.Changes {
			t.Fatal("fixture should change only content outside the model preview")
		}
		if before == after {
			t.Fatal("missed change outside the preview")
		}
		if after != read() {
			t.Fatal("unstable fingerprint")
		}
	}

	write("image.bin", "a\x00a")
	commitAll(t, dir, "initial")
	write("image.bin", "a\x00b")
	first := read()
	write("image.bin", "a\x00c")
	check(first)

	for i := range 81 {
		write(fmt.Sprintf("new-%03d.go", i), "package sample")
	}
	first = read()
	write("new-080.go", "package update")
	check(first)
	gitRun(t, dir, "add", "-A")
	first = read()
	write("new-080.go", "package staged")
	if first != read() {
		t.Fatal("unstaged edits invalidated a staged-only request")
	}
	gitRun(t, dir, "add", "new-080.go")
	check(first)
}
