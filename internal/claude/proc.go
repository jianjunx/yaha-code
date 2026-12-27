package claude

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
)

func (c *Client) SetPreferences(prefs agentapi.Preferences) {
	servers := make(map[string]any)
	for _, s := range prefs.Servers {
		if s.Disabled {
			continue
		}
		if s.URL != "" {
			servers[s.Name] = map[string]any{"type": "http", "url": s.URL}
		} else {
			servers[s.Name] = map[string]any{"type": "stdio", "command": s.Command, "args": append([]string{}, s.Args...)}
		}
	}
	config := ""
	if len(servers) != 0 {
		data, _ := json.Marshal(map[string]any{"mcpServers": servers})
		config = string(data)
	}
	c.mu.Lock()
	c.preferences, c.mcpConfig = prefs, config
	c.mu.Unlock()
}

// sessionProc is one CLI process serving one conversation. It stays up
// between turns, so a follow-up costs no cold start.
type sessionProc struct {
	threadID    string
	suggestions bool
	mcpConfig   string
	path        string
	dir         string
	env         []string

	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.Reader
	exit   chan struct{}

	mu             sync.Mutex
	turn           string
	suggestionTurn string
	model          string
	opts           codex.ThreadOptions
	resume         bool
	broken         bool
	// lastUsed is when a turn last went through this process, for the idle
	// sweep that keeps a window with many conversations from holding one
	// CLI process each forever.
	lastUsed time.Time

	// tools remembers a tool_use block by the CLI's id, so its result can
	// find the item it completes.
	tools map[string]*toolState
	// msgs remembers a streamed assistant message so deltas and the final
	// message land on one item.
	msgs map[string]*msgState
	// items are the tool items this session has shown, by item id.
	items map[string]*codex.Item

	stderr *lineBuffer
}

type toolState struct {
	itemID string
	input  json.RawMessage
}

// msgState marks a streamed message so its deltas and its final copy land
// on one item.
type msgState struct{}

// ensureProc returns the running process for a conversation, starting one
// when needed and restarting it when an option the CLI only takes at launch
// changed — the model, the permission mode or the effort.
func (c *Client) ensureProc(threadID string, opts codex.TurnOptions) (*sessionProc, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, ErrClosed
	}
	p := c.procs[threadID]
	stage := c.settings[threadID]
	mcpConfig := c.mcpConfig
	suggestions := c.supportsSuggestions && c.preferences.SuggestionsEnabled(agentapi.KindClaude)
	c.mu.Unlock()

	if p != nil && p.mcpConfig == mcpConfig && p.suggestions == suggestions && p.usableFor(opts) {
		return p, nil
	}
	if p != nil {
		p.stop()
		c.mu.Lock()
		if c.procs[threadID] == p {
			delete(c.procs, threadID)
		}
		c.mu.Unlock()
	}
	c.reapIdle()

	stage.CWD = firstNonEmpty(stage.CWD, c.dir)
	stage.Model, stage.Effort = opts.Model, opts.Effort
	stage.Approval, stage.Reviewer, stage.Sandbox = opts.Approval, opts.Reviewer, opts.Sandbox
	// The permission mode is Claude's own word and the CLI only takes it at
	// launch, so it has to travel with every turn's options; without this a
	// conversation kept the mode it was created with.
	stage.Permission = opts.Permission

	p = &sessionProc{
		threadID:    threadID,
		mcpConfig:   mcpConfig,
		suggestions: suggestions,
		path:        c.path,
		dir:         stage.CWD,
		env:         c.launchEnv(),
		model:       opts.Model,
		opts:        stage,
		tools:       map[string]*toolState{},
		msgs:        map[string]*msgState{},
		items:       map[string]*codex.Item{},
		stderr:      &lineBuffer{max: 8 << 10},
		lastUsed:    time.Now(),
	}
	if path, err := transcriptPath(threadID, stage.CWD); err == nil {
		if st, err := os.Stat(path); err == nil && st.Size() > 0 {
			p.resume = true
		}
	}
	if err := p.start(); err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.procs[threadID] = p
	c.settings[threadID] = stage
	c.mu.Unlock()
	go p.read(c)
	return p, nil
}

// idleLimit is how long a conversation's process may sit unused before the
// next start sweeps it. A restart costs one CLI cold start, so the limit is
// generous; the point is only that a long session does not accumulate
// processes for conversations nobody is looking at.
const idleLimit = 15 * time.Minute

// reapIdle stops the processes that have been quiet for too long.
func (c *Client) reapIdle() {
	now := time.Now()
	c.mu.Lock()
	var stale []*sessionProc
	for id, p := range c.procs {
		p.mu.Lock()
		idle := now.Sub(p.lastUsed)
		busy := p.turn != ""
		p.mu.Unlock()
		if busy || idle < idleLimit {
			continue
		}
		stale = append(stale, p)
		delete(c.procs, id)
	}
	c.mu.Unlock()
	for _, p := range stale {
		c.logln("claude: reaping idle session %s", p.threadID)
		p.stop()
	}
}

// usableFor reports whether the running process already has the options this
// turn asks for. Everything the CLI only reads at launch has to be compared
// here, or a changed setting would silently keep running on the old one.
func (p *sessionProc) usableFor(opts codex.TurnOptions) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.broken {
		return false
	}
	return p.model == opts.Model && p.opts.Approval == opts.Approval &&
		p.opts.Reviewer == opts.Reviewer && p.opts.Sandbox == opts.Sandbox &&
		p.opts.Permission == opts.Permission && p.opts.Effort == opts.Effort
}

// args builds the CLI command line for a conversation.
func (p *sessionProc) args() []string {
	args := []string{
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		// "host" alone leaves the CLI to deny on its own; the hidden stdio
		// flag is what actually routes an ask to this process.
		"--permission-prompts", "host",
		"--permission-prompt-tool=stdio",
		"--permission-mode", claudePermissionMode(p.opts),
		// A subagent's own words are worth showing: they explain what the
		// tool that spawned it is doing, and nothing else reports them.
		"--forward-subagent-text",
	}
	if p.suggestions {
		args = append(args, "--prompt-suggestions", "true")
	}
	if p.resume {
		args = append(args, "--resume", p.threadID)
	} else {
		args = append(args, "--session-id", p.threadID)
	}
	if p.model != "" {
		args = append(args, "--model", p.model)
	}
	if p.opts.Effort != "" {
		args = append(args, "--effort", p.opts.Effort)
	}
	return args
}

// claudePermissionMode maps the composer's permission choice onto the CLI's
// own modes: "请求批准" asks through the host, "帮我批准" accepts edits,
// "完全访问" bypasses the checks. The CLI only knows its own enum, so an
// unknown word here would silently fall back to its default.
func claudePermissionMode(opts codex.ThreadOptions) string {
	// The composer's Claude menu sets the mode by name; the policy pair is
	// only a fallback for callers that do not know Claude's enum.
	if slices.Contains(claudePermissionModes, opts.Permission) {
		return opts.Permission
	}
	if opts.Sandbox == "danger-full-access" && opts.Approval == "never" {
		return "bypassPermissions"
	}
	if opts.Approval == "on-request" && (opts.Reviewer == "auto_review" || opts.Reviewer == "guardian_subagent") {
		return "acceptEdits"
	}
	return "default"
}

// claudePermissionModes are the CLI's own permission modes, in the order the
// composer offers them.
var claudePermissionModes = []string{"default", "acceptEdits", "plan", "bypassPermissions"}

func (p *sessionProc) start() error {
	args := p.args()
	// Avoid putting URLs and command arguments in the process list.
	var configPath string
	if p.mcpConfig != "" {
		file, err := os.CreateTemp("", "yaha-claude-mcp-*.json")
		if err != nil {
			return err
		}
		configPath = file.Name()
		defer func() {
			if p.cmd == nil {
				_ = os.Remove(configPath)
			}
		}()
		_, err = file.WriteString(p.mcpConfig)
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			return errors.Join(err, closeErr)
		}
		args = append(args, "--mcp-config", configPath)
	}
	cmd := exec.Command(p.path, args...)
	cmd.Dir = p.dir
	cmd.Env = append(os.Environ(), p.env...)
	cmd.Stderr = p.stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 claude: %w", err)
	}
	p.cmd = cmd
	p.stdin = stdin
	p.stdout = stdout
	p.exit = make(chan struct{})
	go func() {
		_ = cmd.Wait()
		if configPath != "" {
			_ = os.Remove(configPath)
		}
		close(p.exit)
	}()
	return nil
}

// read consumes the CLI's event stream until the process exits.
func (p *sessionProc) read(c *Client) {
	sc := bufio.NewScanner(p.stdout)
	sc.Buffer(make([]byte, 0, 64<<10), 32<<20)
	for sc.Scan() {
		line := sc.Bytes()
		// A blank line says nothing; trimming its copy would cost the
		// whole line in allocation on every message the engine sends.
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var ev event
		if err := json.Unmarshal(line, &ev); err != nil {
			c.logln("claude: bad event: %v (%s)", err, truncate(string(line), 200))
			continue
		}
		c.handleEvent(p, ev)
	}
	p.mu.Lock()
	p.broken = true
	turn := p.turn
	p.turn = ""
	p.mu.Unlock()
	if turn != "" {
		c.notifyf("error", map[string]any{
			"threadId": p.threadID,
			"error":    map[string]any{"message": "Claude Code 进程已退出：" + strings.TrimSpace(p.stderr.String())},
		})
	}
	c.mu.Lock()
	c.stderr = strings.TrimSpace(p.stderr.String())
	if c.procs[p.threadID] == p {
		delete(c.procs, p.threadID)
	}
	c.mu.Unlock()
	// Nothing can answer this conversation's pending approvals any more, so
	// the page is told to take the cards down.
	c.dropControls(p.threadID)
	if c.logf != nil {
		c.logln("claude: exit session=%s: %s", p.threadID, truncate(strings.TrimSpace(p.stderr.String()), 400))
	}
}

func (p *sessionProc) stop() {
	p.mu.Lock()
	stdin := p.stdin
	p.stdin = nil
	p.broken = true
	p.mu.Unlock()
	if stdin != nil {
		_ = stdin.Close()
	}
	if p.cmd == nil || p.cmd.Process == nil || p.exit == nil {
		return
	}
	select {
	case <-p.exit:
	case <-time.After(2 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.exit
	}
}

// writeUser sends a user message, as text plus any attached pictures.
func (p *sessionProc) writeUser(text string, opts codex.TurnOptions) error {
	content := []map[string]any{}
	if text != "" {
		content = append(content, map[string]any{"type": "text", "text": text})
	}
	// "@path" is a Codex convention: this CLI's stream input has no file
	// mention expansion at all, so a path on its own wouldn't be read. Ask
	// for the files outright instead — the model has a Read tool.
	var files []string
	for _, part := range opts.References {
		if part.Path != "" && part.Type == "file" {
			files = append(files, part.Path)
		}
	}
	if len(files) > 0 {
		content = append(content, map[string]any{
			"type": "text", "text": "请先用 Read 读取这些文件：" + strings.Join(files, "、"),
		})
	}
	for _, path := range opts.Images {
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("读取图片 %s: %w", path, err)
		}
		media, err := imageMediaType(path, data)
		if err != nil {
			return err
		}
		content = append(content, map[string]any{
			"type": "image",
			"source": map[string]any{
				"type": "base64", "media_type": media, "data": base64.StdEncoding.EncodeToString(data),
			},
		})
	}
	msg := map[string]any{
		"type":               "user",
		"message":            map[string]any{"role": "user", "content": content},
		"parent_tool_use_id": nil,
		"session_id":         p.threadID,
	}
	return p.writeJSON(msg)
}

// imageMediaType names the picture's format. The extension is only trusted
// for the formats the API takes; anything else is sniffed from the bytes,
// because sending a BMP or a TIFF as image/png is answered with a 400.
func imageMediaType(path string, data []byte) (string, error) {
	supported := func(mt string) bool {
		switch mt {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
			return true
		}
		return false
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png", nil
	case ".jpg", ".jpeg":
		return "image/jpeg", nil
	case ".gif":
		return "image/gif", nil
	case ".webp":
		return "image/webp", nil
	}
	if mt := http.DetectContentType(data); supported(mt) {
		return mt, nil
	}
	return "", fmt.Errorf("不支持的图片格式：%s（支持 PNG、JPEG、GIF、WebP）", filepath.Base(path))
}

// writeControl sends a client control request and returns its id.
func (p *sessionProc) writeControl(subtype string, request map[string]any) error {
	if request == nil {
		request = map[string]any{}
	}
	request["subtype"] = subtype
	return p.writeJSON(map[string]any{
		"type":       "control_request",
		"request_id": "req_" + hex.EncodeToString(randomBytes(6)),
		"request":    request,
	})
}

func (p *sessionProc) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	p.mu.Lock()
	stdin := p.stdin
	broken := p.broken
	p.mu.Unlock()
	if stdin == nil || broken {
		return errors.New("Claude Code 进程不在运行")
	}
	if _, err := stdin.Write(data); err != nil {
		return fmt.Errorf("写入 claude: %w", err)
	}
	return nil
}

// controlResponse answers a can_use_tool request with the window's decision.
func controlResponse(requestID string, reply controlReply, input json.RawMessage) map[string]any {
	var resp map[string]any
	if reply.behavior == "allow" {
		updated := json.RawMessage("{}")
		if len(input) != 0 {
			updated = input
		}
		var decoded any
		_ = json.Unmarshal(updated, &decoded)
		resp = map[string]any{"behavior": "allow", "updatedInput": decoded}
	} else {
		resp = map[string]any{"behavior": "deny", "message": reply.message}
	}
	return map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": requestID,
			"response":   resp,
		},
	}
}

func controlError(requestID, message string) map[string]any {
	return map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "error",
			"request_id": requestID,
			"error":      message,
		},
	}
}

// approvalMethod picks the Codex approval shape the page draws for a tool.
func approvalMethod(tool string) string {
	switch tool {
	case "Bash", "BashOutput", "KillShell":
		return "item/commandExecution/requestApproval"
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		return "item/fileChange/requestApproval"
	}
	return "item/permissions/requestApproval"
}

func approvalParams(threadID string, req canUseTool) json.RawMessage {
	params := map[string]any{"threadId": threadID, "availableDecisions": []string{"accept", "acceptForSession", "decline", "cancel"}}
	var input struct {
		Command     any    `json:"command"`
		Description string `json:"description"`
		CWD         string `json:"cwd"`
		FilePath    string `json:"file_path"`
		Path        string `json:"path"`
		Notebook    string `json:"notebook_path"`
	}
	_ = json.Unmarshal(req.Input, &input)
	switch approvalMethod(req.ToolName) {
	case "item/commandExecution/requestApproval":
		params["command"] = commandString(input.Command)
		params["reason"] = input.Description
		params["cwd"] = input.CWD
	case "item/fileChange/requestApproval":
		params["reason"] = "修改 " + firstNonEmpty(input.FilePath, input.Path, input.Notebook)
		params["grantRoot"] = firstNonEmpty(input.FilePath, input.Path, input.Notebook)
	default:
		params["reason"] = "使用工具 " + req.ToolName
	}
	data, _ := json.Marshal(params)
	return data
}

func commandString(v any) string {
	switch cmd := v.(type) {
	case string:
		return cmd
	case []any:
		parts := make([]string, 0, len(cmd))
		for _, part := range cmd {
			parts = append(parts, fmt.Sprint(part))
		}
		return strings.Join(parts, " ")
	case []string:
		return strings.Join(cmd, " ")
	}
	return ""
}

// lineBuffer keeps the tail of the CLI's stderr for the error message.
type lineBuffer struct {
	mu   sync.Mutex
	data []byte
	max  int
}

func (b *lineBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if b.max > 0 && len(b.data) > b.max {
		b.data = b.data[len(b.data)-b.max:]
	}
	return len(p), nil
}

func (b *lineBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func newUUID() string {
	b := randomBytes(16)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		for i := range b {
			b[i] = byte(time.Now().UnixNano() >> (i % 8))
		}
	}
	return b
}
