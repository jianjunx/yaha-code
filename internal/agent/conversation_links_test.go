package agent

import (
	"path/filepath"
	"testing"

	"my-codex/internal/codex"

	"github.com/egoist/mygo/ui"
)

func TestConversationFileLinks(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		target string
		path   string
		line   int
	}{
		{"docs/runner%20config.go#L12-L16", filepath.Join(dir, "docs/runner config.go"), 12},
		{"runner.go:7:2", filepath.Join(dir, "runner.go"), 7},
		{"file:///tmp/runner.go#L4", "/tmp/runner.go", 4},
		{"https://example.com/runner.go", "", 0},
		{"file://remote/tmp/runner.go", "", 0},
	}
	for _, test := range tests {
		path, line := conversationFile(dir, test.target)
		if path != test.path || line != test.line {
			t.Errorf("%q = %q:%d, want %q:%d", test.target, path, line, test.path, test.line)
		}
	}

	a := New()
	a.collapsed = true
	s := a.ensureSession(codex.SessionInfo{ID: "chat", CWD: dir})
	a.current = s
	s.Items = []*codex.Item{{
		ID: "reply", Kind: codex.KindAgentMessage, Complete: true,
		Text: "查看 [Runner 配置](docs/runner%20config.go#L12)。",
	}}
	tt := ui.NewTester(a.chat, 700, 400)
	if err := tt.Click("Runner 配置"); err != nil {
		t.Fatal(err)
	}
	tab := a.activeTab()
	if tab == nil || tab.Kind != TabFile || tab.Path != tests[0].path || tab.Line != 12 {
		t.Fatalf("file link did not open a tab at line 12: %+v", tab)
	}
}
