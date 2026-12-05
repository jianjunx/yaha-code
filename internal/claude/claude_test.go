package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-codex/internal/codex"
)

func TestEncodeProjectDir(t *testing.T) {
	if got := encodeProjectDir("/Users/jj/Documents/projects/my-codex"); got != "-Users-jj-Documents-projects-my-codex" {
		t.Errorf("plain path = %q", got)
	}
	// The CLI resolves symlinks before naming its folder, so a path behind
	// a link has to land in the resolved folder too.
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	realResolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(strings.TrimRight(realResolved, "/"), "/", "-")
	if got := encodeProjectDir(link); got != want {
		t.Errorf("symlinked path = %q, want %q", got, want)
	}
}

func TestToolItemShapes(t *testing.T) {
	bash := block{ID: "toolu_1", Name: "Bash", Input: json.RawMessage(`{"command":"go test ./...","description":"run tests","cwd":"/repo"}`)}
	it := toolItem(bash)
	if it == nil || it.Kind != codex.KindCommand || it.Command != "go test ./..." || it.CWD != "/repo" {
		t.Fatalf("bash item = %+v", it)
	}

	edit := block{ID: "toolu_2", Name: "Edit", Input: json.RawMessage(`{"file_path":"a.go","old_string":"one","new_string":"two"}`)}
	it = toolItem(edit)
	if it == nil || it.Kind != codex.KindFileChange || len(it.Changes) != 1 || it.Changes[0].Path != "a.go" {
		t.Fatalf("edit item = %+v", it)
	}
	if !strings.Contains(it.Changes[0].Diff, "-one") || !strings.Contains(it.Changes[0].Diff, "+two") {
		t.Fatalf("diff = %q", it.Changes[0].Diff)
	}

	read := block{ID: "toolu_3", Name: "Read", Input: json.RawMessage(`{"file_path":"a.go"}`)}
	it = toolItem(read)
	if it == nil || it.Kind != codex.KindMCPTool || it.Tool != "Read" {
		t.Fatalf("read item = %+v", it)
	}
	if !strings.Contains(it.Args, "a.go") {
		t.Fatalf("args = %q", it.Args)
	}
}

func TestItemJSONMatchesParseItem(t *testing.T) {
	it := &codex.Item{ID: "toolu_1", Kind: codex.KindCommand, Command: "ls", CWD: "/repo", Status: "inProgress"}
	raw, err := json.Marshal(itemJSON(it))
	if err != nil {
		t.Fatal(err)
	}
	parsed := codex.ParseItem(raw)
	if parsed == nil || parsed.Kind != codex.KindCommand || parsed.Command != "ls" {
		t.Fatalf("parse back = %+v from %s", parsed, raw)
	}

	reason := reasoningItem("msg:thinking")
	reason.Detail = []string{"because"}
	raw, _ = json.Marshal(itemJSON(reason))
	parsed = codex.ParseItem(raw)
	if parsed == nil || parsed.Kind != codex.KindReasoning || len(parsed.Detail) != 1 {
		t.Fatalf("reasoning parse back = %+v from %s", parsed, raw)
	}
}

func TestControlResponse(t *testing.T) {
	allow := controlResponse("req_1", controlReply{behavior: "allow"}, json.RawMessage(`{"command":"ls"}`))
	body, _ := json.Marshal(allow)
	if !strings.Contains(string(body), `"behavior":"allow"`) || !strings.Contains(string(body), `"updatedInput":{"command":"ls"}`) {
		t.Fatalf("allow = %s", body)
	}
	deny := controlResponse("req_1", controlReply{behavior: "deny", message: "no"}, nil)
	body, _ = json.Marshal(deny)
	if !strings.Contains(string(body), `"behavior":"deny"`) || !strings.Contains(string(body), `"message":"no"`) {
		t.Fatalf("deny = %s", body)
	}
}

func TestApprovalShapes(t *testing.T) {
	req := canUseTool{ToolName: "Bash", Input: json.RawMessage(`{"command":["git","status"],"description":"check"}`)}
	if got := approvalMethod(req.ToolName); got != "item/commandExecution/requestApproval" {
		t.Fatalf("method = %s", got)
	}
	params := approvalParams("thread", req)
	var p struct {
		Command            string   `json:"command"`
		Reason             string   `json:"reason"`
		AvailableDecisions []string `json:"availableDecisions"`
	}
	_ = json.Unmarshal(params, &p)
	if p.Command != "git status" || len(p.AvailableDecisions) != 4 {
		t.Fatalf("params = %s", params)
	}

	edit := canUseTool{ToolName: "Edit", Input: json.RawMessage(`{"file_path":"a.go"}`)}
	if got := approvalMethod(edit.ToolName); got != "item/fileChange/requestApproval" {
		t.Fatalf("method = %s", got)
	}
}

func TestClaudeModelKeepsOnlyItsOwn(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"sonnet", "sonnet"},
		{"opus", "opus"},
		{"haiku", "haiku"},
		{"claude-sonnet-4-5", "claude-sonnet-4-5"},
		{"gpt-6.1-terra", ""},
		{"spark-x2.6", ""},
	}
	for _, c := range cases {
		if got := claudeModel(c.in); got != c.want {
			t.Errorf("claudeModel(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPermissionModeMapping(t *testing.T) {
	cases := []struct {
		opts codex.ThreadOptions
		want string
	}{
		{codex.ThreadOptions{Approval: "on-request", Reviewer: "user", Sandbox: "workspace-write"}, "default"},
		{codex.ThreadOptions{Approval: "on-request", Reviewer: "auto_review"}, "acceptEdits"},
		{codex.ThreadOptions{Approval: "never", Sandbox: "danger-full-access"}, "bypassPermissions"},
		{codex.ThreadOptions{Permission: "plan"}, "plan"},
		{codex.ThreadOptions{Permission: "acceptEdits"}, "acceptEdits"},
		{codex.ThreadOptions{Permission: "bogus", Approval: "on-request", Reviewer: "user"}, "default"},
	}
	for _, c := range cases {
		if got := claudePermissionMode(c.opts); got != c.want {
			t.Errorf("mode(%+v) = %q, want %q", c.opts, got, c.want)
		}
	}
}

// The hidden stdio flag is what makes the CLI ask this process at all: with
// just --permission-prompts host it denies on its own and the page never sees
// an approval.
func TestArgsRouteAsksToTheHost(t *testing.T) {
	p := &sessionProc{threadID: "id", resume: false, opts: codex.ThreadOptions{Approval: "on-request", Sandbox: "workspace-write"}}
	args := p.args()
	joined := strings.Join(args, " ")
	for _, want := range []string{"--permission-prompt-tool=stdio", "--permission-mode default", "--permission-prompts host"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args missing %q: %v", want, args)
		}
	}
}

// TestReadTranscript builds the history from a transcript shaped like the
// CLI writes, so a reopened conversation draws the same items as a live one.
func TestReadTranscript(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "11111111-2222-3333-4444-555555555555.jsonl")
	lines := []string{
		`{"type":"user","uuid":"u1","sessionId":"s","cwd":"/repo","timestamp":"2026-12-05T10:00:00Z","message":{"role":"user","content":[{"type":"text","text":"Run the tests"}]}}`,
		`{"type":"assistant","uuid":"a1","sessionId":"s","timestamp":"2026-12-05T10:00:01Z","message":{"role":"assistant","model":"claude-sonnet","content":[{"type":"thinking","thinking":"plan it"},{"type":"text","text":"Running now"},{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"go test ./..."}}]}}`,
		`{"type":"user","uuid":"r1","sessionId":"s","timestamp":"2026-12-05T10:00:03Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":[{"type":"text","text":"ok"}]}]}}`,
		`{"type":"assistant","uuid":"a2","sessionId":"s","timestamp":"2026-12-05T10:00:04Z","message":{"role":"assistant","model":"claude-sonnet","content":[{"type":"text","text":"All tests pass"}]}}`,
		`{"type":"summary","summary":"test run","leafUuid":"a2"}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	info, turns, err := readTranscript(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 1 {
		t.Fatalf("turns = %d, want 1", len(turns))
	}
	turn := turns[0]
	if turn.Status != "completed" || turn.ID != "u1" {
		t.Fatalf("turn = %+v", turn)
	}
	if len(turn.Items) != 5 {
		t.Fatalf("items = %d: %+v", len(turn.Items), turn.Items)
	}
	var cmd *codex.Item
	for _, it := range turn.Items {
		if it.Kind == codex.KindCommand {
			cmd = it
		}
	}
	if cmd == nil || cmd.Output != "ok" || cmd.Status != "completed" {
		t.Fatalf("command item = %+v", cmd)
	}
	if info.CWD != "/repo" || info.Model != "claude-sonnet" || info.Preview != "Run the tests" {
		t.Fatalf("info = %+v", info)
	}
	if info.Name != "test run" {
		t.Fatalf("name = %q", info.Name)
	}
	if !info.UpdatedAt.After(time.Time{}) && info.UpdatedAt.IsZero() {
		t.Fatal("updated time missing")
	}
}

func TestStreamDeltaHandling(t *testing.T) {
	var got []string
	c := &Client{notify: func(method string, params json.RawMessage) {
		got = append(got, method)
	}}
	p := &sessionProc{threadID: "t", turn: "turn", tools: map[string]*toolState{}, msgs: map[string]*msgState{}, items: map[string]*codex.Item{}}
	start, _ := json.Marshal(map[string]any{
		"type": "stream_event",
		"event": map[string]any{
			"type": "content_block_start", "index": 0,
			"content_block": map[string]any{"type": "text"},
		},
		"api_message_id": "msg_1",
	})
	var ev event
	if err := json.Unmarshal(start, &ev); err != nil {
		t.Fatal(err)
	}
	c.handleStream(p, ev)

	delta, _ := json.Marshal(map[string]any{
		"type": "stream_event",
		"event": map[string]any{
			"type": "content_block_delta", "index": 0,
			"delta": map[string]any{"type": "text_delta", "text": "hi"},
		},
		"api_message_id": "msg_1",
	})
	_ = json.Unmarshal(delta, &ev)
	c.handleStream(p, ev)

	if len(got) != 2 || got[0] != "item/started" || got[1] != "item/agentMessage/delta" {
		t.Fatalf("notifications = %v", got)
	}
}
