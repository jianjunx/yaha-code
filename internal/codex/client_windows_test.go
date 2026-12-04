package codex

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsCodexExecutableDoesNotRequireUnixPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "codex.exe")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := FindBinary(path)
	if err != nil || got != path {
		t.Fatalf("FindBinary(%q) = %q, %v", path, got, err)
	}
}
