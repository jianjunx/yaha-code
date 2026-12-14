package codex

import (
	"strings"
	"testing"
)

func TestDisplayNameUTF8Boundary(t *testing.T) {
	prefix := strings.Repeat("a", 59)
	for suffix, tail := range map[string]string{"中": "…", "🙂": "…", "ab": "a…", "a": "a"} {
		got := (SessionInfo{Preview: prefix + suffix}).DisplayName()
		want := prefix + tail
		if got != want {
			t.Errorf("suffix %q: got %q, want %q", suffix, got, want)
		}
	}
}
