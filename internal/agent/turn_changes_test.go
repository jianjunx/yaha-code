package agent

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"my-codex/internal/codex"
)

func TestTurnChangesFollowReplyAndHover(t *testing.T) {
	a := New()
	a.collapsed = true
	a.panel = PanelNone
	s := a.ensureSession(codex.SessionInfo{ID: "files", CWD: "/project"})
	a.current = s
	s.Items = []*codex.Item{
		{ID: "user", TurnID: "one", Kind: codex.KindUserMessage, Text: "更新文件"},
		{ID: "edit", TurnID: "one", Kind: codex.KindFileChange, Status: "completed", Changes: []codex.Change{
			{Path: "flavors.css", Kind: "add", Diff: "body {}\n"},
			{Path: "src/ChurnSchedule.tsx", Kind: "update", Diff: "@@\n const slots = coldSlots(week);\n-const windows = slots;\n+const windows = slots.filter(\n+  s => s.temp <= -12,\n+);\n"},
			{Path: "menu.ts", Kind: "delete", Diff: "old\n"}, {Path: "four.go", Kind: "add", Diff: "four\n"}, {Path: "five.go", Kind: "add", Diff: "five\n"},
		}},
		{ID: "answer", TurnID: "one", Kind: codex.KindAgentMessage, Phase: "final_answer", Text: "文件已更新。"},
	}
	s.finishTurn("one", "completed", time.Second)
	rows := chatGroups(s)
	if len(rows) != 3 || rows[1].key != "answer" || len(rows[2].files) != 5 || rows[2].files[0].added != 1 {
		t.Fatalf("turn rows: %+v", rows)
	}
	tt := ui.NewTester(a.mount(a.chat), 620, 520)
	tt.Frame()
	reply, _ := tt.Find("文件已更新。")
	chip, ok := tt.Find("src/ChurnSchedule.tsx")
	if !ok || chip.Y < reply.Y+reply.H || tt.HasText("four.go") {
		t.Fatalf("footer position: %+v %+v %v", reply, chip, tt.Texts())
	}
	tt.MoveTo(ui.Point{X: chip.X + chip.W/2, Y: chip.Y + chip.H/2})
	tt.Advance(time.Second)
	if !tt.HasText("const windows = slots;") || !tt.HasText(");") {
		t.Fatalf("diff missing on hover: %v", tt.Texts())
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "turn-change-hover.png")
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()
	if tt.HasText(");") {
		t.Fatal("hover panel stayed after leaving")
	}
	if err := tt.Click("+2 更多"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("five.go") {
		t.Fatal("extra files not expanded")
	}
	if err := tt.Click("src/ChurnSchedule.tsx"); err != nil {
		t.Fatal(err)
	}
	if tab := a.activeTab(); tab == nil || tab.Kind != TabTurnDiff || len(tab.Diffs) != 1 || len(tab.Files[0].Hunks[0].Lines) != 5 || tab.Path != "/project/src/ChurnSchedule.tsx" {
		t.Fatalf("file chip did not open its session-relative path: %+v", tab)
	}
	if err := tt.Click("收起"); err != nil {
		t.Fatal(err)
	}
	tt.Resize(1000, 520)
	tt.Frame()
	if !tt.HasText("five.go") || tt.HasText("收起") {
		t.Fatalf("wide row did not show all files: %v", tt.Texts())
	}
	first, _ := tt.Find("flavors.css")
	last, _ := tt.Find("five.go")
	if last.Y != first.Y {
		t.Fatal("collapsed files wrapped to another line")
	}
	tt.Resize(360, 520)
	tt.Frame()
	first, _ = tt.Find("flavors.css")
	more, ok := tt.Find("+4 更多")
	if !ok || more.Y != first.Y || tt.HasText("ChurnSchedule.tsx") {
		t.Fatalf("narrow row did not reserve room for overflow: %v", tt.Texts())
	}
}

func TestCumulativeTurnDiffReplacesEarlierEdits(t *testing.T) {
	s := &Session{}
	s.setTurnDiff("one", "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new\n")
	s.setTurnDiff("one", "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n-old\n+new\n+++count\n")
	s.finishTurn("one", "completed", time.Second)
	f := s.finishedTurns["one"].files
	if len(f) != 1 || f[0].added != 2 || f[0].removed != 1 {
		t.Fatalf("net diff: %+v", f)
	}
	s.setTurnDiff("one", "")
	if len(s.finishedTurns["one"].files) != 0 {
		t.Fatal("reverted files remained in footer")
	}
}

func TestHistoryChangeKindsAndFailedEdits(t *testing.T) {
	turn, err := codex.ParseTurn([]byte(`{"id":"one","status":"completed","items":[
		{"id":"created","type":"fileChange","status":"completed","changes":[{"path":"src/a.go","kind":{"type":"add"},"diff":"one\ntwo\n"}]},
		{"id":"failed","type":"fileChange","status":"failed","changes":[{"path":"src/b.go","kind":{"type":"delete"},"diff":"old\n"}]},
		{"id":"answer","type":"agentMessage","phase":"final_answer","text":"Done"}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{Items: turn.Items}
	s.finishTurn(turn.ID, turn.Status, turn.Duration)
	rows := chatGroups(s)
	if len(rows) != 3 || !rows[0].fold || len(rows[0].items) != 1 || rows[0].items[0].ID != "failed" ||
		len(rows[2].files) != 1 || rows[2].files[0].added != 2 || rows[2].files[0].path != "src/a.go" {
		t.Fatalf("restored rows: %+v", rows)
	}
}

func TestRestoredTurnDiffsKeepSeparateFileOperations(t *testing.T) {
	a := New()
	a.collapsed = true
	a.panel = PanelNone
	s := a.ensureSession(codex.SessionInfo{ID: "chat", CWD: t.TempDir()})
	a.current = s
	s.Items = []*codex.Item{
		{ID: "change", TurnID: "turn", Kind: codex.KindFileChange, Status: "completed", Changes: []codex.Change{
			{Path: "a.go", Kind: "update", Diff: "@@ -1 +1 @@\n-A\n+B\n"},
			{Path: "a.go", Kind: "update", Diff: "@@ -1 +1 @@\n-B\n+C\n"},
		}},
		{ID: "reply", TurnID: "turn", Kind: codex.KindAgentMessage, Complete: true, Text: "完成"},
	}
	s.finishTurn("turn", "completed", time.Second)
	tt := ui.NewTester(a.mount(a.chat), 700, 500)
	for i, want := range [][]string{{"-A", "+B"}, {"-B", "+C"}} {
		if err := tt.Click(fmt.Sprintf("a.go · 第 %d 次", i+1)); err != nil {
			t.Fatal(err)
		}
		tab := a.activeTab()
		if tab == nil || len(tab.Files) != 1 || len(tab.Files[0].Hunks) != 1 ||
			!slices.Equal(tab.Files[0].Hunks[0].Lines, want) {
			t.Fatalf("operation %d opened %+v", i+1, tab)
		}
	}
	if len(a.tabs) != 2 {
		t.Fatalf("expected one tab per operation, got %d", len(a.tabs))
	}
}
