package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"my-codex/internal/codex"
)

func TestLiveCommandsFoldWithoutHidingCommentary(t *testing.T) {
	a := New()
	a.collapsed = true
	s := a.ensureSession(codex.SessionInfo{ID: "activity"})
	a.current = s
	s.Active, s.TurnID = true, "turn"
	item := func(id string, kind codex.ItemKind, text string, done bool) *codex.Item {
		return &codex.Item{ID: id, TurnID: "turn", Kind: kind, Text: text, Command: text, Complete: done}
	}
	running := item("running", codex.KindCommand, "Current command", false)
	running.Status = "inProgress"
	running.Output = "Current output"
	s.Items = []*codex.Item{
		item("question", codex.KindUserMessage, "User question", true),
		item("first", codex.KindCommand, "Previous first command", true),
		item("second", codex.KindCommand, "Previous second command", true),
		item("comment-one", codex.KindAgentMessage, "First progress paragraph", true),
		item("third", codex.KindCommand, "Previous third command", true),
		item("comment-two", codex.KindAgentMessage, "Second progress paragraph", true), running,
	}
	s.Items[1].Status = "failed"
	rows := chatGroups(s)
	if len(rows) != 6 || !rows[1].fold || len(rows[1].items) != 2 || rows[2].fold || !rows[3].fold || rows[4].fold || rows[5].fold {
		t.Fatalf("incorrect live grouping: %+v", rows)
	}
	tt := ui.NewTester(a.mount(a.chat), 740, 800)
	for _, text := range []string{"1 条命令失败", "First progress paragraph", "Second progress paragraph", "Current command"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %s: %v", text, tt.Texts())
		}
	}
	for _, text := range []string{"Previous first command", "Previous third command", "Codex 正在工作", "执行中"} {
		if tt.HasText(text) {
			t.Fatalf("unexpected %s", text)
		}
	}
	if err := tt.Click("思考与工具 · 2 项"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Previous first command") {
		t.Fatal("folded history was not accessible")
	}
	if err := tt.Click("思考与工具 · 2 项"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Current command"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Current output") {
		t.Fatal("live output cannot be inspected")
	}
	tt.Advance(350 * time.Millisecond)
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "active-commands.png")
	}
	running.Complete = true
	running.Status = "completed"
	a.refresh()
	tt.Frame()
	tt.Frame()
	if tt.HasText("Current command") || tt.HasText("Current output") {
		t.Fatal("completed command did not fold")
	}
	if !tt.HasText("First progress paragraph") || !tt.HasText("Second progress paragraph") {
		t.Fatal("commentary folded before turn completion")
	}
	s.Active = false
	s.TurnID = ""
	final := item("final", codex.KindAgentMessage, "Final result", true)
	final.Phase = "final_answer"
	s.Items = append(s.Items, final)
	s.finishTurn("turn", "completed", 8*time.Second)
	a.refresh()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Final result") || tt.HasText("First progress paragraph") || tt.HasText("Second progress paragraph") {
		t.Fatalf("finished turn process not folded: %v", tt.Texts())
	}
}

func TestWaitingStateFillsHiddenReasoningGap(t *testing.T) {
	a := New()
	a.collapsed = true
	s := a.ensureSession(codex.SessionInfo{ID: "thinking"})
	a.current = s
	s.Active, s.TurnID = true, "turn"
	s.Items = []*codex.Item{{ID: "thought", TurnID: "turn", Kind: codex.KindReasoning, Summary: []string{"Hidden reasoning contents"}}}
	tt := ui.NewTester(a.mount(a.chat), 700, 500)
	if !tt.HasText("正在思考下一步…") || tt.HasText("Hidden reasoning contents") || tt.HasText("Codex 正在工作") {
		t.Fatalf("wrong thinking state: %v", tt.Texts())
	}
	tt.Advance(350 * time.Millisecond)
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "thinking-loading.png")
	}
	s.Items = append(s.Items, &codex.Item{ID: "reply", TurnID: "turn", Kind: codex.KindAgentMessage, Text: "Streaming response"})
	a.refresh()
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText("正在思考下一步…") || !tt.HasText("Streaming response") {
		t.Fatalf("loading remained during response: %v", tt.Texts())
	}
	s.Active = false
	a.refresh()
	tt.Frame()
	if waitingLabel(s) != "" {
		t.Fatal("loader remained after turn stopped")
	}
}

func TestWaitingStateLabels(t *testing.T) {
	for _, tc := range []struct {
		kind       codex.ItemKind
		done       bool
		text, want string
	}{
		{codex.KindReasoning, false, "", "正在思考下一步…"},
		{codex.KindCommand, true, "", "正在分析执行结果…"},
		{codex.KindWebSearch, true, "", "正在整理搜索结果…"},
		{codex.KindFileChange, true, "", "正在检查修改结果…"},
		{codex.KindPlan, true, "", "正在规划执行步骤…"},
		{codex.KindAgentMessage, false, "", "正在组织回复…"},
		{codex.KindAgentMessage, false, "Writing a response", ""},
		{codex.KindCommand, false, "", ""},
	} {
		s := &Session{Active: true, TurnID: "turn", Items: []*codex.Item{{TurnID: "turn", Kind: tc.kind, Text: tc.text, Complete: tc.done}}}
		if got := waitingLabel(s); got != tc.want {
			t.Errorf("%s complete=%v: %q, want %q", tc.kind, tc.done, got, tc.want)
		}
	}
}

func writeActivityShot(t *testing.T, tt *ui.Tester, dir, name string) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := pngEncode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestFinishedProcessShowsOnlyDuration(t *testing.T) {
	a := New()
	a.collapsed = true
	s := a.ensureSession(codex.SessionInfo{ID: "failed"})
	a.current = s
	s.Items = []*codex.Item{{ID: "failed", TurnID: "turn", Kind: codex.KindCommand, Command: "Failed command", Status: "failed"}}
	s.finishTurn("turn", "failed", 272*time.Second)
	tt := ui.NewTester(a.mount(a.chat), 700, 500)
	if !tt.HasText("用时 4分32秒") || tt.HasText("项失败") || tt.HasText("Failed command") {
		t.Fatalf("folded process should show only duration: %v", tt.Texts())
	}
	if err := tt.Click("用时 4分32秒"); err != nil {
		t.Fatal(err)
	}
	failureIcon, found := tt.Find("失败")
	if !tt.HasText("Failed command") || !found || failureIcon.W > 12 {
		t.Fatal("expanded process lost command failure details")
	}

}

func TestLoadingDoesNotCoverApproval(t *testing.T) {
	a := New()
	a.collapsed = true
	s := a.ensureSession(codex.SessionInfo{ID: "approval"})
	a.current = s
	s.Active = true
	s.TurnID = "turn"
	a.approvals = []*Approval{{ThreadID: "approval", Kind: "command", Title: "Permission required", Decisions: []string{"accept", "cancel"}}}
	tt := ui.NewTester(a.mount(a.chat), 700, 600)
	if tt.HasText("正在理解你的需求…") {
		t.Fatal("loader shown while waiting for user approval")
	}
}

func TestInterruptedCommandDoesNotKeepAnimating(t *testing.T) {
	a := New()
	a.collapsed = true
	s := a.ensureSession(codex.SessionInfo{ID: "interrupted"})
	a.current = s
	s.Items = []*codex.Item{{ID: "command", TurnID: "turn", Kind: codex.KindCommand, Command: "Interrupted command", Status: "inProgress"}}
	s.finishTurn("turn", "interrupted", time.Second)
	s.thinking["turn:turn"] = true
	tt := ui.NewTester(a.mount(a.chat), 700, 500)
	stoppedIcon, found := tt.Find("已停止")
	if tt.HasText("执行中") || !found || stoppedIcon.W > 12 {
		t.Fatalf("stale running state: %v", tt.Texts())
	}
}

func TestRestoredRunningCommandStaysVisible(t *testing.T) {
	turn, err := codex.ParseTurn([]byte(`{"id":"turn","status":"inProgress","items":[{"id":"cmd","type":"commandExecution","command":"sleep 60","status":"inProgress"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{Active: true, TurnID: turn.ID, Items: turn.Items}
	rows := chatGroups(s)
	if len(rows) != 1 || rows[0].fold || !runningActivity(s, s.Items[0]) || waitingLabel(s) != "" {
		t.Fatalf("running snapshot was hidden: %+v", rows)
	}
}

// The duration shown with a turn climbs its units: seconds, minutes, hours,
// and days — a long turn should not read as hundreds of minutes.
func TestTurnDurationClimbsItsUnits(t *testing.T) {
	for _, tc := range []struct {
		d    time.Duration
		want string
	}{
		{42 * time.Second, "42秒"},
		{4*time.Minute + 32*time.Second, "4分32秒"},
		{59*time.Minute + 59*time.Second, "59分59秒"},
		{time.Hour, "1小时00分"},
		{696*time.Minute + 42*time.Second, "11小时36分"},
		{24*time.Hour - time.Second, "23小时59分"},
		{24 * time.Hour, "1天0小时"},
		{50*time.Hour + 30*time.Minute, "2天2小时"},
	} {
		if got := spanText(tc.d); got != tc.want {
			t.Fatalf("spanText(%s) = %q, want %q", tc.d, got, tc.want)
		}
	}
	for _, tc := range []struct {
		d    time.Duration
		want string
	}{
		{90 * time.Second, "1m30s"},
		{2 * time.Hour, "2h00m"},
		{30 * time.Hour, "1d06h"},
	} {
		if got := humanDuration(tc.d); got != tc.want {
			t.Fatalf("humanDuration(%s) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestStreamingActivityKeepsTranscriptMounted(t *testing.T) {
	a := New()
	a.gitBusy = true // no background Git process when the test command completes
	s := a.ensureSession(codex.SessionInfo{ID: "chat"})
	a.current, s.Active, s.TurnID = s, true, "turn"
	tt := ui.NewTesterWith(a.mount(a.chat), 760, 650, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	send := func(method, data string) {
		a.onNotify(method, []byte(data))
		tt.Frame()
	}
	// A delta can arrive before item/started. That first event must still
	// replace the waiting label, but later ones only update the model.
	send("item/reasoning/textDelta", `{"threadId":"chat","itemId":"r","delta":"one"}`)
	if !tt.HasText(waitingThinkingNext) {
		t.Fatal(tt.Texts())
	}
	list := s.list.ListElement
	send("item/reasoning/textDelta", `{"threadId":"chat","itemId":"r","delta":"two"}`)
	send("item/reasoning/summaryTextDelta", `{"threadId":"chat","itemId":"r","delta":"summary"}`)
	if list != s.list.ListElement || tt.HasText("summary") || s.index["r"].Detail[0] != "onetwo" || thinkingText(s.index["r"]) != "summary" {
		t.Fatal("hidden reasoning lost or transcript rebuilt")
	}
	send("item/started", `{"threadId":"chat","turnId":"turn","item":{"type":"commandExecution","id":"cmd","command":"go test","status":"inProgress"}}`)
	const method = "item/commandExecution/outputDelta"
	list = s.list.ListElement
	send(method, `{"threadId":"chat","itemId":"cmd","delta":"first"}`)
	send(method, `{"threadId":"chat","itemId":"cmd","delta":" second"}`)
	if list != s.list.ListElement || tt.HasText("first second") {
		t.Fatal("folded output triggered a rebuild")
	}
	pick(t, tt, "go test")
	if !tt.HasText("first second") {
		t.Fatal("missing buffered output", tt.Texts())
	}
	list = s.list.ListElement
	send(method, `{"threadId":"chat","itemId":"cmd","delta":" third"}`)
	if list != s.list.ListElement || !tt.HasText("first second third") {
		t.Fatal("open output did not update in place", tt.Texts())
	}
	send("item/completed", `{"threadId":"chat","turnId":"turn","item":{"type":"commandExecution","id":"cmd","command":"go test","status":"completed"}}`)
	if s.list.ListElement == list || !s.index["cmd"].Complete || s.index["cmd"].Output != "first second third" {
		t.Fatal("completion lost output or failed to regroup")
	}
}

func TestCommandFirstOutputMakesEmptyCommandExpandable(t *testing.T) {
	a := New()
	s := a.ensureSession(codex.SessionInfo{ID: "chat"})
	a.current, s.Active, s.TurnID = s, true, "turn"
	a.upsert(s, &codex.Item{ID: "cmd", Kind: codex.KindCommand, TurnID: "turn"})
	tt := ui.NewTester(a.mount(a.chat), 740, 500)
	a.onNotify("item/commandExecution/outputDelta", []byte(`{"threadId":"chat","itemId":"cmd","delta":"output only"}`))
	tt.Frame()
	pick(t, tt, "命令")
	if !tt.HasText("output only") {
		t.Fatal(tt.Texts())
	}
}

func TestFinishedTurnKeepsAllFinalAnswersInOrder(t *testing.T) {
	s := &Session{Items: []*codex.Item{
		{ID: "u", TurnID: "one", Kind: codex.KindUserMessage, Text: "question"},
		{ID: "a", TurnID: "one", Kind: codex.KindAgentMessage, Text: "first", Phase: "final_answer"},
		{ID: "cmd", TurnID: "one", Kind: codex.KindCommand, Command: "check"},
		{ID: "b", TurnID: "one", Kind: codex.KindAgentMessage, Text: "second", Phase: "final_answer"},
		{ID: "old", TurnID: "two", Kind: codex.KindAgentMessage, Text: "legacy"},
	}}
	s.finishTurn("one", "completed", time.Second)
	s.finishTurn("two", "completed", time.Second)
	want := []string{"u", "cmd", "a", "b", "old"}
	for range 2 {
		rows := chatGroups(s)
		if len(rows) != len(want) || !rows[1].fold {
			t.Fatal("unexpected grouping", rows)
		}
		for i, id := range want {
			if len(rows[i].items) != 1 || rows[i].items[0].ID != id {
				t.Fatalf("row %d should contain only %s", i, id)
			}
		}
	}
}
