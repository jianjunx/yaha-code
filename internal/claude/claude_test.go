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
		// The model list offers whatever the CLI's settings pin, so picking
		// it has to keep working.
		{"spark-x2.6", "spark-x2.6"},
	}
	for i, c := range cases {
		configured := ""
		if i == len(cases)-1 {
			configured = "spark-x2.6"
		}
		if got := claudeModelWith(c.in, configured); got != c.want {
			t.Errorf("claudeModelWith(%q, %q) = %q, want %q", c.in, configured, got, c.want)
		}
	}
}

// A payload the engine cannot read must never let a tool run: the old code
// allowed anything it did not recognise, which turned "拒绝" into an approval
// for every tool that is not a shell command or an edit.
func TestDecisionOfIsFailClosed(t *testing.T) {
	cases := []struct {
		name       string
		result     any
		allow      bool
		forSession bool
	}{
		{"accept", map[string]any{"decision": "accept"}, true, false},
		{"acceptForSession", map[string]any{"decision": "acceptForSession"}, true, true},
		{"decline", map[string]any{"decision": "decline"}, false, false},
		{"cancel", map[string]any{"decision": "cancel"}, false, false},
		{"permissions shape", map[string]any{"permissions": json.RawMessage("{}"), "scope": "turn"}, false, false},
		{"unknown decision", map[string]any{"decision": "yolo"}, false, false},
		{"no decision", map[string]any{}, false, false},
		{"not a map", "accept", false, false},
		{"nil", nil, false, false},
	}
	for _, c := range cases {
		allow, forSession := decisionOf(c.result)
		if allow != c.allow || forSession != c.forSession {
			t.Errorf("%s: decisionOf = (%v, %v), want (%v, %v)", c.name, allow, forSession, c.allow, c.forSession)
		}
	}
}

// "本会话始终允许" has to mean the next ask of the same operation goes through
// without a card, and a different operation still asks.
func TestAcceptForSessionRemembersTheOperation(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	defer write.Close()
	p := &sessionProc{threadID: thread, stdin: write}
	c := &Client{
		procs:    map[string]*sessionProc{thread: p},
		controls: map[int64]pendingControl{},
		rules:    map[string][]sessionRule{},
	}
	c.controls[7] = pendingControl{
		requestID: "req_1", threadID: thread, toolName: "Bash",
		input: json.RawMessage(`{"command":"git status"}`),
	}
	if err := c.Respond(7, map[string]any{"decision": "acceptForSession"}); err != nil {
		t.Fatal(err)
	}
	rule := ruleFor("Bash", json.RawMessage(`{"command":"git status"}`))
	c.mu.Lock()
	known := c.allowedForSession(thread, rule)
	c.mu.Unlock()
	if !known {
		t.Fatal("the answered operation was not remembered")
	}
	if c.allowedForSession(thread, ruleFor("Bash", json.RawMessage(`{"command":"rm -rf /"}`))) {
		t.Fatal("a different command must not be covered")
	}

	// The next ask of the same operation is allowed without reaching the page.
	asked := false
	c.request = func(codex.ServerRequest) { asked = true }
	c.askPermission(p, "req_2", canUseTool{ToolName: "Bash", Input: json.RawMessage(`{"command":["git","status"]}`)})
	if asked {
		t.Fatal("a remembered operation still asked the page")
	}
	buf := make([]byte, 4096)
	n, _ := read.Read(buf)
	if !strings.Contains(string(buf[:n]), `"behavior":"allow"`) {
		t.Fatalf("auto-allow response = %s", buf[:n])
	}
}

const thread = "11111111-2222-3333-4444-555555555555"

// The permission mode and the effort are launch-time options for the CLI, so
// changing either has to make the running process unusable.
func TestUsableForComparesLaunchOptions(t *testing.T) {
	base := codex.TurnOptions{Model: "sonnet", Approval: "on-request", Sandbox: "workspace-write", Permission: "default", Effort: "medium"}
	p := &sessionProc{model: "sonnet", opts: codex.ThreadOptions{Approval: "on-request", Sandbox: "workspace-write", Permission: "default", Effort: "medium"}}
	if !p.usableFor(base) {
		t.Fatal("unchanged options should reuse the process")
	}
	for name, changed := range map[string]codex.TurnOptions{
		"permission": {Model: "sonnet", Approval: "on-request", Sandbox: "workspace-write", Permission: "plan", Effort: "medium"},
		"effort":     {Model: "sonnet", Approval: "on-request", Sandbox: "workspace-write", Permission: "default", Effort: "high"},
		"model":      {Model: "opus", Approval: "on-request", Sandbox: "workspace-write", Permission: "default", Effort: "medium"},
	} {
		if p.usableFor(changed) {
			t.Errorf("a changed %s must restart the process", name)
		}
	}
}

func TestSessionIDsAreValidated(t *testing.T) {
	if !validSessionID("11111111-2222-3333-4444-555555555555") {
		t.Fatal("a real session id was rejected")
	}
	for _, bad := range []string{"", "../../../../etc/passwd", "11111111-2222-3333-4444-55555555555", "1111111x-2222-3333-4444-555555555555"} {
		if validSessionID(bad) {
			t.Errorf("id %q was accepted", bad)
		}
		if _, err := transcriptPath(bad, "/tmp"); err == nil {
			t.Errorf("transcriptPath accepted %q", bad)
		}
	}
}

// A rename that lands just before the state file is first read must survive
// it: the first read fills the live state, and an unlocked fill would race
// with the rename and then overwrite it. Run with -race to see the race.
func TestFirstStateReadDoesNotRaceWithRenames(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	c := &Client{}
	// Written where this platform actually keeps the file, so the first
	// loadState really unmarshals instead of finding nothing to read.
	path := c.statePath()
	if path == "" {
		t.Skip("no config directory on this platform")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	seed := `{"names":{"on-disk":"from file"}}`
	if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 300; i++ {
			st := c.loadState()
			_ = st.Names["x"]
			_ = st.Archived["x"]
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 300; i++ {
			_ = c.SetThreadName(context.Background(), "x", "name")
		}
	}()
	wg.Wait()

	// Whatever the order, the rename happened after the file was read, so it
	// must not have been rolled back by that read.
	if got := c.loadState().Names["x"]; got != "name" {
		t.Fatalf("a rename was overwritten by the first state read: %q", got)
	}
}

func TestImageMediaTypeSniffsUnknownExtensions(t *testing.T) {
	if mt, err := imageMediaType("shot.jpg", nil); err != nil || mt != "image/jpeg" {
		t.Fatalf("jpeg = %q, %v", mt, err)
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 16)...)
	if mt, err := imageMediaType("shot.bin", png); err != nil || mt != "image/png" {
		t.Fatalf("sniffed png = %q, %v", mt, err)
	}
	if _, err := imageMediaType("notes.txt", []byte("just text")); err == nil {
		t.Fatal("a text file must be refused instead of sent as an image")
	}
}

// A tool the turn never finished would keep spinning on the page once the
// session's maps are dropped.
func TestResultClosesUnfinishedTools(t *testing.T) {
	var methods []string
	c := &Client{notify: func(method string, _ json.RawMessage) { methods = append(methods, method) }}
	item := &codex.Item{ID: "toolu_1", Kind: codex.KindCommand, Status: "inProgress"}
	p := &sessionProc{
		threadID: "t", turn: "turn",
		tools: map[string]*toolState{"toolu_1": {itemID: "toolu_1"}},
		msgs:  map[string]*msgState{},
		items: map[string]*codex.Item{"toolu_1": item},
	}
	c.handleResult(p, event{Type: "result", Subtype: "success"})
	if len(methods) != 2 || methods[0] != "item/completed" || methods[1] != "turn/completed" {
		t.Fatalf("notifications = %v", methods)
	}
	if item.Status != "failed" || !item.Complete {
		t.Fatalf("item = %+v", item)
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

// A skill's body is stored as a user entry (isMeta, with the tool call that
// produced it), because the model reads it as a user message. Nobody typed
// it, so it must not open a turn, become a bubble, or fill the preview.
func TestReadTranscriptSkipsInjectedMessages(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "22222222-3333-4444-5555-666666666666.jsonl")
	lines := []string{
		`{"type":"user","uuid":"u1","sessionId":"s","cwd":"/repo","timestamp":"2026-12-05T10:00:00Z","message":{"role":"user","content":[{"type":"text","text":"git status"}]}}`,
		`{"type":"assistant","uuid":"a1","sessionId":"s","timestamp":"2026-12-05T10:00:01Z","message":{"role":"assistant","model":"claude-sonnet","content":[{"type":"text","text":"看看仓库"},{"type":"tool_use","id":"toolu_skill","name":"Skill","input":{"skill":"claude-api"}}]}}`,
		`{"type":"user","uuid":"m1","isMeta":true,"sourceToolUseID":"toolu_skill","sessionId":"s","timestamp":"2026-12-05T10:00:02Z","message":{"role":"user","content":[{"type":"text","text":"Base directory for this skill: /tmp/skills\n\n## User Request\n\ntool search tool: which models support it"}]}}`,
		`{"type":"assistant","uuid":"a2","sessionId":"s","timestamp":"2026-12-05T10:00:03Z","message":{"role":"assistant","model":"claude-sonnet","content":[{"type":"text","text":"需要，而且取决于两方"}]}}`,
		`{"type":"user","uuid":"m2","sourceToolUseID":"toolu_1","sessionId":"s","timestamp":"2026-12-05T10:00:03Z","message":{"role":"user","content":[{"type":"text","text":"ok"}]}}`,
		`{"type":"user","uuid":"u2","sessionId":"s","timestamp":"2026-12-05T10:00:04Z","message":{"role":"user","content":[{"type":"text","text":"那网关呢"}]}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	info, turns, err := readTranscript(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 {
		t.Fatalf("turns = %d, want 2: %+v", len(turns), turns)
	}
	var users []string
	for _, turn := range turns {
		for _, it := range turn.Items {
			if it.Kind == codex.KindUserMessage {
				users = append(users, it.Text)
			}
		}
	}
	if len(users) != 2 || users[0] != "git status" || users[1] != "那网关呢" {
		t.Fatalf("user bubbles = %q", users)
	}
	// The answer after the injection belongs to the turn that asked for the
	// skill, not to a turn of its own, and no item carries the injected body.
	if turns[0].ID != "u1" || len(turns[0].Items) != 4 {
		t.Fatalf("first turn = %+v", turns[0])
	}
	for _, turn := range turns {
		for _, it := range turn.Items {
			if strings.Contains(it.Text, "Base directory for this skill") || strings.Contains(it.Text, "## User Request") {
				t.Fatalf("injected body leaked into %q: %q", it.Kind, it.Text)
			}
		}
	}
	if info.Preview != "git status" {
		t.Fatalf("preview = %q", info.Preview)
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

// Tool search is off by default, whatever the gateway: the CLI's late tool
// declarations break conversations on gateways that implement only half of
// the tool protocol, and no list decides which those are.
func TestLaunchEnvTurnsToolSearchOff(t *testing.T) {
	if got := launchEnvFor(nil, nil); len(got) != 1 || got[0] != "ENABLE_TOOL_SEARCH=false" {
		t.Fatalf("default environment = %v", got)
	}
	// An explicit setting from the caller always wins.
	explicit := []string{"ENABLE_TOOL_SEARCH=true"}
	if got := launchEnvFor(explicit, nil); len(got) != 1 || got[0] != "ENABLE_TOOL_SEARCH=true" {
		t.Fatalf("explicit setting = %v", got)
	}
	// So does one from the shell the app was started in: it is not this
	// layer's to overrule.
	if got := launchEnvFor(nil, []string{"ENABLE_TOOL_SEARCH=1"}); len(got) != 0 {
		t.Fatalf("inherited setting = %v", got)
	}
	// An empty one does not count: the CLI treats "" as unset and turns tool
	// search on, which is exactly what this has to prevent.
	if got := launchEnvFor([]string{"ENABLE_TOOL_SEARCH="}, nil); len(got) != 2 || got[1] != "ENABLE_TOOL_SEARCH=false" {
		t.Fatalf("empty setting = %v", got)
	}
	// The base environment must not be written into.
	base := []string{"FOO=bar"}
	if got := launchEnvFor(base, nil); len(got) != 2 || got[1] != "ENABLE_TOOL_SEARCH=false" {
		t.Fatalf("base = %v", got)
	}
	if len(base) != 1 {
		t.Fatalf("base environment was modified: %v", base)
	}
}

// Renaming and archiving can save at the same time; they share one temp
// file, so a half-written file must not be renamed into place.
func TestSaveStateSerialisesWriters(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ids := []string{
		"11111111-2222-3333-4444-555555555555",
		"66666666-7777-8888-9999-aaaaaaaaaaaa",
	}
	c := &Client{}
	var wg sync.WaitGroup
	errs := make(chan error, 200)
	report := func(err error) {
		if err != nil {
			select {
			case errs <- err:
			default:
			}
		}
	}
	for i := 0; i < 40; i++ {
		wg.Add(3)
		go func(i int) {
			defer wg.Done()
			report(c.SetThreadName(context.Background(), ids[0], "name"))
		}(i)
		go func() {
			defer wg.Done()
			report(c.ArchiveThread(context.Background(), ids[0], true))
		}()
		go func() {
			defer wg.Done()
			report(c.SetThreadName(context.Background(), ids[1], "other"))
		}()
	}
	wg.Wait()
	close(errs)
	// Interleaved writers would have one of them rename a temp file another
	// already moved, and that save would report it.
	for err := range errs {
		t.Fatalf("a concurrent save failed: %v", err)
	}

	// Every save wrote a whole document: the file still parses, and nothing a
	// writer recorded went missing.
	data, err := os.ReadFile(c.statePath())
	if err != nil {
		t.Fatalf("state file: %v", err)
	}
	var st localState
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatalf("a save left the file unreadable: %v\n%s", err, data)
	}
	if st.Names[ids[0]] != "name" || st.Names[ids[1]] != "other" {
		t.Fatalf("a rename was lost: %+v", st)
	}
	if !st.Archived[ids[0]] {
		t.Fatalf("archive lost: %+v", st)
	}
}

// A message the composer queued while a turn was running begins after that
// turn's result, when the turn id is already cleared. It must open a turn of
// its own, or its items land under an empty id the page cannot close.
func TestTurnOpensForAMessageNobodyStarted(t *testing.T) {
	var methods []string
	var opened []string
	c := &Client{notify: func(method string, params json.RawMessage) {
		methods = append(methods, method)
		if method != "turn/started" {
			return
		}
		var p struct {
			Turn struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		_ = json.Unmarshal(params, &p)
		opened = append(opened, p.Turn.ID)
	}}
	p := &sessionProc{threadID: "t", tools: map[string]*toolState{}, msgs: map[string]*msgState{}, items: map[string]*codex.Item{}}
	ev := event{Type: "assistant", UUID: "a1", Message: json.RawMessage(`{"role":"assistant","content":[{"type":"text","text":"hi"}]}`)}
	c.handleAssistant(p, ev)
	if len(opened) != 1 || p.turn == "" {
		t.Fatalf("opened = %v, turn = %q", opened, p.turn)
	}
	// A second message of the same turn does not open another one.
	c.handleAssistant(p, event{Type: "assistant", UUID: "a2", Message: json.RawMessage(`{"role":"assistant","content":[{"type":"text","text":"again"}]}`)})
	if len(opened) != 1 {
		t.Fatalf("turns opened = %v", opened)
	}
}

// An image in a tool result has nowhere to be drawn, so it is written to disk
// and named in the text instead of vanishing.
func TestToolOutputSavesImages(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	raw := json.RawMessage(`[{"type":"text","text":"截图："},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + png + `"}}]`)
	out := toolOutput(raw)
	if !strings.Contains(out, "图片已保存") {
		t.Fatalf("output = %q", out)
	}
	marker := "（图片已保存："
	start := strings.Index(out, marker) + len(marker)
	if start < len(marker) {
		t.Fatalf("no marker in %q", out)
	}
	path := strings.TrimSuffix(out[start:], "）")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("image not written: %v (%q)", err, path)
	}
	// The same picture twice does not write twice.
	out2 := toolOutput(raw)
	if out2 != out {
		t.Fatalf("second save = %q", out2)
	}
	// An unknown type is reported, not swallowed.
	bad := json.RawMessage(`[{"type":"image","source":{"type":"base64","media_type":"image/tiff","data":"AA=="}}]`)
	if got := toolOutput(bad); !strings.Contains(got, "未能保存") {
		t.Fatalf("unsupported image = %q", got)
	}
}

// An interrupted turn whose result never arrives must still end, or the page
// waits forever on a stop button that already did its work.
func TestInterruptClosesATurnTheCLIDidNot(t *testing.T) {
	grace := interruptGrace
	interruptGrace = 30 * time.Millisecond
	defer func() { interruptGrace = grace }()

	var completed map[string]any
	c := &Client{notify: func(method string, params json.RawMessage) {
		if method == "turn/completed" {
			_ = json.Unmarshal(params, &completed)
		}
	}}
	p := &sessionProc{
		threadID: "t", turn: "turn-1", exit: make(chan struct{}),
		tools: map[string]*toolState{"toolu_1": {itemID: "cmd"}},
		msgs:  map[string]*msgState{},
		items: map[string]*codex.Item{"cmd": {ID: "cmd", Kind: codex.KindCommand, Status: "inProgress"}},
	}
	c.expectTurnEnd(p, "turn-1")

	if p.turn != "" {
		t.Fatalf("turn still open: %q", p.turn)
	}
	turn, _ := completed["turn"].(map[string]any)
	if turn == nil || turn["status"] != "failed" {
		t.Fatalf("turn/completed = %+v", completed)
	}
	if p.items["cmd"] != nil || p.tools["toolu_1"] != nil {
		t.Fatal("the interrupted turn's items were kept")
	}
}

// The CLI's question tool blocks until it gets the answers, so allowing it
// with an untouched input would hand the model an empty form. The answers
// travel back on the control request instead.
func TestAskUserQuestionCarriesTheAnswers(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	defer write.Close()
	p := &sessionProc{threadID: thread, stdin: write}
	c := &Client{procs: map[string]*sessionProc{thread: p}, controls: map[int64]pendingControl{}}
	var got codex.ServerRequest
	c.request = func(req codex.ServerRequest) { got = req }

	c.askPermission(p, "req_q", canUseTool{ToolName: "AskUserQuestion", Input: json.RawMessage(
		`{"questions":[{"question":"用哪个库？","header":"库","multiSelect":false,"options":[{"label":"fmt","description":"标准库"},{"label":"x","description":"y"}]}]}`)})
	if got.Method != "item/tool/requestUserInput" {
		t.Fatalf("method = %q", got.Method)
	}
	var params struct {
		ThreadID  string `json:"threadId"`
		Questions []struct {
			ID       string `json:"id"`
			Question string `json:"question"`
			Header   string `json:"header"`
			Options  []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
		} `json:"questions"`
	}
	if err := json.Unmarshal(got.Params, &params); err != nil {
		t.Fatal(err)
	}
	if params.ThreadID != thread || len(params.Questions) != 1 {
		t.Fatalf("params = %+v", params)
	}
	q := params.Questions[0]
	// The CLI matches answers by the question words, so that is the id.
	if q.ID != "用哪个库？" || q.Header != "库" || len(q.Options) != 2 || q.Options[0].Description != "标准库" {
		t.Fatalf("question = %+v", q)
	}

	if err := c.Respond(got.ID, map[string]any{"answers": map[string]map[string][]string{
		"用哪个库？": {"answers": {"fmt"}},
	}}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8192)
	n, _ := read.Read(buf)
	body := string(buf[:n])
	for _, want := range []string{`"behavior":"allow"`, `"answers"`, `"fmt"`, `"用哪个库？"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("response missing %q: %s", want, body)
		}
	}
	// The tool's own input is kept, answers included.
	if !strings.Contains(body, `"questions"`) {
		t.Fatalf("the input was dropped: %s", body)
	}
}

// A form nobody filled in is a refusal, not an empty answer.
func TestSkippedQuestionIsARefusal(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	defer write.Close()
	p := &sessionProc{threadID: thread, stdin: write}
	c := &Client{procs: map[string]*sessionProc{thread: p}, controls: map[int64]pendingControl{}}
	c.request = func(codex.ServerRequest) {}
	c.askPermission(p, "req_q", canUseTool{ToolName: "AskUserQuestion",
		Input: json.RawMessage(`{"questions":[{"question":"哪个？","header":"h","options":[{"label":"a","description":"A"}]}]}`)})
	if err := c.Respond(1, map[string]any{"answers": map[string]map[string][]string{}}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	n, _ := read.Read(buf)
	if !strings.Contains(string(buf[:n]), `"behavior":"deny"`) {
		t.Fatalf("empty form = %s", buf[:n])
	}
}

// A starting session says what it carries; the page needs that to fill the
// extension card and the $ picker.
func TestInitAnnouncesItsCatalog(t *testing.T) {
	var methods []string
	var payload json.RawMessage
	c := &Client{notify: func(method string, params json.RawMessage) {
		methods = append(methods, method)
		if method == "agent/catalog" {
			payload = params
		}
	}}
	p := &sessionProc{threadID: "t", tools: map[string]*toolState{}, items: map[string]*codex.Item{}}
	c.handleEvent(p, event{
		Type: "system", Subtype: "init", Model: "deepseek-flash", PermissionMode: "default",
		SlashCommands:         []string{"deep-research", "ponytail:ponytail"},
		Skills:                []string{"ponytail:ponytail"},
		Agents:                []string{"Explore", "Plan"},
		MCPServers:            []mcpInit{{Name: "context7", Status: "needs-auth", Source: "plugin"}},
		Plugins:               []pluginInit{{Name: "ponytail", Version: "1.2.3", Source: "ponytail@local"}},
		AdditionalDirectories: []string{"/tmp"},
	})
	if len(methods) != 1 || methods[0] != "agent/catalog" {
		t.Fatalf("notifications = %v", methods)
	}
	catalog := c.Catalog()
	if len(catalog.Commands) != 2 || catalog.Model != "deepseek-flash" || len(catalog.Agents) != 2 {
		t.Fatalf("catalog = %+v", catalog)
	}
	if len(catalog.MCPServers) != 1 || catalog.MCPServers[0].Status != "needs-auth" {
		t.Fatalf("mcp = %+v", catalog.MCPServers)
	}
	if len(catalog.Plugins) != 1 || catalog.Plugins[0].Version != "1.2.3" {
		t.Fatalf("plugins = %+v", catalog.Plugins)
	}
	var announced struct {
		ThreadID string  `json:"threadId"`
		Catalog  Catalog `json:"catalog"`
	}
	if err := json.Unmarshal(payload, &announced); err != nil {
		t.Fatal(err)
	}
	if announced.ThreadID != "t" || len(announced.Catalog.Skills) != 1 {
		t.Fatalf("announced = %+v", announced)
	}
}

// TodoWrite is the CLI's plan; it belongs in the plan card, not in a generic
// tool card, and one turn keeps one card.
func TestTodoWriteBecomesThePlan(t *testing.T) {
	it := toolItem(block{ID: "toolu_plan", Name: "TodoWrite", Input: json.RawMessage(
		`{"todos":[{"content":"读代码","status":"completed"},{"content":"跑测试","status":"in_progress","activeForm":"正在跑测试"}]}`)})
	if it == nil || it.Kind != codex.KindPlan || it.ID != "claude-plan" {
		t.Fatalf("item = %+v", it)
	}
	for _, want := range []string{"[x] 读代码", "[>] 跑测试（正在跑测试）"} {
		if !strings.Contains(it.Text, want) {
			t.Fatalf("plan missing %q: %q", want, it.Text)
		}
	}
	if empty := toolItem(block{ID: "toolu_plan2", Name: "TodoWrite", Input: json.RawMessage(`{"todos":[]}`)}); empty != nil {
		t.Fatalf("an empty plan made an item: %+v", empty)
	}
}

// A hook the CLI runs mid-turn is shown as it runs; the session-start ones
// run before any turn and stay out of the conversation.
func TestHooksShowInsideTheirTurn(t *testing.T) {
	var methods []string
	var status, text string
	c := &Client{notify: func(method string, params json.RawMessage) {
		methods = append(methods, method)
		var p struct {
			Item struct {
				Status    string `json:"status"`
				Text      string `json:"text"`
				Fragments []struct {
					Text string `json:"text"`
				} `json:"fragments"`
			} `json:"item"`
		}
		if json.Unmarshal(params, &p) == nil {
			status, text = p.Item.Status, p.Item.Text
			for _, fragment := range p.Item.Fragments {
				text += fragment.Text
			}
		}
	}}
	p := &sessionProc{threadID: "t", tools: map[string]*toolState{}, items: map[string]*codex.Item{}}
	c.handleEvent(p, event{Type: "system", Subtype: "hook_started", HookID: "h0", HookName: "SessionStart:startup"})
	if len(methods) != 0 {
		t.Fatalf("a startup hook opened something: %v", methods)
	}
	p.turn = "turn"
	c.handleEvent(p, event{Type: "system", Subtype: "hook_started", HookID: "h1", HookName: "PreToolUse:Bash"})
	if len(methods) != 1 || methods[0] != "item/started" || status != "inProgress" {
		t.Fatalf("started = %v %q", methods, status)
	}
	exit := 0
	c.handleEvent(p, event{Type: "system", Subtype: "hook_response", HookID: "h1",
		HookName: "PreToolUse:Bash", Outcome: "success", ExitCode: &exit, Output: "检查通过\n"})
	if methods[1] != "item/completed" || status != "completed" || !strings.Contains(text, "检查通过") {
		t.Fatalf("completed = %v %q %q", methods, status, text)
	}
}

// What a subagent says belongs to the tool that spawned it: there is no card
// for the subagent, and the tool's card is where a person looks for it.
func TestSubagentTextLandsOnItsTool(t *testing.T) {
	var methods []string
	c := &Client{notify: func(method string, _ json.RawMessage) { methods = append(methods, method) }}
	p := &sessionProc{threadID: "t", turn: "turn", tools: map[string]*toolState{}, msgs: map[string]*msgState{}, items: map[string]*codex.Item{}}
	parent := &codex.Item{ID: "item_task", Kind: codex.KindMCPTool, Tool: "Task"}
	p.tools["toolu_task"] = &toolState{itemID: "item_task"}
	p.items["item_task"] = parent
	c.handleEvent(p, event{Type: "assistant", ParentToolUseID: "toolu_task",
		Message: json.RawMessage(`{"id":"msg_2","content":[{"type":"text","text":"我先看一下目录。"}]}`)})
	if !strings.Contains(parent.Output, "我先看一下目录") {
		t.Fatalf("tool output = %q", parent.Output)
	}
	for _, method := range methods {
		if method == "item/completed" || method == "item/started" {
			t.Fatalf("a subagent message became its own item: %v", methods)
		}
	}
	// Its streamed deltas must not draw one either.
	before := len(methods)
	c.handleEvent(p, event{Type: "stream_event", ParentToolUseID: "toolu_task", APIMessageID: "msg_3",
		Event: json.RawMessage(`{"type":"content_block_start","index":0,"content_block":{"type":"text"}}`)})
	if len(methods) != before {
		t.Fatalf("a subagent's deltas made an item: %v", methods[before:])
	}
}

// A plan belongs to its turn: the next turn's plan is its own card, never an
// edit of the one above it.
func TestPlanCardBelongsToItsTurn(t *testing.T) {
	var ids []string
	c := &Client{notify: func(method string, params json.RawMessage) {
		if method != "item/started" {
			return
		}
		var p struct {
			Item struct{ ID string } `json:"item"`
		}
		if json.Unmarshal(params, &p) == nil {
			ids = append(ids, p.Item.ID)
		}
	}}
	p := &sessionProc{threadID: "t", turn: "turn-one", tools: map[string]*toolState{}, msgs: map[string]*msgState{}, items: map[string]*codex.Item{}}
	c.handleEvent(p, event{Type: "assistant",
		Message: json.RawMessage(`{"id":"msg_1","content":[{"type":"tool_use","id":"toolu_plan","name":"TodoWrite","input":{"todos":[{"content":"读代码","status":"in_progress"}]}}]}`)})
	if len(ids) != 1 || ids[0] != "claude-plan-turn-one" {
		t.Fatalf("plan ids = %v", ids)
	}
}

// The result of a tool that ran a subagent closes its narration; it must not
// erase what the subagent said along the way.
func TestSubagentResultKeepsTheNarration(t *testing.T) {
	var completed *codex.Item
	c := &Client{notify: func(method string, params json.RawMessage) {
		if method != "item/completed" {
			return
		}
		var p struct {
			Item json.RawMessage `json:"item"`
		}
		if json.Unmarshal(params, &p) == nil {
			completed = codex.ParseItem(p.Item)
		}
	}}
	p := &sessionProc{threadID: "t", turn: "turn", tools: map[string]*toolState{}, msgs: map[string]*msgState{}, items: map[string]*codex.Item{}}
	parent := &codex.Item{ID: "item_task", Kind: codex.KindMCPTool, Tool: "Task"}
	p.tools["toolu_task"] = &toolState{itemID: "item_task"}
	p.items["item_task"] = parent
	c.handleEvent(p, event{Type: "assistant", ParentToolUseID: "toolu_task",
		Message: json.RawMessage(`{"id":"msg_2","content":[{"type":"text","text":"我先看一下目录。"}]}`)})
	c.finishTool(p, block{Type: "tool_result", ToolUseID: "toolu_task", Content: json.RawMessage(`"最终报告"`)}, "turn")
	if completed == nil {
		t.Fatal("no completed item")
	}
	// The page reads a tool's output as its result, so that is where the
	// narration has to survive.
	for _, want := range []string{"我先看一下目录。", "最终报告"} {
		if !strings.Contains(completed.Result, want) {
			t.Fatalf("result missing %q: %q", want, completed.Result)
		}
	}
}

// A turn ends when it last did something, not when the next message
// arrives: a conversation left overnight and picked up in the morning did
// not take the hours in between, and the page shows that number.
func TestTranscriptTurnEndsAtItsLastEntry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "33333333-4444-5555-6666-777777777777.jsonl")
	lines := []string{
		`{"type":"user","uuid":"u1","sessionId":"s","cwd":"/repo","timestamp":"2026-12-05T14:00:00Z","message":{"role":"user","content":[{"type":"text","text":"git status"}]}}`,
		`{"type":"assistant","uuid":"a1","sessionId":"s","timestamp":"2026-12-05T14:03:00Z","message":{"role":"assistant","model":"claude-sonnet","content":[{"type":"text","text":"工作区干净"}]}}`,
		`{"type":"user","uuid":"u2","sessionId":"s","timestamp":"2026-12-06T01:36:00Z","message":{"role":"user","content":[{"type":"text","text":"那网关呢"}]}}`,
		`{"type":"assistant","uuid":"a2","sessionId":"s","timestamp":"2026-12-06T01:36:30Z","message":{"role":"assistant","model":"claude-sonnet","content":[{"type":"text","text":"取决于两方"}]}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, turns, err := readTranscript(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 {
		t.Fatalf("turns = %d", len(turns))
	}
	if turns[0].Duration != 3*time.Minute {
		t.Fatalf("first turn took %s, want 3m (not the idle night)", turns[0].Duration)
	}
	if turns[1].Duration != 30*time.Second {
		t.Fatalf("second turn took %s, want 30s", turns[1].Duration)
	}
}
