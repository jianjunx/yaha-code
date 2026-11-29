package codex

import (
	"context"
	"os"
	"testing"
	"time"

	"encoding/json"
)

func TestLiveImageInput(t *testing.T) {
	if os.Getenv("MYCODEX_REAL_TURN") != "1" {
		t.Skip("opt in")
	}
	dir, _ := os.Getwd()
	c, err := Start(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := c.Initialize(ctx, ClientInfo{Name: "my_codex_live"}); err != nil {
		t.Fatal(err)
	}
	info, err := c.StartThread(ctx, ThreadOptions{CWD: dir, Sandbox: "read-only", Approval: "never"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan string, 8)
	c.Notify = func(method string, params json.RawMessage) {
		if method == "turn/completed" {
			done <- string(params)
		}
	}
	pic := "../../resources/icon.png"
	if _, err := c.StartTurn(ctx, info.ID, "这张图里主要是什么颜色？用一句话回答。", TurnOptions{Images: []string{pic}}); err != nil {
		t.Fatalf("turn/start with image: %v", err)
	}
	select {
	case p := <-done:
		t.Logf("completed: %s", p)
	case <-ctx.Done():
		t.Fatal("timeout")
	}
	turns, _ := c.ListTurns(ctx, info.ID, 0)
	for _, tr := range turns {
		for _, it := range tr.Items {
			t.Logf("item %s %q inputs=%d", it.Kind, firstLine(it.Text), len(it.Inputs))
		}
	}
	_ = c.ArchiveThread(ctx, info.ID, true)
}
