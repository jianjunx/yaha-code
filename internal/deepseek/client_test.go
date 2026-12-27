package deepseek

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"my-codex/internal/acp"
	"my-codex/internal/codex"
)

// A real pipe peer exercises routing, interleaved server requests and
// out-of-order replies without requiring Node or API credentials.
func TestPeer(t *testing.T) {
	if os.Getenv("YAHA_ACP_PEER") != "1" {
		return
	}
	send := func(v params) {
		v["jsonrpc"] = "2.0"
		if err := json.NewEncoder(os.Stdout).Encode(v); err != nil {
			os.Exit(2)
		}
	}
	options := func(model string) params {
		return params{"configOptions": []any{
			params{"id": "model", "currentValue": model, "options": []any{params{"name": "DSH", "options": []any{params{"name": "Flash", "value": "flash"}, params{"name": "Pro", "value": "pro"}}}}},
			params{"id": "reasoning_effort", "currentValue": "high", "options": []any{params{"value": "high"}, params{"value": "max"}}},
		}}
	}
	pending := map[string]any{}
	expected := "yes"
	seq := 0
	s := bufio.NewScanner(os.Stdin)
	for s.Scan() {
		var m struct {
			ID     any
			Method string
			Params struct {
				SessionID, CWD, ConfigID, Value string
				Prompt                          []struct{ Text string }
			}
			Result struct {
				Outcome struct{ Outcome, OptionID string }
			}
		}
		if json.Unmarshal(s.Bytes(), &m) != nil {
			os.Exit(3)
		}
		id := m.Params.SessionID
		reply := func(result any) { send(params{"id": m.ID, "result": result}) }
		update := func(u params) {
			send(params{"method": "session/update", "params": params{"sessionId": id, "update": u}})
		}
		switch m.Method {
		case "initialize":
			reply(params{"protocolVersion": 1, "agentCapabilities": params{"sessionCapabilities": params{"resume": params{}}}})
		case "session/new":
			seq++
			r := options("flash")
			r["sessionId"] = fmt.Sprint(seq)
			reply(r)
		case "session/resume":
			if !filepath.IsAbs(m.Params.CWD) || id != "1" {
				os.Exit(4)
			}
			reply(options("pro"))
		case "session/set_config_option":
			if m.Params.ConfigID != "model" || m.Params.Value != "pro" {
				os.Exit(5)
			}
			reply(options("pro"))
		case "session/prompt":
			pending[id] = m.ID
			switch m.Params.Prompt[0].Text {
			case "hang":
				continue
			case "crash":
				os.Exit(8)
			case "tool", "reject", "cancel":
				if m.Params.Prompt[0].Text == "reject" {
					expected = "no"
				}
				update(params{"sessionUpdate": "tool_call", "toolCallId": "tool1", "title": "bash", "rawInput": params{"command": "pwd"}})
				send(params{"id": "ask", "method": "session/request_permission", "params": params{"sessionId": id, "toolCall": params{"toolCallId": "tool1"}, "options": []any{params{"optionId": "yes", "kind": "allow_once"}, params{"optionId": "no", "kind": "reject_once"}}}})
			default:
				for _, v := range []string{"hello", " world"} {
					update(params{"sessionUpdate": "agent_message_chunk", "messageId": "a", "content": params{"type": "text", "text": v}})
				}
				reply(params{"stopReason": "end_turn"})
			}
		case "":
			if m.Result.Outcome.Outcome == "cancelled" {
				continue
			}
			if m.ID != "ask" || m.Result.Outcome.OptionID != expected {
				os.Exit(6)
			}
			id = "1"
			update(params{"sessionUpdate": "tool_call_update", "toolCallId": "tool1", "status": "completed", "content": []any{params{"type": "content", "content": params{"type": "text", "text": "ok"}}}})
			send(params{"id": pending[id], "result": params{"stopReason": "end_turn"}})
		case "session/cancel":
			send(params{"id": pending[id], "result": params{"stopReason": "cancelled"}})
		case "session/close":
			reply(params{})
		default:
			os.Exit(7)
		}
	}
	os.Exit(0)
}

func TestSessions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell launcher")
	}
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "dsh")
	if err = os.WriteFile(path, []byte("#!/bin/sh\n[ \"$*\" = '--profile acp' ] || exit 9\nexec \"$YAHA_TEST_EXE\" -test.run=^TestPeer$\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YAHA_TEST_EXE", exe)
	t.Setenv("YAHA_ACP_PEER", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	requests := make(chan codex.ServerRequest, 3)
	resolved := make(chan int64, 2)
	finished := make(chan string, 8)
	start := func() *Client {
		c := newClient(path, dir, filepath.Join(dir, "history"))
		c.SetHooks(func(method string, b json.RawMessage) {
			if method == "serverRequest/resolved" {
				var v struct{ RequestID int64 }
				_ = json.Unmarshal(b, &v)
				resolved <- v.RequestID
			}
			if method == "turn/completed" {
				var v struct {
					ThreadID string
					Turn     struct{ Status string }
				}
				_ = json.Unmarshal(b, &v)
				finished <- v.ThreadID + ":" + v.Turn.Status
			}
		}, func(r codex.ServerRequest) { requests <- r }, nil)
		t.Cleanup(func() { c.Close() })
		return c
	}
	c := start()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wait := func(want string) {
		t.Helper()
		select {
		case got := <-finished:
			if got != want {
				t.Fatalf("got %s want %s", got, want)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	a, err := c.StartThread(ctx, codex.ThreadOptions{CWD: dir})
	must(err)
	b, err := c.StartThread(ctx, codex.ThreadOptions{CWD: dir})
	must(err)
	_, err = c.StartTurn(ctx, a.ID, "tool", codex.TurnOptions{Model: "pro"})
	must(err)
	var req codex.ServerRequest
	select {
	case req = <-requests:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if !strings.Contains(string(req.Params), "pwd") {
		t.Fatal(string(req.Params))
	}
	tid, err := c.StartTurn(ctx, b.ID, "hang", codex.TurnOptions{})
	must(err)
	if _, err = c.StartTurn(ctx, b.ID, "other", codex.TurnOptions{}); !errors.Is(err, errBusy) {
		t.Fatal(err)
	}
	must(c.InterruptTurn(ctx, b.ID, tid))
	wait(b.ID + ":interrupted")
	must(c.Respond(req.ID, params{"decision": "accept"}))
	wait(a.ID + ":completed")
	if c.Respond(req.ID, nil) == nil {
		t.Fatal("reused approval")
	}
	must(c.SetThreadName(ctx, a.ID, "saved"))
	must(c.ArchiveThread(ctx, a.ID, true))
	must(c.Close())
	c = start()
	archived, err := c.ListThreads(ctx, true, 1)
	must(err)
	if len(archived) != 1 || archived[0].Name != "saved" || archived[0].Agent != "deepseek" {
		t.Fatal(archived)
	}
	_, turns, err := c.ResumeThread(ctx, a.ID, codex.ResumeOptions{})
	must(err)
	if len(turns) != 1 || len(turns[0].Items) != 2 || turns[0].Items[1].Output != "ok" {
		t.Fatal(turns)
	}
	_, err = c.StartTurn(ctx, a.ID, "again", codex.TurnOptions{})
	must(err)
	wait(a.ID + ":completed")
	turns, err = c.ListTurns(ctx, a.ID, 0)
	must(err)
	if len(turns) != 2 || turns[1].Items[1].Text != "hello world" {
		t.Fatal(turns)
	}
	_, err = c.StartTurn(ctx, a.ID, "crash", codex.TurnOptions{})
	must(err)
	wait(a.ID + ":failed")
	_, err = c.StartTurn(ctx, a.ID, "reconnect", codex.TurnOptions{})
	must(err)
	wait(a.ID + ":completed")
	for _, action := range []string{"reject", "cancel"} {
		tid, err = c.StartTurn(ctx, a.ID, action, codex.TurnOptions{})
		must(err)
		select {
		case req = <-requests:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if action == "reject" {
			must(c.Respond(req.ID, params{"decision": "decline"}))
			wait(a.ID + ":completed")
		} else {
			must(c.InterruptTurn(ctx, a.ID, tid))
			select {
			case key := <-resolved:
				if key != req.ID {
					t.Fatal(key)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			wait(a.ID + ":interrupted")
			if c.Respond(req.ID, params{"decision": "accept"}) == nil {
				t.Fatal("accepted a stale approval")
			}
		}
	}
	must(c.DeleteThread(ctx, a.ID))
	archived, err = c.ListThreads(ctx, true, 0)
	must(err)
	if len(archived) != 0 {
		t.Fatal(archived)
	}
}

func TestConfigUpdateKeepsSessionAndCatalogInSync(t *testing.T) {
	c := newClient("", t.TempDir(), t.TempDir())
	c.conn = &acp.Conn{}
	old := session{sequence: 1, ConfigOptions: []option{{ID: "model", CurrentValue: "old"}}}
	c.sessions = map[string]session{"dsh:1": old}
	ev := acp.Message{Sequence: 3, Method: "session/update", Params: json.RawMessage(`{"sessionId":"1","update":{"sessionUpdate":"config_option_update","configOptions":[{"id":"model","currentValue":"new","options":[{"name":"New","value":"new"}]},{"id":"reasoning_effort","currentValue":"high","options":[{"value":"high"}]}]}}`)}
	c.handle(&acp.Conn{}, ev)
	if got := c.sessionOption("dsh:1", "model").CurrentValue; got != "old" {
		t.Fatal("accepted stale connection", got)
	}
	c.op.Lock() // the reader must process notifications even while an RPC waits
	c.handle(c.conn, ev)
	c.op.Unlock()
	old.sequence = 2 // an earlier RPC response handled after the notification
	c.setSessionOptions("dsh:1", old)
	if got := c.sessionOption("dsh:1", "model").CurrentValue; got != "new" {
		t.Fatal("stale model", got)
	}
	models, _ := c.ListModels(t.Context())
	if len(models) != 1 || models[0].Model != "new" || models[0].DefaultEffort != "high" {
		t.Fatal(models)
	}
	if err := c.configure(t.Context(), "dsh:1", "1", codex.TurnOptions{Model: "new", Effort: "high"}); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 100 {
			c.handle(c.conn, ev)
		}
	}()
	for range 100 {
		c.sessionOption("dsh:1", "model")
		c.ListModels(t.Context())
	}
	<-done
}
