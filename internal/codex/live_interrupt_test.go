package codex

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"
	"time"
)

// TestLiveInterrupt starts a turn that would take a while, stops it, and
// checks the server reports the turn as interrupted. It also steers a turn,
// which is how a message typed while the agent works joins the same turn.
//
//	MYCODEX_REAL_TURN=1 go test ./internal/codex -run TestLiveInterrupt -v
func TestLiveInterrupt(t *testing.T) {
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
	c.Notify = func(method string, params json.RawMessage) {
		mu.Lock()
		events = append(events, method)
		mu.Unlock()
	}
	c.Request = func(req ServerRequest) {
		t.Logf("request %s", req.Method)
		// Nothing here should need approval; allow anything that asks.
		_ = c.Respond(req.ID, map[string]any{"decision": "accept"})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, err := c.Initialize(ctx, ClientInfo{Name: "my_codex_live"}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	info, err := c.StartThread(ctx, ThreadOptions{CWD: dir, Sandbox: "workspace-write", Approval: "never"})
	if err != nil {
		t.Fatalf("thread/start: %v", err)
	}

	turnID, err := c.StartTurn(ctx, info.ID, "从 1 数到 200，每个数字单独一行，全部写完再停下。", TurnOptions{})
	if err != nil {
		t.Fatalf("turn/start: %v", err)
	}
	// Let it start writing, then stop it.
	time.Sleep(2500 * time.Millisecond)
	if err := c.InterruptTurn(ctx, info.ID, turnID); err != nil {
		t.Fatalf("turn/interrupt: %v", err)
	}
	waitNotify(t, ctx, &mu, func() bool { return contains(events, "turn/completed") })

	turns, err := c.ListTurns(ctx, info.ID, 0)
	if err != nil {
		t.Fatalf("turns: %v", err)
	}
	if len(turns) != 1 {
		t.Fatalf("want 1 turn, got %d", len(turns))
	}
	t.Logf("interrupted turn status=%q", turns[0].Status)
	if turns[0].Status != "interrupted" {
		t.Errorf("turn status %q, want interrupted", turns[0].Status)
	}

	// A message sent while the agent works steers the turn in flight.
	mu.Lock()
	events = events[:0]
	mu.Unlock()
	turnID, err = c.StartTurn(ctx, info.ID, "从 1 数到 200，每个数字单独一行，全部写完再停下。", TurnOptions{})
	if err != nil {
		t.Fatalf("turn/start 2: %v", err)
	}
	time.Sleep(1500 * time.Millisecond)
	if err := c.SteerTurn(ctx, info.ID, turnID, "不要数了，只回复两个字：收到。", TurnOptions{}); err != nil {
		t.Fatalf("turn/steer: %v", err)
	}
	waitNotify(t, ctx, &mu, func() bool { return contains(events, "turn/completed") })

	turns, err = c.ListTurns(ctx, info.ID, 0)
	if err != nil {
		t.Fatalf("turns: %v", err)
	}
	last := turns[len(turns)-1]
	t.Logf("steered turn status=%q", last.Status)
	var sawSteer bool
	for _, it := range last.Items {
		if it.Kind == KindUserMessage {
			t.Logf("user message in turn: %q", firstLine(it.Text))
			if contains([]string{it.Text}, "不要数了，只回复两个字：收到。") || it.Text == "不要数了，只回复两个字：收到。" {
				sawSteer = true
			}
		}
	}
	if !sawSteer {
		t.Errorf("the steered message is not part of the turn")
	}
	_ = c.ArchiveThread(ctx, info.ID, true)
}
