package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
)

// ErrClosed reports that the engine has been shut down.
var ErrClosed = errors.New("Claude Code 引擎已关闭")

// Options configures the engine.
type Options struct {
	// Path to the claude executable. Empty finds one.
	Path string
	// Dir is the working directory conversations start in.
	Dir string
	// Env adds environment variables on top of the current ones.
	Env []string
}

// Client is the Claude Code engine. One CLI process serves one conversation
// and stays up between turns, the way the Codex app-server stays up for all
// of them.
type Client struct {
	path string
	dir  string
	env  []string

	mu                  sync.Mutex
	preferences         agentapi.Preferences
	supportsSuggestions bool
	mcpConfig           string
	saveMu              sync.Mutex
	procs               map[string]*sessionProc
	settings            map[string]codex.ThreadOptions
	controls            map[int64]pendingControl
	rules               map[string][]sessionRule
	nextReq             atomic.Int64
	closed              bool

	notify  func(string, json.RawMessage)
	request func(codex.ServerRequest)
	logf    func(string)

	state     localState
	stateOnce sync.Once

	// catalog is what the last starting session said it carries, and
	// stderr is the tail of the last process that died.
	catalog Catalog
	stderr  string

	done chan struct{}
}

// Start builds an engine around the installed CLI. It does no work until the
// first turn, so a window that never picks Claude pays nothing for it.
func Start(opts Options) (agentapi.Backend, error) {
	path, err := findBinary(opts.Path)
	if err != nil {
		return nil, err
	}
	c := &Client{
		path:     path,
		dir:      opts.Dir,
		env:      opts.Env,
		procs:    map[string]*sessionProc{},
		settings: map[string]codex.ThreadOptions{},
		controls: map[int64]pendingControl{},
		rules:    map[string][]sessionRule{},
		done:     make(chan struct{}),
	}
	// Codex numbers its own server requests from 1, and the window matches
	// approvals by that number alone, so Claude's ids start far above the
	// range Codex can reach.
	c.nextReq.Store(approvalIDBase)
	return c, nil
}

// approvalIDBase keeps Claude's synthetic request ids out of Codex's range.
const approvalIDBase = int64(1) << 40

func (c *Client) Kind() agentapi.Kind { return agentapi.KindClaude }
func (c *Client) Label() string       { return "Claude Code" }

func (c *Client) SetHooks(notify func(string, json.RawMessage), request func(codex.ServerRequest), logf func(string)) {
	c.mu.Lock()
	c.notify, c.request, c.logf = notify, request, logf
	c.mu.Unlock()
}

func (c *Client) Initialize(ctx context.Context, info codex.ClientInfo) error {
	if Version(c.path) == "" {
		return errors.New("Claude Code CLI 无法运行：" + c.path)
	}
	// Older CLIs reject an unknown launch flag and would fail the entire turn.
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	help, _ := exec.CommandContext(probe, c.path, "--help").Output()
	c.mu.Lock()
	c.supportsSuggestions = strings.Contains(string(help), "--prompt-suggestions")
	c.mu.Unlock()
	return nil
}

func (c *Client) BinaryPath() string { return c.path }

// Stderr is the tail of the last CLI process's error output. A process that
// exits cleanly leaves it alone, so the last real complaint survives.
func (c *Client) Stderr() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stderr
}

func (c *Client) Done() <-chan struct{} { return c.done }

// Close stops every conversation's process.
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	procs := c.procs
	c.procs = map[string]*sessionProc{}
	close(c.done)
	c.mu.Unlock()
	for _, p := range procs {
		p.stop()
	}
	return nil
}

// Call answers the Codex-only requests with an honest refusal.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	return fmt.Errorf("%w: %s", ErrNotSupported, method)
}

// ---------------------------------------------------------------------------
// Threads

// ListThreads reads Claude's transcripts, newest first. Archived
// conversations are kept out of the live list.
func (c *Client) ListThreads(ctx context.Context, archived bool, limit int) ([]codex.SessionInfo, error) {
	if limit <= 0 {
		limit = 60
	}
	st := c.loadState()
	out := make([]codex.SessionInfo, 0, limit)
	for _, f := range transcripts() {
		if st.Archived[f.ID] != archived {
			continue
		}
		info, err := readTranscriptInfo(f.Path)
		if err != nil || info.ID == "" {
			continue
		}
		info.Agent = string(agentapi.KindClaude)
		if name := st.Names[f.ID]; name != "" {
			info.Name = name
		}
		out = append(out, info)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// StartThread reserves a session id; the CLI starts with the first turn.
func (c *Client) StartThread(ctx context.Context, opts codex.ThreadOptions) (codex.SessionInfo, error) {
	opts.Model = c.selectedModel(opts.Model)
	id := newUUID()
	if opts.CWD == "" {
		opts.CWD = c.dir
	}
	c.mu.Lock()
	c.settings[id] = opts
	c.mu.Unlock()
	now := time.Now()
	return codex.SessionInfo{
		ID: id, SessionID: id, CWD: opts.CWD, Model: opts.Model,
		Status: "idle", Agent: string(agentapi.KindClaude),
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

// ResumeThread opens a stored conversation and its history.
func (c *Client) ResumeThread(ctx context.Context, id string, opts codex.ResumeOptions) (codex.SessionInfo, []codex.Turn, error) {
	path, err := c.locate(id)
	if err != nil {
		return codex.SessionInfo{}, nil, err
	}
	info, turns, err := readTranscript(path)
	if err != nil {
		return codex.SessionInfo{}, nil, err
	}
	info.Agent = string(agentapi.KindClaude)
	if name := c.loadState().Names[id]; name != "" {
		info.Name = name
	}
	c.mu.Lock()
	stage := c.settings[id]
	stage.CWD = firstNonEmpty(info.CWD, stage.CWD)
	c.settings[id] = stage
	c.mu.Unlock()
	return info, turns, nil
}

// locate finds a conversation's transcript: where its recorded working
// directory says, or anywhere under the projects root when that folder no
// longer matches — a project opened through a link, or a cwd recorded before
// it moved.
func (c *Client) locate(threadID string) (string, error) {
	cwd, ok := c.sessionCWD(threadID)
	if !ok {
		cwd = c.dir
	}
	path, err := transcriptPath(threadID, cwd)
	if err == nil {
		if _, statErr := os.Stat(path); statErr == nil {
			return path, nil
		}
	}
	if found, ok := findTranscript(threadID); ok {
		return found, nil
	}
	if err != nil {
		return "", err
	}
	return path, nil
}

// OpenThread is ResumeThread: Claude has no writer lock to report.
func (c *Client) OpenThread(ctx context.Context, id string) (codex.SessionInfo, []codex.Turn, bool, error) {
	info, turns, err := c.ResumeThread(ctx, id, codex.ResumeOptions{})
	return info, turns, false, err
}

// ListTurns re-reads a conversation's transcript.
func (c *Client) ListTurns(ctx context.Context, threadID string, limit int) ([]codex.Turn, error) {
	path, err := c.locate(threadID)
	if err != nil {
		return nil, err
	}
	_, turns, err := readTranscript(path)
	if err != nil {
		return nil, err
	}
	return turns, nil
}

// SetThreadName keeps a local name; the CLI has no rename request.
func (c *Client) SetThreadName(ctx context.Context, threadID, name string) error {
	c.mu.Lock()
	if c.state.Names == nil {
		c.state.Names = map[string]string{}
	}
	c.state.Names[threadID] = name
	c.mu.Unlock()
	return c.saveState()
}

// ArchiveThread hides or restores a conversation in the sidebar without
// touching the transcript the CLI keeps.
func (c *Client) ArchiveThread(ctx context.Context, threadID string, archived bool) error {
	c.mu.Lock()
	if c.state.Archived == nil {
		c.state.Archived = map[string]bool{}
	}
	if archived {
		c.state.Archived[threadID] = true
	} else {
		delete(c.state.Archived, threadID)
	}
	c.mu.Unlock()
	return c.saveState()
}

// DeleteThread moves the transcript aside. Unlinking it outright would be
// the one action this app cannot undo, so the file is renamed and kept.
func (c *Client) DeleteThread(ctx context.Context, threadID string) error {
	path, err := c.locate(threadID)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			c.forgetThread(threadID)
			return nil
		}
		return err
	}
	c.mu.Lock()
	p := c.procs[threadID]
	delete(c.procs, threadID)
	c.mu.Unlock()
	if p != nil {
		p.stop()
	}
	trash := filepath.Join(filepath.Dir(path), "trash")
	if err := os.MkdirAll(trash, 0o700); err != nil {
		return err
	}
	if err := os.Rename(path, uniquePath(filepath.Join(trash, filepath.Base(path)))); err != nil {
		return err
	}
	c.forgetThread(threadID)
	return nil
}

// forgetThread drops what this engine remembers about a conversation that is
// gone: its staged options, its session rules and any approval still waiting.
func (c *Client) forgetThread(threadID string) {
	c.mu.Lock()
	delete(c.settings, threadID)
	delete(c.rules, threadID)
	c.mu.Unlock()
	c.dropControls(threadID)
}

// dropControls forgets the approvals a conversation can no longer answer —
// its process is gone, or the conversation was deleted — and tells the page
// to take their cards down.
func (c *Client) dropControls(threadID string) {
	c.mu.Lock()
	var ids []int64
	for id, pc := range c.controls {
		if pc.threadID == threadID {
			ids = append(ids, id)
			delete(c.controls, id)
		}
	}
	c.mu.Unlock()
	for _, id := range ids {
		c.notifyf("serverRequest/resolved", map[string]any{"threadId": threadID, "requestId": id})
	}
}

// uniquePath keeps a rename from overwriting a file already in the trash:
// an earlier deletion of the same conversation must survive a second one.
func uniquePath(path string) string {
	if _, err := os.Stat(path); err != nil {
		return path
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 1; i < 1000; i++ {
		candidate := fmt.Sprintf("%s-%d%s", base, i, ext)
		if _, err := os.Stat(candidate); err != nil {
			return candidate
		}
	}
	return fmt.Sprintf("%s-%d%s", base, time.Now().UnixNano(), ext)
}

func (c *Client) sessionCWD(threadID string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	stage, ok := c.settings[threadID]
	if !ok || stage.CWD == "" {
		return "", false
	}
	return stage.CWD, true
}

// ---------------------------------------------------------------------------
// Turns

// StartTurn sends a user message and returns the turn id it was given.
func (c *Client) StartTurn(ctx context.Context, threadID, text string, opts codex.TurnOptions) (string, error) {
	if !validSessionID(threadID) {
		return "", errors.New("会话 id 不是 Claude Code 的会话编号")
	}
	opts.Model = c.selectedModel(opts.Model)
	p, err := c.ensureProc(threadID, opts)
	if err != nil {
		return "", err
	}
	turnID := newUUID()
	p.mu.Lock()
	p.turn = turnID
	p.suggestionTurn = ""
	p.lastUsed = time.Now()
	p.mu.Unlock()
	c.notifyf("turn/started", map[string]any{
		"threadId": threadID,
		"turn":     map[string]any{"id": turnID},
	})
	if err := p.writeUser(text, opts); err != nil {
		p.mu.Lock()
		p.turn = ""
		p.mu.Unlock()
		return "", err
	}
	return turnID, nil
}

// SteerTurn is another user message while a turn runs. The CLI queues it
// behind the turn in flight rather than injecting it mid-thought.
func (c *Client) SteerTurn(ctx context.Context, threadID, turnID, text string, opts codex.TurnOptions) error {
	c.mu.Lock()
	p := c.procs[threadID]
	c.mu.Unlock()
	if p == nil {
		return errors.New("Claude Code 会话不在运行")
	}
	p.mu.Lock()
	p.lastUsed = time.Now()
	p.mu.Unlock()
	return p.writeUser(text, opts)
}

// InterruptTurn asks the CLI to stop the turn in flight.
func (c *Client) InterruptTurn(ctx context.Context, threadID, turnID string) error {
	c.mu.Lock()
	p := c.procs[threadID]
	c.mu.Unlock()
	if p == nil {
		return nil
	}
	if turnID == "" {
		p.mu.Lock()
		turnID = p.turn
		p.mu.Unlock()
	}
	if err := p.writeControl("interrupt", nil); err != nil {
		return err
	}
	go c.expectTurnEnd(p, turnID)
	return nil
}

// interruptGrace is how long a turn may stay open after an interrupt before
// the page is told it ended anyway.
var interruptGrace = 20 * time.Second

// expectTurnEnd closes a turn the CLI never reported the end of. An
// interrupted turn whose result never arrives would leave the page waiting
// with a stop button that does nothing, and approvals no one can answer.
func (c *Client) expectTurnEnd(p *sessionProc, turn string) {
	if turn == "" {
		return
	}
	exit := p.exit
	if exit == nil {
		return
	}
	select {
	case <-time.After(interruptGrace):
	case <-exit:
		return
	}
	p.mu.Lock()
	if p.turn != turn {
		p.mu.Unlock() // the result arrived, or a queued turn took over
		return
	}
	p.turn = ""
	var unfinished []*codex.Item
	for _, item := range p.items {
		if item != nil && !item.Complete {
			unfinished = append(unfinished, item)
		}
	}
	p.msgs = map[string]*msgState{}
	p.tools = map[string]*toolState{}
	p.items = map[string]*codex.Item{}
	p.mu.Unlock()

	for _, item := range unfinished {
		item.Status = "failed"
		item.Complete = true
		if item.Output == "" {
			item.Output = "（已中断，这一项没有完成）"
		}
		c.notifyf("item/completed", map[string]any{"threadId": p.threadID, "turnId": turn, "item": itemJSON(item)})
	}
	c.notifyf("turn/completed", map[string]any{"threadId": p.threadID, "turn": map[string]any{
		"id": turn, "status": "failed",
		"error": map[string]any{"message": "已请求中断，但 Claude Code 没有返回结束事件；这一轮已按中断收尾"},
	}})
	c.dropControls(p.threadID)
}

// ---------------------------------------------------------------------------
// Account, models, limits

// ListModels offers the CLI's aliases plus whatever its settings pin.
func (c *Client) ListModels(ctx context.Context) ([]codex.Model, error) {
	efforts := []struct {
		Effort      string `json:"reasoningEffort"`
		Description string `json:"description"`
	}{
		{"low", "更快"}, {"medium", "默认"}, {"high", "更深"}, {"xhigh", "更深"}, {"max", "最大"},
	}
	models := []codex.Model{
		{ID: "default", Model: "", DisplayName: "默认", Description: "用 CLI 配置的模型", IsDefault: true, DefaultEffort: "medium", Efforts: efforts},
		{ID: "sonnet", Model: "sonnet", DisplayName: "Sonnet", Description: "Claude Sonnet", DefaultEffort: "medium", Efforts: efforts},
		{ID: "opus", Model: "opus", DisplayName: "Opus", Description: "Claude Opus", DefaultEffort: "medium", Efforts: efforts},
		{ID: "haiku", Model: "haiku", DisplayName: "Haiku", Description: "Claude Haiku", DefaultEffort: "medium", Efforts: efforts},
	}
	if m := c.Catalog().Model; m != "" && m != "sonnet" && m != "opus" && m != "haiku" && m != configuredModel() {
		models = append(models, codex.Model{
			ID: m, Model: m, DisplayName: m, Description: "本会话报告使用的模型", DefaultEffort: "medium", Efforts: efforts,
		})
	}
	if m := configuredModel(); m != "" && m != "sonnet" && m != "opus" && m != "haiku" {
		models = append(models, codex.Model{
			ID: m, Model: m, DisplayName: m, Description: "CLI 配置的模型", DefaultEffort: "medium", Efforts: efforts,
		})
	}
	return models, nil
}

// ReadAccount reports the CLI's sign-in, which is proven by asking it.
func (c *Client) ReadAccount(ctx context.Context) (codex.Account, bool, error) {
	st, ok := readAuthStatus(c.path)
	if !ok || !st.LoggedIn {
		return codex.Account{}, false, nil
	}
	return codex.Account{Type: st.AuthMethod}, true, nil
}

// ReadConfig reads the CLI's own settings: the model it would pick.
func (c *Client) ReadConfig(ctx context.Context) (codex.Config, error) {
	return codex.Config{Model: configuredModel(), CWD: c.dir, ApprovalPolicy: "on-request", ModelProvider: "claude"}, nil
}

// ReadRateLimits has no Claude counterpart: the subscription has no window
// the CLI reports.
func (c *Client) ReadRateLimits(ctx context.Context) (codex.RateLimits, error) {
	return codex.RateLimits{}, nil
}

// ---------------------------------------------------------------------------
// Approvals

// pendingControl is a control_request the CLI is waiting on, as the window
// sees it: the synthetic request id the page answers, and the CLI's own.
type pendingControl struct {
	requestID string
	threadID  string
	toolName  string
	input     json.RawMessage
}

type controlReply struct {
	behavior string
	message  string
}

// sessionRule is one "always allow in this conversation" answer: a tool, plus
// what makes it the same operation — the command for a shell, the file for an
// edit. A tool with neither matches on its name alone.
type sessionRule struct {
	tool    string
	command string
	path    string
}

// ruleFor reads the part of a tool's input that identifies the operation.
func ruleFor(tool string, input json.RawMessage) sessionRule {
	var in struct {
		Command  any    `json:"command"`
		FilePath string `json:"file_path"`
		Path     string `json:"path"`
		Notebook string `json:"notebook_path"`
	}
	_ = json.Unmarshal(input, &in)
	rule := sessionRule{tool: tool}
	switch tool {
	case "Bash", "BashOutput", "KillShell":
		rule.command = commandString(in.Command)
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		rule.path = firstNonEmpty(in.FilePath, in.Path, in.Notebook)
	}
	return rule
}

// allowedForSession reports whether the conversation already answered "always
// allow" for this operation. The caller holds c.mu.
func (c *Client) allowedForSession(threadID string, rule sessionRule) bool {
	for _, known := range c.rules[threadID] {
		if known == rule {
			return true
		}
	}
	return false
}

// decisionOf reads the window's answer. Only an explicit accept lets the tool
// run: an unknown or malformed payload is a refusal, never an approval.
func decisionOf(result any) (allow bool, forSession bool) {
	m, ok := result.(map[string]any)
	if !ok {
		return false, false
	}
	switch m["decision"] {
	case "accept":
		return true, false
	case "acceptForSession":
		return true, true
	}
	return false, false
}

// Respond allows or denies the operation the CLI asked about.
func (c *Client) Respond(id int64, result any) error {
	c.mu.Lock()
	pc, ok := c.controls[id]
	var p *sessionProc
	if ok {
		delete(c.controls, id)
		p = c.procs[pc.threadID]
	}
	c.mu.Unlock()
	if !ok || p == nil {
		return nil
	}
	// A question's tool is waiting inside the CLI for the answers, so they go
	// back on this request instead of as a decision word.
	if answers, ok := answersOf(result); ok && pc.toolName == "AskUserQuestion" {
		updated, err := withAnswers(pc.input, answers)
		if err != nil {
			return err
		}
		return p.writeJSON(controlResponse(pc.requestID, controlReply{behavior: "allow"}, updated))
	}
	allow, forSession := decisionOf(result)
	reply := controlReply{behavior: "deny", message: "用户拒绝了这次操作"}
	if allow {
		reply.behavior = "allow"
		if forSession {
			c.mu.Lock()
			rule := ruleFor(pc.toolName, pc.input)
			if !c.allowedForSession(pc.threadID, rule) {
				c.rules[pc.threadID] = append(c.rules[pc.threadID], rule)
			}
			c.mu.Unlock()
		}
	}
	return p.writeJSON(controlResponse(pc.requestID, reply, pc.input))
}

// RespondError denies.
func (c *Client) RespondError(id int64, code int, message string) error {
	return c.Respond(id, map[string]any{"decision": "decline", "reason": message})
}

// cancelControl drops an approval the CLI withdrew, so the page stops showing
// a card nothing can answer any more.
func (c *Client) cancelControl(requestID string) {
	c.mu.Lock()
	var id int64
	var threadID string
	for pending, pc := range c.controls {
		if pc.requestID == requestID {
			id, threadID = pending, pc.threadID
			delete(c.controls, pending)
			break
		}
	}
	c.mu.Unlock()
	if id == 0 {
		return
	}
	c.logln("claude: control request %s cancelled", requestID)
	// The same notification Codex sends when a request is resolved, which
	// the window already uses to take the card down.
	c.notifyf("serverRequest/resolved", map[string]any{"threadId": threadID, "requestId": id})
}

// askPermission turns a can_use_tool control request into the approval the
// page already knows how to answer for Codex.
func (c *Client) askPermission(p *sessionProc, requestID string, request canUseTool) {
	// The question tool waits inside the CLI for the answers themselves; a
	// plain allow would hand the model an empty form.
	if request.ToolName == "AskUserQuestion" {
		c.askQuestions(p, requestID, request)
		return
	}
	rule := ruleFor(request.ToolName, request.Input)
	c.mu.Lock()
	known := c.allowedForSession(p.threadID, rule)
	c.mu.Unlock()
	if known {
		_ = p.writeJSON(controlResponse(requestID, controlReply{behavior: "allow"}, request.Input))
		return
	}
	id := c.nextReq.Add(1)
	c.mu.Lock()
	c.controls[id] = pendingControl{requestID: requestID, threadID: p.threadID, toolName: request.ToolName, input: request.Input}
	request_fn := c.request
	c.mu.Unlock()
	if request_fn == nil {
		_ = p.writeJSON(controlResponse(requestID, controlReply{behavior: "deny", message: "应用未就绪"}, request.Input))
		return
	}
	request_fn(codex.ServerRequest{ID: id, Method: approvalMethod(request.ToolName), Params: approvalParams(p.threadID, request)})
}

// askQuestions puts the CLI's questions to the page the way Codex's own
// question request does. The tool blocks until the answers come back on the
// control request, so nothing is answered here.
func (c *Client) askQuestions(p *sessionProc, requestID string, request canUseTool) {
	var input struct {
		Questions []struct {
			Question string `json:"question"`
			Header   string `json:"header"`
			Options  []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
		} `json:"questions"`
	}
	if err := json.Unmarshal(request.Input, &input); err != nil || len(input.Questions) == 0 {
		_ = p.writeJSON(controlResponse(requestID, controlReply{behavior: "deny", message: "问题内容无法识别"}, request.Input))
		return
	}
	id := c.nextReq.Add(1)
	c.mu.Lock()
	c.controls[id] = pendingControl{requestID: requestID, threadID: p.threadID, toolName: request.ToolName, input: request.Input}
	request_fn := c.request
	c.mu.Unlock()
	if request_fn == nil {
		_ = p.writeJSON(controlResponse(requestID, controlReply{behavior: "deny", message: "应用未就绪"}, request.Input))
		return
	}
	questions := make([]map[string]any, 0, len(input.Questions))
	for _, q := range input.Questions {
		options := make([]map[string]any, 0, len(q.Options))
		for _, o := range q.Options {
			options = append(options, map[string]any{"label": o.Label, "description": o.Description})
		}
		// The CLI matches an answer by the question's own words, so that is
		// the id the page answers with.
		questions = append(questions, map[string]any{
			"id": q.Question, "question": q.Question, "header": q.Header, "options": options,
		})
	}
	params, err := json.Marshal(map[string]any{"threadId": p.threadID, "questions": questions})
	if err != nil {
		_ = p.writeJSON(controlResponse(requestID, controlReply{behavior: "deny", message: "问题内容无法识别"}, request.Input))
		return
	}
	request_fn(codex.ServerRequest{ID: id, Method: "item/tool/requestUserInput", Params: params})
}

// answersOf reads an answered form as question -> answer. Anything without
// one is not an answer, and must not be mistaken for one.
func answersOf(result any) (map[string]string, bool) {
	data, err := json.Marshal(result)
	if err != nil {
		return nil, false
	}
	var payload struct {
		Answers map[string]struct {
			Answers []string `json:"answers"`
		} `json:"answers"`
	}
	if json.Unmarshal(data, &payload) != nil || len(payload.Answers) == 0 {
		return nil, false
	}
	out := make(map[string]string, len(payload.Answers))
	for question, given := range payload.Answers {
		if len(given.Answers) == 0 {
			continue
		}
		if answer := strings.TrimSpace(given.Answers[0]); answer != "" {
			out[question] = answer
		}
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// withAnswers puts the answers where the CLI reads them: the tool's input
// keeps everything it was asked with and gains the answers.
func withAnswers(input json.RawMessage, answers map[string]string) (json.RawMessage, error) {
	var fields map[string]any
	if err := json.Unmarshal(input, &fields); err != nil {
		return nil, err
	}
	fields["answers"] = answers
	return json.Marshal(fields)
}

// ---------------------------------------------------------------------------
// Local state

type localState struct {
	Archived map[string]bool   `json:"archived,omitempty"`
	Names    map[string]string `json:"names,omitempty"`
}

func (c *Client) statePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "yaha-code", "claude.json")
}

// loadState returns a snapshot of the local state. The maps are copied under
// the lock: callers read them without one, while renaming and archiving write
// the live maps, and a shared map read and written at once is a crash.
//
// The first read is under the lock too. It fills c.state from the file, and a
// rename that landed just before must not be overwritten by that read.
func (c *Client) loadState() localState {
	c.stateOnce.Do(func() {
		path := c.statePath()
		if path == "" {
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		c.mu.Lock()
		_ = json.Unmarshal(data, &c.state)
		c.mu.Unlock()
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	snapshot := localState{
		Archived: make(map[string]bool, len(c.state.Archived)),
		Names:    make(map[string]string, len(c.state.Names)),
	}
	for id, archived := range c.state.Archived {
		snapshot.Archived[id] = archived
	}
	for id, name := range c.state.Names {
		snapshot.Names[id] = name
	}
	return snapshot
}

func (c *Client) saveState() error {
	path := c.statePath()
	if path == "" {
		return nil
	}
	// One writer at a time. Renaming and archiving a conversation both save,
	// and they share one temp file: interleaved they would rename a
	// half-written file, or leave the rename with nothing to move.
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	c.mu.Lock()
	data, err := json.MarshalIndent(c.state, "", "  ")
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (c *Client) notifyf(method string, params any) {
	data, err := json.Marshal(params)
	if err != nil {
		return
	}
	c.mu.Lock()
	fn := c.notify
	c.mu.Unlock()
	if fn != nil {
		fn(method, data)
	}
}

func (c *Client) logln(format string, args ...any) {
	c.mu.Lock()
	fn := c.logf
	c.mu.Unlock()
	if fn != nil {
		fn(fmt.Sprintf(format, args...))
	}
}

// launchEnv is the environment a conversation's process starts with. Tool
// search is off unless someone asked for it: it lets the CLI add a tool
// mid-conversation, and a gateway that implements only half of the tool
// protocol refuses that declaration with an error the CLI cannot recover
// from, which leaves the conversation unusable. The tokens it saves are not
// worth a conversation that dies, so the default is off — and no gateway has
// to be recognised for it to work.
func (c *Client) launchEnv() []string {
	return launchEnvFor(c.env, os.Environ())
}

// toolSearchSetting reports whether an environment sets tool search
// explicitly. An empty value does not count: the CLI treats "" as unset and
// turns tool search on, so it must not stop this from switching it off.
func toolSearchSetting(env []string) bool {
	const key = "ENABLE_TOOL_SEARCH="
	for _, kv := range env {
		if strings.HasPrefix(kv, key) && len(kv) > len(key) {
			return true
		}
	}
	return false
}

// launchEnvFor adds the switch to base unless base or the environment the app
// itself was started with sets it: a setting someone made is theirs to keep,
// whether it came from the caller's overlay or from their shell.
func launchEnvFor(base, inherited []string) []string {
	if toolSearchSetting(base) || toolSearchSetting(inherited) {
		return base
	}
	return append(append([]string{}, base...), "ENABLE_TOOL_SEARCH=false")
}

// Only explicitly added model IDs can bypass the CLI alias check.
func (c *Client) selectedModel(model string) string {
	c.mu.Lock()
	models := c.preferences.Models
	c.mu.Unlock()
	for _, entry := range models {
		if entry.Custom && !entry.Hidden && entry.ID == model {
			return model
		}
	}
	return claudeModel(model)
}

func claudeModel(model string) string {
	return claudeModelWith(model, configuredModel())
}

// claudeModelWith is claudeModel against a known configured model, so the
// rule can be tested without depending on this machine's settings.
func claudeModelWith(model, configured string) string {
	model = strings.TrimSpace(model)
	switch model {
	case "", "sonnet", "opus", "haiku":
		return model
	}
	if strings.HasPrefix(model, "claude-") {
		return model
	}
	// The model list offers whatever the CLI's own settings pin; picking it
	// has to keep working, or the chip would show a model that is never sent.
	if configured != "" && model == configured {
		return model
	}
	return ""
}
