package codex

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestRealServer is an opt-in smoke test against the installed codex CLI.
// Run with MYCODEX_REAL=1 go test ./internal/codex -run TestRealServer -v
// It never starts a turn, so it costs no tokens.
func TestRealServer(t *testing.T) {
	if os.Getenv("MYCODEX_REAL") != "1" {
		t.Skip("set MYCODEX_REAL=1 to talk to the installed codex CLI")
	}
	c, err := Start(Options{})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer c.Close()
	t.Logf("engine %s", c.BinaryPath())
	c.Log = func(s string) { t.Log(s) }

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	info, err := c.Initialize(ctx, ClientInfo{Name: "my_codex_test"})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	t.Logf("server: %+v", info)

	threads, err := c.ListThreads(ctx, false, 5)
	if err != nil {
		t.Fatalf("list threads: %v", err)
	}
	for _, s := range threads {
		t.Logf("thread %s %q cwd=%s updated=%s branch=%s", s.ID, s.DisplayName(), s.CWD, s.UpdatedAt.Format(time.RFC3339), s.Branch)
	}

	models, err := c.ListModels(ctx)
	if err != nil {
		t.Fatalf("models: %v", err)
	}
	for _, m := range models {
		t.Logf("model %s (%s) default=%v efforts=%d", m.Model, m.DisplayName, m.IsDefault, len(m.Efforts))
	}

	acct, ok, err := c.ReadAccount(ctx)
	if err == nil {
		t.Logf("account ok=%v %+v", ok, acct)
	}
}
