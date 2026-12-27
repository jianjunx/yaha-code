package agent

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"my-codex/internal/codex"
)

func TestCommandHeading(t *testing.T) {
	for _, tc := range []struct {
		cmd, action, target string
		more                int
	}{
		{`/bin/zsh -lc "sed -n '135,184p' internal/agent/state.go; rg 'func .*' internal/agent"`, "读取", "state.go", 1},
		{`/bin/bash -c 'git diff --stat; git diff --check; go test ./...'`, "", "git diff --stat", 2},
		{`sed -i '' 's/a;b/c/' 'dir/my file.go'`, "编辑", "my file.go", 0},
		{`rg -n 'foo;bar|baz' internal/agent | head -20`, "搜索", "foo;bar|baz", 1},
		{"python3 - <<'PY'\nprint('a;b')\nPY\ngo test ./...", "运行", "Python 脚本", 1},
		{"cat >> internal/agent/prediction_test.go <<'EOF'\nhello; world\nEOF", "追加到", "prediction_test.go", 0},
		{`/bin/sh -c 'echo "未结束'`, "", `echo "未结束`, 0},
		{"custom --option", "", "custom --option", 0},
		{`git status; rg "hello" | head -5 && go test ./...`, "", "git status", 3},
		{`rg -g '*.go' -C 5 'hello;world' .`, "搜索", "hello;world", 0},
		{`head -10 app.go > preview.txt`, "", "head -10 app.go > preview.txt", 0},
	} {
		h := describeCommand(&codex.Item{Command: tc.cmd})
		if h.action != tc.action || h.target != tc.target || h.more != tc.more {
			t.Errorf("%q: %+v", tc.cmd, h)
		}
	}
	it := codex.ParseItem([]byte(`{"type":"commandExecution","command":"custom","commandActions":[{"type":"read","name":"设置.go"},{"type":"search","query":"x"}]}`))
	if h := describeCommand(it); h.action != "读取" || h.target != "设置.go" || h.more != 1 {
		t.Fatal(h)
	}
	text := describeCommand(&codex.Item{Command: "unknown " + strings.Repeat("中文", 50)}).target
	if !utf8.ValidString(text) || !strings.HasSuffix(text, "…") || utf8.RuneCountInString(text) > 48 {
		t.Fatal(text)
	}
}

func TestCommandDetails(t *testing.T) {
	a := New()
	a.collapsed = true
	s := a.ensureSession(codex.SessionInfo{ID: "commands"})
	a.current = s
	commands := []string{
		"python3 - <<'PY'\nfrom pathlib import Path\nprint(Path('internal/agent').exists())\nPY\ngo test ./internal/agent",
		"sed -i '' 's/old/new/' internal/deepseek/live_test.go",
		"git diff --stat; sed -n '36,114p' internal/agent/prediction.go; git diff --check",
		"sed -n '135,184p' internal/agent/state.go; rg 'func .*' internal/agent",
		"rg -n 'predictNext|predictionUpdated' internal/agent",
		"head -69 internal/agent/agent_settings_test.go; sed -n '90,124p' internal/agent/agent_settings_test.go",
		"git status --short; git diff --check; go test ./...",
		"cat >> internal/agent/prediction_test.go <<'EOF'\n// Regression test\nEOF",
	}
	for i, cmd := range commands {
		s.Items = append(s.Items, &codex.Item{Kind: codex.KindCommand, ID: fmt.Sprint(i), TurnID: "one", Status: "completed", Command: `/bin/zsh -lc "` + cmd + `"`, Complete: true})
	}
	failed := s.Items[1]
	failed.Status, failed.Output, failed.Duration = "failed", "sed: internal/deepseek/live_test.go: No such file or directory\n", 92*time.Millisecond
	code := 1
	failed.ExitCode = &code
	s.finishTurn("one", "completed", time.Minute)
	s.thinking["turn:one"] = true
	tt := ui.NewTesterWith(a.mount(a.chat), 700, 700, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	frame := func(name string) {
		tt.Frame()
		tt.Advance(time.Second)
		if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
			writeActivityShot(t, tt, dir, name+".png")
		}
	}
	frame("command-summary")
	if !tt.HasText("state.go") || !tt.HasText("+2") || tt.HasText(failed.Command) {
		t.Fatal(tt.Texts())
	}
	toggle := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	toggle("编辑 live_test.go")
	frame("command-details")
	if !tt.HasText(failed.Command) || !tt.HasText("退出码 1") || !tt.HasText(strings.TrimSpace(failed.Output)) {
		t.Fatal(tt.Texts())
	}
	toggle("复制命令")
	if tt.Clipboard() != failed.Command {
		t.Fatal(tt.Clipboard())
	}
	toggle("编辑 live_test.go")
	toggle("运行 Python 脚本")
	if !tt.HasText(s.Items[0].Command) || tt.HasText("输出") || tt.HasText(failed.Command) {
		t.Fatal(tt.Texts())
	}
	toggle("运行 Python 脚本")
	if tt.HasText(s.Items[0].Command) {
		t.Fatal("command left open")
	}
	tt.Resize(360, 700)
	failed.Command = "sed -i '' 's/a/b/' internal/agent/a_very_long_test_file_name_for_small_windows.go; go test ./...; git diff; git status"
	a.live.transcript.refresh()
	frame("command-narrow")
	if count, ok := tt.Find("+3"); !ok || count.W < 10 {
		t.Fatalf("clipped command count: %+v", count)
	}
	warning, ok := tt.Find("失败")
	if !ok || warning.W < 9 || warning.X+warning.W > 345 {
		t.Fatalf("clipped failure icon: %+v", warning)
	}
	toggle("编辑 a_very_long_test_file_name_for_small_windows.go")
	frame("command-narrow-open")
	if !tt.HasText(failed.Command) {
		t.Fatal(tt.Texts())
	}
}
