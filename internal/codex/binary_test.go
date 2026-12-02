package codex

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindBinaryRestoresLoginShellPath(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "codex")
	shell := filepath.Join(dir, "login-shell")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nprintf '\\000%s\\000%s\\000' \"$YAHA_TEST_BIN:/usr/bin:/bin\" \"$YAHA_TEST_BIN/codex\"\n"
	if err := os.WriteFile(shell, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("CODEX_PATH", "")
	t.Setenv("SHELL", shell)
	t.Setenv("YAHA_TEST_BIN", dir)
	path, searchPath, err := findBinary("")
	if err != nil {
		t.Fatal(err)
	}
	if path != binary || searchPath != dir+":/usr/bin:/bin" {
		t.Fatalf("GUI launch resolved %q with PATH %q", path, searchPath)
	}
	explicit := filepath.Join(dir, "pinned-codex")
	if err := os.WriteFile(explicit, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	path, _, err = findBinary(explicit)
	if err != nil || path != explicit {
		t.Fatalf("explicit CLI was not preserved: %q %v", path, err)
	}
}
