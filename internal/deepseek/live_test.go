package deepseek

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"my-codex/internal/codex"
)

// Optional interoperability check with the real CLI and a local Messages
// endpoint. No workspace files, provider keys or paid requests are needed.
func TestHarnessLocal(t *testing.T) {
	path := os.Getenv("YAHA_TEST_DSH")
	if path == "" {
		t.Skip("set YAHA_TEST_DSH to the absolute dsh executable")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"deepseek-v4-flash","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":7,"output_tokens":0}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"local reply"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":2}}`,
			`{"type":"message_stop"}`,
		} {
			var v struct{ Type string }
			_ = json.Unmarshal([]byte(event), &v)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", v.Type, event)
		}
	}))
	defer server.Close()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DSH_HOME", filepath.Join(home, ".dsh"))
	t.Setenv("DEEPSEEK_API_KEY", "local-test")
	t.Setenv("DEEPSEEK_BASE_URL", server.URL)
	cwd := t.TempDir()
	store := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	finished := make(chan string, 2)
	c := newClient(path, cwd, store)
	defer c.Close()
	c.SetHooks(func(method string, b json.RawMessage) {
		if method == "turn/completed" {
			finished <- string(b)
		}
	}, nil, nil)
	info, err := c.StartThread(ctx, codex.ThreadOptions{CWD: cwd})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.StartTurn(ctx, info.ID, "Reply briefly", codex.TurnOptions{Effort: "low"}); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-finished:
		t.Log(result)
	case <-ctx.Done():
		t.Fatal(ctx.Err(), c.Stderr())
	}
	c.Close()
	<-c.conn.Done()
	next := newClient(path, cwd, store)
	defer next.Close()
	_, turns, err := next.ResumeThread(ctx, info.ID, codex.ResumeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 1 || turns[0].Status != "completed" || len(turns[0].Items) < 2 || turns[0].Items[1].Text != "local reply" {
		t.Fatal(turns)
	}
}
