package claude

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"my-codex/internal/codex"
)

// TestLiveConversation drives the installed CLI end to end: a new thread, one
// turn, the streamed events, the transcript, and a reopen of the same
// conversation. It costs a real request, so it only runs on request:
//
//	CLAUDE_LIVE_TEST=1 go test ./internal/claude -run TestLiveConversation -v
func TestLiveConversation(t *testing.T) {
	if os.Getenv("CLAUDE_LIVE_TEST") == "" {
		t.Skip("set CLAUDE_LIVE_TEST=1 to run against the real CLI")
	}
	dir := t.TempDir()

	var mu sync.Mutex
	var methods []string
	var text strings.Builder
	started := make(chan struct{}, 4)
	done := make(chan string, 1)

	backend, err := Start(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	c := backend.(*Client)
	c.SetHooks(func(method string, params json.RawMessage) {
		mu.Lock()
		methods = append(methods, method)
		mu.Unlock()
		switch method {
		case "item/started":
			select {
			case started <- struct{}{}:
			default:
			}
		case "item/agentMessage/delta":
			var p struct {
				Delta string `json:"delta"`
			}
			_ = json.Unmarshal(params, &p)
			mu.Lock()
			text.WriteString(p.Delta)
			mu.Unlock()
		case "turn/completed":
			var p struct {
				Turn struct {
					Status string `json:"status"`
					Error  struct {
						Message string `json:"message"`
					} `json:"error"`
				} `json:"turn"`
			}
			_ = json.Unmarshal(params, &p)
			select {
			case done <- p.Turn.Status + " " + p.Turn.Error.Message:
			default:
			}
		}
	}, func(req codex.ServerRequest) {
		// Whatever the CLI asks, allow it: this test is about the pipe, not
		// about the approval prompts the window draws.
		_ = c.Respond(req.ID, map[string]any{"decision": "accept"})
	}, func(line string) { t.Log(line) })
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	if err := c.Initialize(ctx, codex.ClientInfo{Name: "test"}); err != nil {
		t.Fatal(err)
	}
	info, err := c.StartThread(ctx, codex.ThreadOptions{CWD: dir, Approval: "on-request", Reviewer: "user", Sandbox: "workspace-write"})
	if err != nil {
		t.Fatal(err)
	}
	turnID, err := c.StartTurn(ctx, info.ID, "Reply with exactly: OK", codex.TurnOptions{
		Approval: "on-request", Reviewer: "user", Sandbox: "workspace-write",
	})
	if err != nil {
		t.Fatal(err)
	}
	if turnID == "" {
		t.Fatal("turn id missing")
	}

	select {
	case status := <-done:
		if !strings.HasPrefix(status, "completed") {
			t.Fatalf("turn finished as %q", status)
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("no turn completion within two minutes")
	}

	mu.Lock()
	streamed := text.String()
	seen := append([]string(nil), methods...)
	mu.Unlock()
	if !strings.Contains(streamed, "OK") {
		t.Fatalf("streamed text = %q (notifications %v)", streamed, seen)
	}
	if !containsMethod(seen, "turn/started") || !containsMethod(seen, "turn/completed") {
		t.Fatalf("missing turn notifications: %v", seen)
	}

	// The transcript the turn wrote is what a reopen reads.
	info2, turns, err := c.ResumeThread(ctx, info.ID, codex.ResumeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if info2.ID != info.ID || len(turns) == 0 {
		t.Fatalf("resume = %+v turns=%d", info2, len(turns))
	}
	if got := turns[0].Items; len(got) == 0 || got[0].Kind != codex.KindUserMessage {
		t.Fatalf("first item = %+v", got)
	}

	// A second turn on the same live process proves the conversation is
	// continuous, not one process per turn.
	done2 := make(chan string, 1)
	c.SetHooks(func(method string, params json.RawMessage) {
		if method == "turn/completed" {
			var p struct {
				Turn struct {
					Status string `json:"status"`
				} `json:"turn"`
			}
			_ = json.Unmarshal(params, &p)
			select {
			case done2 <- p.Turn.Status:
			default:
			}
		}
	}, func(req codex.ServerRequest) { _ = c.Respond(req.ID, map[string]any{"decision": "accept"}) }, func(string) {})
	if _, err := c.StartTurn(ctx, info.ID, "Reply with exactly: TWO", codex.TurnOptions{
		Approval: "on-request", Reviewer: "user", Sandbox: "workspace-write",
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case status := <-done2:
		if status != "completed" {
			t.Fatalf("second turn finished as %q", status)
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("no second turn completion")
	}

	result, err := c.ListTurns(ctx, info.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) < 2 {
		t.Fatalf("turns after two exchanges = %d", len(result))
	}

	// Leave the machine as it was: the test conversation goes to the trash.
	if err := c.DeleteThread(ctx, info.ID); err != nil {
		t.Logf("cleanup: %v", err)
	}
}

// TestLiveApprovalReachesTheHost is the case a real session hit: a write
// that needs permission. The ask must arrive as a request the window can
// draw, and answering it must let the command run.
//
//	CLAUDE_LIVE_TEST=1 go test ./internal/claude -run TestLiveApprovalReachesTheHost -v
func TestLiveApprovalReachesTheHost(t *testing.T) {
	if os.Getenv("CLAUDE_LIVE_TEST") == "" {
		t.Skip("set CLAUDE_LIVE_TEST=1 to run against the real CLI")
	}
	dir := t.TempDir()
	asks := make(chan codex.ServerRequest, 8)
	done := make(chan string, 1)

	backend, err := Start(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	c := backend.(*Client)
	c.SetHooks(func(method string, params json.RawMessage) {
		if method == "turn/completed" {
			var p struct {
				Turn struct {
					Status string `json:"status"`
					Error  struct {
						Message string `json:"message"`
					} `json:"error"`
				} `json:"turn"`
			}
			_ = json.Unmarshal(params, &p)
			select {
			case done <- p.Turn.Status + " " + p.Turn.Error.Message:
			default:
			}
		}
	}, func(req codex.ServerRequest) {
		select {
		case asks <- req:
		default:
			_ = c.Respond(req.ID, map[string]any{"decision": "decline"})
		}
	}, func(line string) { t.Log(line) })
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := c.Initialize(ctx, codex.ClientInfo{Name: "test"}); err != nil {
		t.Fatal(err)
	}
	info, err := c.StartThread(ctx, codex.ThreadOptions{CWD: dir, Permission: "default"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.StartTurn(ctx, info.ID, "Run exactly this shell command with Bash: `echo hi > approval.txt`. Then say DONE.", codex.TurnOptions{Permission: "default"}); err != nil {
		t.Fatal(err)
	}

	var ask codex.ServerRequest
	select {
	case ask = <-asks:
	case <-time.After(90 * time.Second):
		t.Fatal("the CLI never asked the host for permission")
	}
	if ask.Method != "item/commandExecution/requestApproval" && ask.Method != "item/fileChange/requestApproval" {
		t.Fatalf("ask method = %q", ask.Method)
	}
	if err := c.Respond(ask.ID, map[string]any{"decision": "accept"}); err != nil {
		t.Fatal(err)
	}

	select {
	case status := <-done:
		if !strings.HasPrefix(status, "completed") {
			t.Fatalf("turn finished as %q", status)
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("no turn completion within two minutes")
	}
	data, err := os.ReadFile(filepath.Join(dir, "approval.txt"))
	if err != nil {
		t.Fatalf("approved command did not run: %v", err)
	}
	if strings.TrimSpace(string(data)) != "hi" {
		t.Fatalf("approval.txt = %q", data)
	}
}

func containsMethod(methods []string, want string) bool {
	for _, m := range methods {
		if m == want {
			return true
		}
	}
	return false
}
