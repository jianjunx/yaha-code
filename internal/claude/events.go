package claude

import (
	"encoding/json"
	"fmt"
	"strings"

	"my-codex/internal/codex"
)

// event is one line of the CLI's stream-json output.
type event struct {
	Suggestion        string                      `json:"suggestion"`
	Type              string                      `json:"type"`
	Subtype           string                      `json:"subtype"`
	SessionID         string                      `json:"session_id"`
	UUID              string                      `json:"uuid"`
	APIMessageID      string                      `json:"api_message_id"`
	Message           json.RawMessage             `json:"message"`
	Event             json.RawMessage             `json:"event"`
	RequestID         string                      `json:"request_id"`
	Request           json.RawMessage             `json:"request"`
	Model             string                      `json:"model"`
	Result            string                      `json:"result"`
	IsError           bool                        `json:"is_error"`
	APIErrorStatus    int                         `json:"api_error_status"`
	NumTurns          int                         `json:"num_turns"`
	DurationMs        int64                       `json:"duration_ms"`
	TotalCostUSD      float64                     `json:"total_cost_usd"`
	Usage             tokenUsage                  `json:"usage"`
	Tools             []string                    `json:"tools"`
	Status            string                      `json:"status"`
	CWD               string                      `json:"cwd"`
	PermissionMode    string                      `json:"permissionMode"`
	ModelUsage        map[string]tokenUsageDetail `json:"modelUsage"`
	PermissionDenials []json.RawMessage           `json:"permission_denials"`

	// Hook events: the CLI runs one hook at a time and reports both ends.
	HookID    string `json:"hook_id"`
	HookName  string `json:"hook_name"`
	HookEvent string `json:"hook_event"`
	Output    string `json:"output"`
	Stdout    string `json:"stdout"`
	StderrOut string `json:"stderr"`
	ExitCode  *int   `json:"exit_code"`
	Outcome   string `json:"outcome"`

	// ParentToolUseID is set on messages a subagent wrote.
	ParentToolUseID string `json:"parent_tool_use_id"`

	// The init event names everything the session carries.
	SlashCommands         []string     `json:"slash_commands"`
	Skills                []string     `json:"skills"`
	Agents                []string     `json:"agents"`
	Plugins               []pluginInit `json:"plugins"`
	MCPServers            []mcpInit    `json:"mcp_servers"`
	AdditionalDirectories []string     `json:"additional_directories"`
	ServedByAnthropic     bool         `json:"served_by_anthropic"`
}

type pluginInit struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Source  string `json:"source"`
	Path    string `json:"path"`
}

type mcpInit struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Source string `json:"source"`
}

type tokenUsage struct {
	InputTokens          int64 `json:"input_tokens"`
	CacheReadInputTokens int64 `json:"cache_read_input_tokens"`
	OutputTokens         int64 `json:"output_tokens"`
}

type tokenUsageDetail struct {
	InputTokens          int64  `json:"inputTokens"`
	OutputTokens         int64  `json:"outputTokens"`
	CacheReadInputTokens int64  `json:"cacheReadInputTokens"`
	ContextWindow        int64  `json:"contextWindow"`
	CanonicalModel       string `json:"canonicalModel"`
}

// streamInner is the slice of a `stream_event` we act on.
type streamInner struct {
	Type    string `json:"type"`
	Index   int    `json:"index"`
	Message *struct {
		ID string `json:"id"`
	} `json:"message"`
	ContentBlock *struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"content_block"`
	Delta *struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Thinking string `json:"thinking"`
		Partial  string `json:"partial_json"`
	} `json:"delta"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

type message struct {
	ID      string          `json:"id"`
	Model   string          `json:"model"`
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
	Usage   tokenUsage      `json:"usage"`
}

// canUseTool is the CLI's permission request.
type canUseTool struct {
	Subtype               string          `json:"subtype"`
	ToolName              string          `json:"tool_name"`
	Input                 json.RawMessage `json:"input"`
	PermissionSuggestions json.RawMessage `json:"permission_suggestions"`
}

// handleEvent routes one CLI event into the thread/turn/item traffic the
// window already speaks for Codex.
func (c *Client) handleEvent(p *sessionProc, ev event) {
	switch ev.Type {
	case "system":
		switch ev.Subtype {
		case "init":
			p.mu.Lock()
			if ev.Model != "" {
				p.model = ev.Model
			}
			p.mu.Unlock()
			catalog := catalogOf(ev)
			c.mu.Lock()
			c.catalog = catalog
			c.mu.Unlock()
			c.notifyf("agent/catalog", map[string]any{"threadId": p.threadID, "catalog": catalog})
			c.logln("claude: session %s model=%s mode=%s commands=%d skills=%d mcp=%d",
				p.threadID, ev.Model, ev.PermissionMode, len(catalog.Commands), len(catalog.Skills), len(catalog.MCPServers))
		case "hook_started":
			c.startHook(p, ev)
		case "hook_response":
			c.finishHook(p, ev)
		}
	case "stream_event":
		c.handleStream(p, ev)
	case "assistant":
		c.handleAssistant(p, ev)
	case "user":
		c.handleUser(p, ev)
	case "prompt_suggestion":
		// This message has no turn ID. Only associate it with a finished turn
		// while the process is idle, never with a subsequent or queued prompt.
		if !p.suggestions || ev.ParentToolUseID != "" || ev.SessionID != "" && ev.SessionID != p.threadID {
			return
		}
		p.mu.Lock()
		turn := p.suggestionTurn
		p.suggestionTurn = ""
		p.mu.Unlock()
		if turn != "" {
			c.notifyf("thread/prediction/updated", map[string]any{"threadId": p.threadID, "sourceTurnId": turn,
				"result": map[string]string{"type": "completed", "text": ev.Suggestion}})
		}
	case "result":
		c.handleResult(p, ev)
	case "control_request":
		c.handleControl(p, ev)
	case "control_cancel_request":
		c.cancelControl(ev.RequestID)
	}
}

// currentTurn is the turn these events belong to. The CLI can start a turn
// nobody asked for: a message queued while the last turn was still running
// begins after that turn's result, when the turn id has been cleared. Opening
// one here, and telling the page, keeps those items out of an empty turn.
func (c *Client) currentTurn(p *sessionProc) string {
	p.mu.Lock()
	turn := p.turn
	p.mu.Unlock()
	if turn != "" {
		return turn
	}
	p.mu.Lock()
	if p.turn == "" {
		p.turn = newUUID()
		p.suggestionTurn = ""
	}
	turn = p.turn
	p.mu.Unlock()
	c.notifyf("turn/started", map[string]any{"threadId": p.threadID, "turn": map[string]any{"id": turn}})
	return turn
}

func (c *Client) handleStream(p *sessionProc, ev event) {
	// A subagent's streamed text is carried by its assistant message, which
	// lands on the tool that spawned it; drawing it here would put a
	// subagent's words in the main conversation.
	if ev.ParentToolUseID != "" {
		return
	}
	var inner streamInner
	if err := json.Unmarshal(ev.Event, &inner); err != nil {
		return
	}
	turn := c.currentTurn(p)
	switch inner.Type {
	case "content_block_start":
		if inner.ContentBlock == nil {
			return
		}
		if inner.ContentBlock.Type == "thinking" || inner.ContentBlock.Type == "text" {
			id := ev.APIMessageID
			if id == "" && inner.Message != nil {
				id = inner.Message.ID
			}
			if id == "" {
				return
			}
			item := reasoningItem(id + ":thinking")
			if inner.ContentBlock.Type == "text" {
				item = agentItem(id)
			}
			p.mu.Lock()
			p.msgs[id+":"+inner.ContentBlock.Type] = &msgState{}
			p.mu.Unlock()
			c.notifyf("item/started", map[string]any{"threadId": p.threadID, "turnId": turn, "item": itemJSON(item)})
		}
	case "content_block_delta":
		if inner.Delta == nil {
			return
		}
		id := ev.APIMessageID
		if id == "" && inner.Message != nil {
			id = inner.Message.ID
		}
		switch inner.Delta.Type {
		case "text_delta":
			c.notifyf("item/agentMessage/delta", map[string]any{
				"threadId": p.threadID, "turnId": turn, "itemId": id, "delta": inner.Delta.Text,
			})
		case "thinking_delta":
			c.notifyf("item/reasoning/textDelta", map[string]any{
				"threadId": p.threadID, "turnId": turn, "itemId": id + ":thinking",
				"delta": inner.Delta.Thinking, "contentIndex": 0, "summaryIndex": 0,
			})
		}
	}
}

func (c *Client) handleAssistant(p *sessionProc, ev event) {
	var msg message
	if err := json.Unmarshal(ev.Message, &msg); err != nil {
		return
	}
	blocks := decodeBlocks(msg.Content)
	id := msg.ID
	if id == "" {
		id = ev.UUID
	}
	turn := c.currentTurn(p)

	for i, b := range blocks {
		bid := id
		if i > 0 {
			bid = fmt.Sprintf("%s-%d", id, i)
		}
		switch b.Type {
		case "text":
			if b.Text == "" {
				continue
			}
			if ev.ParentToolUseID != "" {
				c.appendToTool(p, ev.ParentToolUseID, b.Text)
				continue
			}
			c.notifyf("item/completed", map[string]any{"threadId": p.threadID, "turnId": turn, "item": itemJSON(agentItemWith(bid, b.Text))})
		case "thinking":
			if b.Thinking == "" {
				continue
			}
			item := reasoningItem(bid + ":thinking")
			item.Detail = []string{b.Thinking}
			c.notifyf("item/completed", map[string]any{"threadId": p.threadID, "turnId": turn, "item": itemJSON(item)})
		case "tool_use":
			item := toolItem(b)
			if item == nil {
				continue
			}
			if item.Kind == codex.KindPlan && turn != "" {
				// A plan belongs to the turn that drew it: a later turn's plan
				// must be its own card, not an edit of the earlier one.
				item.ID += "-" + turn
			}
			p.mu.Lock()
			p.tools[b.ID] = &toolState{itemID: item.ID, input: b.Input}
			p.items[item.ID] = item
			p.mu.Unlock()
			c.notifyf("item/started", map[string]any{"threadId": p.threadID, "turnId": turn, "item": itemJSON(item)})
		case "tool_result":
			c.finishTool(p, b, turn)
		}
	}
}

func (c *Client) handleUser(p *sessionProc, ev event) {
	var msg message
	if err := json.Unmarshal(ev.Message, &msg); err != nil {
		return
	}
	blocks := decodeBlocks(msg.Content)
	p.mu.Lock()
	turn := p.turn
	p.mu.Unlock()
	for _, b := range blocks {
		if b.Type == "tool_result" {
			c.finishTool(p, b, turn)
		}
	}
}

// finishTool completes the item a tool_result belongs to.
func (c *Client) finishTool(p *sessionProc, b block, turn string) {
	p.mu.Lock()
	state := p.tools[b.ToolUseID]
	item := (*codex.Item)(nil)
	if state != nil {
		item = p.items[state.itemID]
		delete(p.tools, b.ToolUseID)
	}
	p.mu.Unlock()
	if item == nil {
		return
	}
	result := toolOutput(b.Content)
	switch {
	case item.Output != "" && result != "":
		// A subagent's narration is already here; the result closes it.
		item.Output += "\n\n" + result
	case result != "":
		item.Output = result
	}
	if item.Kind == codex.KindCommand {
		exit := 0
		if b.IsError {
			exit = 1
			item.Status = "failed"
		} else {
			item.Status = "completed"
		}
		item.ExitCode = &exit
	} else if b.IsError {
		item.Status = "failed"
	} else {
		item.Status = "completed"
	}
	item.Complete = true
	c.notifyf("item/completed", map[string]any{"threadId": p.threadID, "turnId": turn, "item": itemJSON(item)})
}

func (c *Client) handleResult(p *sessionProc, ev event) {
	p.mu.Lock()
	turn := p.turn
	p.turn = ""
	p.suggestionTurn = turn
	// A tool the turn never finished would keep spinning on the page, since
	// the maps that hold it are about to go: close those items first.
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
			item.Output = "（本次操作未完成）"
		}
		c.notifyf("item/completed", map[string]any{"threadId": p.threadID, "turnId": turn, "item": itemJSON(item)})
	}

	status := "completed"
	if ev.IsError || (ev.Subtype != "" && ev.Subtype != "success") {
		status = "failed"
	}
	c.logln("claude: turn %s %s in %dms cost=$%.4f turns=%d denials=%d tokens=%d/%d",
		turn, status, ev.DurationMs, ev.TotalCostUSD, ev.NumTurns, len(ev.PermissionDenials),
		ev.Usage.InputTokens, ev.Usage.OutputTokens)
	turnPayload := map[string]any{
		"id": turn, "status": status, "durationMs": ev.DurationMs,
	}
	if status == "failed" {
		message := ev.Result
		if message == "" {
			message = "Claude Code 返回了错误：" + ev.Subtype
		}
		if ev.APIErrorStatus == 400 {
			// The model API turned the request down before it ran; the
			// usual cause on this side is a model id from the other engine.
			message += "（请求被模型接口拒绝。常见原因：模型名不属于当前引擎，请在模型菜单重新选择）"
		}
		if ev.APIErrorStatus == 422 && (strings.Contains(message, "tool_definition") || strings.Contains(message, "tool_addition")) {
			// A gateway that implements only half of the tool protocol refused
			// the CLI's late tool declaration, and the CLI does not recognise
			// this refusal, so the block stays in the history and the
			// conversation cannot go on. Tool search is off by default, so this
			// only happens when it was turned on explicitly.
			message += "（当前模型网关不支持 Claude Code 的工具增量声明，这个会话已无法继续，请新建会话。工具搜索默认已关闭，若你显式设置了 ENABLE_TOOL_SEARCH，请去掉它）"
		}
		turnPayload["error"] = map[string]any{"message": message}
	}
	if ev.Usage.InputTokens > 0 || ev.Usage.OutputTokens > 0 {
		window := int64(0)
		for _, detail := range ev.ModelUsage {
			if detail.ContextWindow > 0 {
				window = detail.ContextWindow
			}
		}
		c.notifyf("thread/tokenUsage/updated", map[string]any{
			"threadId": p.threadID,
			"tokenUsage": map[string]any{
				"total": map[string]any{
					"inputTokens":       ev.Usage.InputTokens,
					"cachedInputTokens": ev.Usage.CacheReadInputTokens,
					"outputTokens":      ev.Usage.OutputTokens,
				},
				"modelContextWindow": window,
			},
		})
	}
	c.notifyf("turn/completed", map[string]any{"threadId": p.threadID, "turn": turnPayload})
}

func (c *Client) handleControl(p *sessionProc, ev event) {
	var req canUseTool
	if err := json.Unmarshal(ev.Request, &req); err != nil {
		_ = p.writeJSON(controlError(ev.RequestID, "bad control request"))
		return
	}
	switch req.Subtype {
	case "can_use_tool":
		c.askPermission(p, ev.RequestID, req)
	default:
		// A newer CLI asking for something this build does not implement: it
		// is refused, and said so in the log rather than silently stalling.
		c.logln("claude: unsupported control request %q", req.Subtype)
		_ = p.writeJSON(controlError(ev.RequestID, "unsupported control request: "+req.Subtype))
	}
}

// ---------------------------------------------------------------------------
// Item shapes, matching what codex.ParseItem reads.

func agentItem(id string) *codex.Item {
	return &codex.Item{ID: id, Kind: codex.KindAgentMessage, Status: "completed", Complete: true}
}

func agentItemWith(id, text string) *codex.Item {
	it := agentItem(id)
	it.Text = text
	return it
}

func reasoningItem(id string) *codex.Item {
	return &codex.Item{ID: id, Kind: codex.KindReasoning, Status: "completed", Complete: true}
}

// toolItem turns a tool_use block into the closest Codex item kind.
func toolItem(b block) *codex.Item {
	var input struct {
		Command     any    `json:"command"`
		Description string `json:"description"`
		CWD         string `json:"cwd"`
		FilePath    string `json:"file_path"`
		Path        string `json:"path"`
		Notebook    string `json:"notebook_path"`
		OldString   string `json:"old_string"`
		NewString   string `json:"new_string"`
		Content     string `json:"content"`
		Edits       []struct {
			OldString string `json:"old_string"`
			NewString string `json:"new_string"`
		} `json:"edits"`
	}
	_ = json.Unmarshal(b.Input, &input)
	if b.ID == "" {
		return nil
	}
	switch b.Name {
	case "Bash":
		return &codex.Item{
			ID: b.ID, Kind: codex.KindCommand, Status: "inProgress",
			Command: commandString(input.Command), CWD: input.CWD,
		}
	case "Edit", "MultiEdit", "Write", "NotebookEdit":
		path := firstNonEmpty(input.FilePath, input.Path, input.Notebook)
		var diff string
		switch {
		case b.Name == "Write":
			diff = addedDiff(input.Content)
		case len(input.Edits) > 0:
			for _, edit := range input.Edits {
				diff += editDiff(edit.OldString, edit.NewString)
			}
		default:
			diff = editDiff(input.OldString, input.NewString)
		}
		kind := "update"
		if b.Name == "Write" && input.OldString == "" {
			kind = "add"
		}
		return &codex.Item{
			ID: b.ID, Kind: codex.KindFileChange, Status: "inProgress",
			Changes: []codex.Change{{Path: path, Kind: kind, Diff: diff}},
		}
	case "TodoWrite":
		var in struct {
			Todos []struct {
				Content    string `json:"content"`
				Status     string `json:"status"`
				ActiveForm string `json:"activeForm"`
			} `json:"todos"`
		}
		_ = json.Unmarshal(b.Input, &in)
		if len(in.Todos) == 0 {
			return nil
		}
		var lines []string
		for _, todo := range in.Todos {
			box := "[ ]"
			switch todo.Status {
			case "completed":
				box = "[x]"
			case "in_progress":
				box = "[>]"
			}
			line := "- " + box + " " + todo.Content
			if todo.Status == "in_progress" && todo.ActiveForm != "" {
				line += "（" + todo.ActiveForm + "）"
			}
			lines = append(lines, line)
		}
		// A turn's plan is one card that grows, not a stack of them.
		return &codex.Item{ID: "claude-plan", Kind: codex.KindPlan, Status: "inProgress",
			Text: strings.Join(lines, "\n")}
	default:
		args := ""
		if len(b.Input) > 0 {
			var v any
			if json.Unmarshal(b.Input, &v) == nil {
				if pretty, err := json.MarshalIndent(v, "", "  "); err == nil {
					args = string(pretty)
				}
			}
		}
		return &codex.Item{
			ID: b.ID, Kind: codex.KindMCPTool, Status: "inProgress",
			Tool: b.Name, Args: args,
		}
	}
}

// editDiff renders an old/new string replacement the way a patch reads.
func editDiff(oldText, newText string) string {
	var b strings.Builder
	b.WriteString("--- old\n+++ new\n")
	for _, line := range strings.Split(oldText, "\n") {
		b.WriteString("-" + line + "\n")
	}
	for _, line := range strings.Split(newText, "\n") {
		b.WriteString("+" + line + "\n")
	}
	return b.String()
}

func addedDiff(content string) string {
	var b strings.Builder
	b.WriteString("--- /dev/null\n+++ new\n")
	for _, line := range strings.Split(content, "\n") {
		b.WriteString("+" + line + "\n")
	}
	return b.String()
}

func itemJSON(it *codex.Item) map[string]any {
	if it == nil {
		return nil
	}
	out := map[string]any{"id": it.ID, "type": string(it.Kind), "status": it.Status}
	switch it.Kind {
	case codex.KindAgentMessage:
		out["text"] = it.Text
	case codex.KindReasoning:
		out["summary"] = it.Summary
		out["content"] = it.Detail
	case codex.KindCommand:
		out["command"] = it.Command
		out["cwd"] = it.CWD
		out["aggregatedOutput"] = it.Output
		if it.ExitCode != nil {
			out["exitCode"] = *it.ExitCode
		}
	case codex.KindFileChange:
		changes := make([]map[string]any, 0, len(it.Changes))
		for _, ch := range it.Changes {
			changes = append(changes, map[string]any{"path": ch.Path, "kind": ch.Kind, "diff": ch.Diff})
		}
		out["changes"] = changes
	case codex.KindPlan:
		out["text"] = it.Text
	case codex.KindHookPrompt:
		out["fragments"] = []map[string]any{{"text": it.Text}}
	case codex.KindMCPTool:
		out["tool"] = it.Tool
		out["server"] = it.Server
		out["arguments"] = it.Args
		// The page reads a tool's output as its result; the item keeps the
		// text in Output, so a plain string is what goes across.
		result := it.Result
		if result == "" {
			result = it.Output
		}
		out["result"] = result
	}
	return out
}

func decodeBlocks(raw json.RawMessage) []block {
	if len(raw) == 0 {
		return nil
	}
	// Content is either a plain string or an array of blocks.
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) == nil && s != "" {
			return []block{{Type: "text", Text: s}}
		}
		return nil
	}
	var blocks []block
	_ = json.Unmarshal(raw, &blocks)
	return blocks
}

// contentString reads a tool_result's payload, which is a string or blocks.

// catalogOf collects what the CLI says it carries into the shape the page
// reads.
func catalogOf(ev event) Catalog {
	catalog := Catalog{
		Commands:       ev.SlashCommands,
		Skills:         ev.Skills,
		Agents:         ev.Agents,
		Directories:    ev.AdditionalDirectories,
		Model:          ev.Model,
		Native:         ev.ServedByAnthropic,
		PermissionMode: ev.PermissionMode,
	}
	for _, server := range ev.MCPServers {
		catalog.MCPServers = append(catalog.MCPServers, MCPServer(server))
	}
	for _, plugin := range ev.Plugins {
		catalog.Plugins = append(catalog.Plugins, Plugin{Name: plugin.Name, Version: plugin.Version, Source: plugin.Source})
	}
	return catalog
}

// startHook shows a hook the CLI is running inside a turn. The ones that run
// before any turn — session start and the like — are not this page's
// business, so they are left out rather than opening a turn for them.
func (c *Client) startHook(p *sessionProc, ev event) {
	if ev.HookID == "" {
		return
	}
	p.mu.Lock()
	turn := p.turn
	if turn == "" {
		p.mu.Unlock()
		return
	}
	item := &codex.Item{ID: ev.HookID, Kind: codex.KindHookPrompt, Status: "inProgress", Text: ev.HookName}
	p.items[item.ID] = item
	p.mu.Unlock()
	c.notifyf("item/started", map[string]any{"threadId": p.threadID, "turnId": turn, "item": itemJSON(item)})
}

// finishHook closes the hook item the CLI started, with what the hook said.
func (c *Client) finishHook(p *sessionProc, ev event) {
	p.mu.Lock()
	turn := p.turn
	item := p.items[ev.HookID]
	p.mu.Unlock()
	if item == nil || turn == "" {
		return
	}
	item.Text = truncate(firstNonEmpty(ev.Output, ev.Stdout, ev.StderrOut), 4000)
	item.Status, item.Complete = "completed", true
	if (ev.Outcome != "" && ev.Outcome != "success") || (ev.ExitCode != nil && *ev.ExitCode != 0) {
		item.Status = "failed"
	}
	c.notifyf("item/completed", map[string]any{"threadId": p.threadID, "turnId": turn, "item": itemJSON(item)})
}

// appendToTool adds what a subagent said to the tool that spawned it: the
// subagent has no card of its own, and the tool's card is where a person
// looks for what it did.
func (c *Client) appendToTool(p *sessionProc, toolUseID, text string) {
	p.mu.Lock()
	state := p.tools[toolUseID]
	var item *codex.Item
	if state != nil {
		item = p.items[state.itemID]
	}
	if item != nil {
		if item.Output != "" {
			item.Output += "\n\n"
		}
		item.Output += text
	}
	p.mu.Unlock()
}
