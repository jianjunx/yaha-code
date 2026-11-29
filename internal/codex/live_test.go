package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestLiveApproval drives a real turn that must ask for approval, answers
// it, and checks the command ran. It costs a little of the account's quota.
//
//	MYCODEX_REAL_TURN=1 go test ./internal/codex -run TestLiveApproval -v
func TestLiveApproval(t *testing.T) {
	if os.Getenv("MYCODEX_REAL_TURN") != "1" {
		t.Skip("set MYCODEX_REAL_TURN=1 to run a real turn (costs quota)")
	}
	dir := t.TempDir()
	c, err := Start(Options{Dir: dir})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer c.Close()
	c.Log = func(s string) { t.Log("cli:", s) }

	var mu sync.Mutex
	var events []string
	record := func(s string) {
		mu.Lock()
		events = append(events, s)
		mu.Unlock()
	}
	approvals := make(chan ServerRequest, 4)
	c.Notify = func(method string, params json.RawMessage) {
		record(method)
		if method == "item/commandExecution/outputDelta" {
			var p struct {
				Delta string `json:"delta"`
			}
			_ = json.Unmarshal(params, &p)
			t.Logf("output: %q", p.Delta)
		}
	}
	c.Request = func(req ServerRequest) { approvals <- req }

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	if _, err := c.Initialize(ctx, ClientInfo{Name: "my_codex_live"}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	info, err := c.StartThread(ctx, ThreadOptions{
		CWD:      dir,
		Sandbox:  "workspace-write",
		Approval: "untrusted", // every command asks first
	})
	if err != nil {
		t.Fatalf("thread/start: %v", err)
	}
	t.Logf("thread %s cwd=%s", info.ID, info.CWD)

	if _, err := c.StartTurn(ctx, info.ID, "运行一次 `echo mycodex-approval-ok`，只运行这一条命令，不要做别的事。", TurnOptions{}); err != nil {
		t.Fatalf("turn/start: %v", err)
	}

	// The first request must be a command approval: accept it once.
	select {
	case req := <-approvals:
		if !strings.Contains(req.Method, "requestApproval") {
			t.Fatalf("unexpected request %s: %s", req.Method, req.Params)
		}
		var p struct {
			Command            string   `json:"command"`
			CWD                string   `json:"cwd"`
			AvailableDecisions []string `json:"availableDecisions"`
			Reason             string   `json:"reason"`
		}
		_ = json.Unmarshal(req.Params, &p)
		t.Logf("approval for %q in %s decisions=%v reason=%q", p.Command, p.CWD, p.AvailableDecisions, p.Reason)
		if err := c.Respond(req.ID, map[string]any{"decision": "accept"}); err != nil {
			t.Fatalf("respond: %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("no approval request; events: %v", events)
	}

	waitNotify(t, ctx, &mu, func() bool { return contains(events, "turn/completed") })

	turns, err := c.ListTurns(ctx, info.ID, 0)
	if err != nil {
		t.Fatalf("turns: %v", err)
	}
	if len(turns) == 0 {
		t.Fatalf("no turns after completion")
	}
	var sawOutput bool
	for _, it := range turns[0].Items {
		t.Logf("item %s status=%s cmd=%q out=%q text=%q", it.Kind, it.Status, it.Command, it.Output, it.Text)
		if strings.Contains(it.Output, "mycodex-approval-ok") {
			sawOutput = true
		}
	}
	if !sawOutput {
		t.Fatalf("command output not recorded; events: %v", events)
	}
	if turns[0].Status != "completed" {
		t.Fatalf("turn status %q", turns[0].Status)
	}

	// A turn can stop asking: approvalPolicy comes with turn/start, so the
	// next command runs without a request.
	if _, err := c.StartTurn(ctx, info.ID, "运行一次 `echo mycodex-unattended-ok`。", TurnOptions{Approval: "never"}); err != nil {
		t.Fatalf("turn/start unattended: %v", err)
	}
	select {
	case req := <-approvals:
		t.Fatalf("a turn set to never still asked: %s %s", req.Method, req.Params)
	case <-time.After(800 * time.Millisecond):
	}
	waitNotify(t, ctx, &mu, func() bool { return count(events, "turn/completed") >= 2 })
	turns, err = c.ListTurns(ctx, info.ID, 0)
	if err != nil {
		t.Fatalf("turns: %v", err)
	}
	var unattended bool
	for _, t2 := range turns {
		for _, it := range t2.Items {
			if strings.Contains(it.Output, "mycodex-unattended-ok") {
				unattended = true
			}
		}
	}
	if !unattended {
		t.Fatalf("turn/start with approvalPolicy=never did not run the command; events: %v", events)
	}

	// Archiving moves the thread to the Done group and back.
	if err := c.ArchiveThread(ctx, info.ID, true); err != nil {
		t.Fatalf("archive: %v", err)
	}
	archived, err := c.ListThreads(ctx, true, 50)
	if err != nil {
		t.Fatalf("list archived: %v", err)
	}
	if !hasThread(archived, info.ID) {
		t.Fatalf("archived thread missing from the Done list")
	}
	if err := c.ArchiveThread(ctx, info.ID, false); err != nil {
		t.Fatalf("unarchive: %v", err)
	}
}

// TestLiveResume reopens a thread and reads its items back, which is what
// the sidebar does on launch.
//
//	MYCODEX_REAL_TURN=1 MYCODEX_REAL_ID=<thread id> go test ./internal/codex -run TestLiveResume -v
func TestLiveResume(t *testing.T) {
	if os.Getenv("MYCODEX_REAL_TURN") != "1" {
		t.Skip("set MYCODEX_REAL_TURN=1 to talk to the installed codex CLI")
	}
	id := os.Getenv("MYCODEX_REAL_ID")
	if id == "" {
		t.Skip("set MYCODEX_REAL_ID to a thread id")
	}
	c, err := Start(Options{})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, ClientInfo{Name: "my_codex_live"}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	info, turns, err := c.ResumeThread(ctx, id, ResumeOptions{})
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	t.Logf("resumed %s %q cwd=%s turns=%d", info.ID, info.DisplayName(), info.CWD, len(turns))
	for _, turn := range turns {
		for _, it := range turn.Items {
			t.Logf("  %s %s %q", it.Kind, it.Status, firstLine(it.Text))
		}
	}
}

func waitNotify(t *testing.T, ctx context.Context, mu *sync.Mutex, done func() bool) {
	t.Helper()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		mu.Lock()
		ok := done()
		mu.Unlock()
		if ok {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for the turn")
		case <-tick.C:
		}
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func hasThread(list []SessionInfo, id string) bool {
	for _, s := range list {
		if s.ID == id {
			return true
		}
	}
	return false
}

var _ = filepath.Join

func count(list []string, want string) int {
	n := 0
	for _, s := range list {
		if s == want {
			n++
		}
	}
	return n
}

// TestCleanupTempThreads archives the threads the live tests left in temp
// folders, so they stop crowding the sidebar.
//
//	MYCODEX_REAL_TURN=1 go test ./internal/codex -run TestCleanupTempThreads -v
func TestCleanupTempThreads(t *testing.T) {
	if os.Getenv("MYCODEX_REAL_TURN") != "1" {
		t.Skip("set MYCODEX_REAL_TURN=1 to talk to the installed codex CLI")
	}
	c, err := Start(Options{})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, ClientInfo{Name: "my_codex_live"}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	threads, err := c.ListThreads(ctx, false, 100)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, s := range threads {
		if !strings.Contains(s.CWD, string(filepath.Separator)+"T"+string(filepath.Separator)) {
			continue
		}
		if err := c.ArchiveThread(ctx, s.ID, true); err != nil {
			t.Logf("archive %s: %v", s.ID, err)
			continue
		}
		t.Logf("archived %s (%s)", s.ID, s.CWD)
	}
}
