package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// TestMain lets the test binary act as a fake app-server when re-executed.
func TestMain(m *testing.M) {
	if os.Getenv("MYCODEX_FAKE_SERVER") == "1" {
		fakeServer()
		return
	}
	os.Exit(m.Run())
}

func fakeServer() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64<<10), 8<<20)
	out := bufio.NewWriter(os.Stdout)
	send := func(v any) {
		b, _ := json.Marshal(v)
		out.Write(b)
		out.WriteByte('\n')
		out.Flush()
	}
	notify := func(method string, params any) {
		send(map[string]any{"method": method, "params": params})
	}
	for in.Scan() {
		var msg struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(in.Bytes(), &msg); err != nil {
			continue
		}
		switch msg.Method {
		case "initialize":
			send(map[string]any{"id": *msg.ID, "result": map[string]any{
				"userAgent": "fake", "platformFamily": "unix", "platformOs": "macos",
			}})
		case "thread/prediction/request":
			var params map[string]string
			_ = json.Unmarshal(msg.Params, &params)
			if params["threadId"] != "chat" || params["sourceTurnId"] != "turn" {
				send(map[string]any{"id": *msg.ID, "error": map[string]any{"code": -32602, "message": "invalid prediction IDs"}})
				continue
			}
			send(map[string]any{"id": *msg.ID, "result": map[string]any{}})
			notify("thread/prediction/updated", map[string]any{"threadId": "chat", "sourceTurnId": "turn", "result": map[string]string{"type": "completed", "text": "try it"}})
		case "thread/list":
			send(map[string]any{"id": *msg.ID, "result": map[string]any{"data": []any{
				map[string]any{"id": "same-id", "name": "Same title", "updatedAt": 300},
				map[string]any{"id": "same-id", "name": "Old title", "updatedAt": 200},
				map[string]any{"id": "other-id", "name": "Same title", "updatedAt": 100},
			}}})
		case "thread/start":
			send(map[string]any{"id": *msg.ID, "result": map[string]any{
				"thread": map[string]any{
					"id": "thr_1", "sessionId": "thr_1", "preview": "hello",
					"cwd": "/tmp/project", "createdAt": 1700000000, "updatedAt": 1700000000,
					"status":  map[string]any{"type": "idle"},
					"gitInfo": map[string]any{"branch": "main"},
				},
			}})
			notify("thread/started", map[string]any{"thread": map[string]any{"id": "thr_1"}})
		case "thread/resume":
			send(map[string]any{"id": *msg.ID, "error": map[string]any{
				"code": -32600, "message": "thread locked already has an active writer",
			}})
		case "thread/read":
			send(map[string]any{"id": *msg.ID, "result": map[string]any{
				"thread": map[string]any{"id": "locked"},
			}})
		case "thread/turns/list":
			send(map[string]any{"id": *msg.ID, "result": map[string]any{
				"data": []any{map[string]any{
					"id": "saved-turn", "status": "completed", "items": []any{
						map[string]any{"id": "saved-item", "type": "agentMessage", "text": "Saved reply"},
					},
				}},
			}})
		case "turn/start":
			var turn struct {
				ApprovalPolicy, ApprovalsReviewer, ServiceTierForTurn string
				SandboxPolicy                                         struct{ Type string }
				Input                                                 []struct{ Type, Path string }
			}
			if err := json.Unmarshal(msg.Params, &turn); err != nil ||
				turn.ServiceTierForTurn != "priority" || turn.ApprovalPolicy != "on-request" || turn.ApprovalsReviewer != "auto_review" ||
				turn.SandboxPolicy.Type != "workspaceWrite" || len(turn.Input) != 2 ||
				turn.Input[1].Type != "localImage" || turn.Input[1].Path != "/tmp/paste.png" {
				send(map[string]any{"id": *msg.ID, "error": map[string]any{"code": -32602, "message": "invalid turn configuration"}})
				continue
			}
			send(map[string]any{"id": *msg.ID, "result": map[string]any{
				"turn": map[string]any{"id": "turn_1", "status": "inProgress"},
			}})
			go func() {
				time.Sleep(10 * time.Millisecond)
				notify("turn/started", map[string]any{"threadId": "thr_1", "turn": map[string]any{"id": "turn_1"}})
				notify("item/started", map[string]any{
					"threadId": "thr_1", "turnId": "turn_1",
					"item": map[string]any{"type": "agentMessage", "id": "item_1", "text": ""},
				})
				notify("item/agentMessage/delta", map[string]any{
					"threadId": "thr_1", "turnId": "turn_1", "itemId": "item_1", "delta": "Hi ",
				})
				notify("item/agentMessage/delta", map[string]any{
					"threadId": "thr_1", "turnId": "turn_1", "itemId": "item_1", "delta": "there",
				})
				// An approval request the client must answer.
				send(map[string]any{"id": 900, "method": "item/commandExecution/requestApproval", "params": map[string]any{
					"threadId": "thr_1", "turnId": "turn_1", "itemId": "cmd_1",
					"command": "rm -rf build", "kind": "command",
				}})
				if d := <-approved; d != `"accept"` {
					os.Exit(3)
				}
				notify("serverRequest/resolved", map[string]any{"threadId": "thr_1", "requestId": 900})
				notify("item/completed", map[string]any{
					"threadId": "thr_1", "turnId": "turn_1",
					"item": map[string]any{
						"type": "commandExecution", "id": "cmd_1", "command": "rm -rf build",
						"cwd": "/tmp/project", "status": "completed", "exitCode": 0,
						"aggregatedOutput": "done\n", "durationMs": 1200,
					},
				})
				notify("turn/completed", map[string]any{
					"threadId": "thr_1",
					"turn":     map[string]any{"id": "turn_1", "status": "completed", "items": []any{}},
				})
			}()
		case "turn/interrupt":
			send(map[string]any{"id": *msg.ID, "result": map[string]any{}})
		case "account/rateLimits/read":
			send(map[string]any{"id": *msg.ID, "result": map[string]any{"rateLimits": map[string]any{
				"primary":   map[string]any{"usedPercent": 28, "windowDurationMins": 300, "resetsAt": 1800000000},
				"secondary": map[string]any{"usedPercent": 41, "windowDurationMins": 10080},
			}}})
		case "config/read":
			send(map[string]any{"id": *msg.ID, "result": map[string]any{"config": map[string]any{"service_tier": "priority"}}})
		case "model/list":
			send(map[string]any{"id": *msg.ID, "result": map[string]any{"data": []any{
				map[string]any{"id": "m1", "model": "gpt-test", "displayName": "GPT Test", "isDefault": true,
					"serviceTiers": []any{map[string]string{"id": "priority", "name": "Fast"}}},
			}}})
		default:
			if msg.ID != nil {
				if msg.Method == "" {
					// a response to our approval request
					select {
					case approved <- string(msg.Result):
					default:
					}
					continue
				}
				send(map[string]any{"id": *msg.ID, "result": map[string]any{}})
			}
		}
	}
}

var approved = make(chan string, 1)

func TestReadRateLimitsUnwrapsSnapshot(t *testing.T) {
	t.Setenv("MYCODEX_FAKE_SERVER", "1")
	c, err := Start(Options{Path: os.Args[0]})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	limits, err := c.ReadRateLimits(ctx)
	if err != nil || limits.Primary == nil || limits.Secondary == nil {
		t.Fatalf("missing usage snapshot: %+v, err=%v", limits, err)
	}
	if limits.Primary.UsedPercent != 28 || limits.Primary.WindowDur != 300 || limits.Primary.ResetsAt != 1800000000 || limits.Secondary.UsedPercent != 41 {
		t.Fatalf("incorrect usage windows: %+v %+v", limits.Primary, limits.Secondary)
	}
}

func TestClientLifecycle(t *testing.T) {
	t.Setenv("MYCODEX_FAKE_SERVER", "1")
	c, err := Start(Options{Path: os.Args[0]})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer c.Close()

	var gotMu sync.Mutex
	var got []string
	events := make(chan string, 64)
	deltas := make(chan string, 2)
	approvals := make(chan ServerRequest, 1)
	c.Notify = func(method string, params json.RawMessage) {
		gotMu.Lock()
		got = append(got, method)
		gotMu.Unlock()
		events <- method
		if method == "item/agentMessage/delta" {
			var p struct {
				Delta string `json:"delta"`
			}
			if json.Unmarshal(params, &p) == nil {
				deltas <- p.Delta
			}
		}
	}
	c.Request = func(req ServerRequest) {
		approvals <- req
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := c.Initialize(ctx, ClientInfo{Name: "test"}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	thread, err := c.StartThread(ctx, ThreadOptions{CWD: "/tmp/project"})
	if err != nil {
		t.Fatalf("start thread: %v", err)
	}
	if thread.ID != "thr_1" || thread.Branch != "main" {
		t.Fatalf("unexpected thread: %+v", thread)
	}

	turnID, err := c.StartTurn(ctx, thread.ID, "hello", TurnOptions{
		ServiceTierForTurn: "priority", Approval: "on-request", Reviewer: "auto_review", Sandbox: "workspace-write", Images: []string{"/tmp/paste.png"},
	})
	if err != nil {
		t.Fatalf("start turn: %v", err)
	}
	if turnID != "turn_1" {
		t.Fatalf("turn id = %q", turnID)
	}
	select {
	case req := <-approvals:
		if req.Method != "item/commandExecution/requestApproval" {
			t.Fatalf("approval method = %s", req.Method)
		}
		for _, want := range []string{"Hi ", "there"} {
			select {
			case delta := <-deltas:
				if delta != want {
					t.Fatalf("live delta = %q, want %q", delta, want)
				}
			default:
				t.Fatalf("missing live delta %q before approval and turn completion", want)
			}
		}
		if err := c.Respond(req.ID, "accept"); err != nil {
			t.Fatalf("respond: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no approval request")
	}
	waitFor := func(want string) {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case m := <-events:
				if m == want {
					return
				}
			case <-deadline:
				t.Fatalf("no %q; saw %v", want, got)
			}
		}
	}
	waitFor("turn/completed")
	gotMu.Lock()
	n := len(got)
	gotMu.Unlock()
	if n < 5 {
		t.Fatalf("too few notifications: %d", n)
	}

	models, err := c.ListModels(ctx)
	if err != nil {
		t.Fatalf("models: %v", err)
	}
	if len(models) != 1 || models[0].DisplayName != "GPT Test" || models[0].FastTier() != "priority" {
		t.Fatalf("models = %+v", models)
	}
	if cfg, err := c.ReadConfig(ctx); err != nil || cfg.ServiceTier != "priority" {
		t.Fatalf("config = %+v, %v", cfg, err)
	}
}

func TestParseItem(t *testing.T) {
	raw := json.RawMessage(`{"type":"commandExecution","id":"c1","command":"go test ./...","cwd":"/tmp/x","status":"completed","aggregatedOutput":"ok\n","exitCode":0,"durationMs":2500}`)
	it := ParseItem(raw)
	if it == nil || it.Kind != KindCommand || it.Command != "go test ./..." || it.Duration != 2500*time.Millisecond {
		t.Fatalf("parsed = %+v", it)
	}
	if got := it.Title(); got != "go test ./..." {
		t.Fatalf("title = %q", got)
	}

	raw = json.RawMessage(`{"type":"userMessage","id":"u1","content":[{"type":"text","text":"hi"}]}`)
	it = ParseItem(raw)
	if it.Text != "hi" {
		t.Fatalf("user text = %q", it.Text)
	}

	raw = json.RawMessage(`{"type":"fileChange","id":"f1","changes":[{"path":"/tmp/x/a.go","kind":"update","diff":"@@\n+one\n-two\n"}],"status":"completed"}`)
	it = ParseItem(raw)
	if len(it.Changes) != 1 || it.Changes[0].Additions() != 1 || it.Changes[0].Deletions() != 1 {
		t.Fatalf("change = %+v", it.Changes)
	}
	if got := it.Changes[0].RelativePath("/tmp/x"); got != "a.go" {
		t.Fatalf("relative = %q", got)
	}

	it = &Item{Kind: KindReasoning}
	it.AppendDelta("reasoning", "a", 0)
	it.AppendDelta("reasoning", "b", 1)
	if fmt.Sprint(it.Summary) != "[a b]" {
		t.Fatalf("summary = %v", it.Summary)
	}
}

func TestParseTurnHistoryKeepsFoldMetadata(t *testing.T) {
	var raw []rawTurn
	err := json.Unmarshal([]byte(`[{
		"id":"turn-1","status":"completed","startedAt":1700000000,"completedAt":1700000334,
		"items":[{"id":"answer","type":"agentMessage","phase":"final_answer","text":"Done"}]
	}]`), &raw)
	if err != nil {
		t.Fatal(err)
	}
	turn := parseTurns(raw)[0]
	if turn.Duration != 334*time.Second || turn.StartedAt.Unix() != 1700000000 {
		t.Fatalf("unexpected timing: %+v", turn)
	}
	if len(turn.Items) != 1 || turn.Items[0].TurnID != turn.ID || turn.Items[0].Phase != "final_answer" {
		t.Fatalf("unexpected reply metadata: %+v", turn.Items)
	}
}

func TestOpenThreadWithActiveWriterLoadsHistory(t *testing.T) {
	t.Setenv("MYCODEX_FAKE_SERVER", "1")
	c, err := Start(Options{Path: os.Args[0]})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	info, turns, busy, err := c.OpenThread(ctx, "locked")
	if err != nil || !busy || info.ID != "locked" || len(turns) != 1 ||
		len(turns[0].Items) != 1 || turns[0].Items[0].Text != "Saved reply" {
		t.Fatalf("history fallback: thread=%q busy=%v turns=%+v err=%v", info.ID, busy, turns, err)
	}
}

func TestListThreadsKeepsNewestRecordForEachID(t *testing.T) {
	t.Setenv("MYCODEX_FAKE_SERVER", "1")
	c, err := Start(Options{Path: os.Args[0]})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	threads, err := c.ListThreads(ctx, false, 20)
	if err != nil || len(threads) != 2 || threads[0].ID != "same-id" ||
		threads[0].Name != "Same title" || threads[1].ID != "other-id" {
		t.Fatalf("unexpected thread list: %+v, err=%v", threads, err)
	}
}

func TestTurnInputIncludesDollarReferences(t *testing.T) {
	refs := []UserPart{{Type: "skill", Name: "review", Path: "/project/SKILL.md"}, {Type: "mention", Name: "sample", Path: "plugin://sample@local"}, {Type: "mention", Name: "files", Path: "app://files"}}
	input := turnInput("$review $sample $files", TurnOptions{References: refs})
	if len(input) != 4 {
		t.Fatalf("unexpected turn input size %d", len(input))
	}
	for i, ref := range refs {
		part := input[i+1]
		if part["type"] != ref.Type || part["name"] != ref.Name || part["path"] != ref.Path {
			t.Fatalf("invalid reference: %v", part)
		}
	}
}

func TestRequestPrediction(t *testing.T) {
	t.Setenv("MYCODEX_FAKE_SERVER", "1")
	c, err := Start(Options{Path: os.Args[0]})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	updated := make(chan struct{}, 1)
	c.Notify = func(method string, _ json.RawMessage) {
		if method == "thread/prediction/updated" {
			updated <- struct{}{}
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err = c.RequestPrediction(ctx, "chat", "turn"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-updated:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
