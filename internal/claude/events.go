package claude

import (
	"encoding/json"
	"fmt"
	"strings"

	"my-codex/internal/codex"
)

// event is one line of the CLI's stream-json output.
type event struct {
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
		if ev.Subtype == "init" {
			p.mu.Lock()
			if ev.Model != "" {
				p.model = ev.Model
			}
			p.mu.Unlock()
			c.logln("claude: session %s model=%s mode=%s", p.threadID, ev.Model, ev.PermissionMode)
		}
	case "stream_event":
		c.handleStream(p, ev)
	case "assistant":
		c.handleAssistant(p, ev)
	case "user":
		c.handleUser(p, ev)
	case "result":
		c.handleResult(p, ev)
	case "control_request":
		c.handleControl(p, ev)
	case "control_cancel_request":
		c.cancelControl(ev.RequestID)
	}
}

func (c *Client) handleStream(p *sessionProc, ev event) {
	var inner streamInner
	if err := json.Unmarshal(ev.Event, &inner); err != nil {
		return
	}
	p.mu.Lock()
	turn := p.turn
	p.mu.Unlock()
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
	p.mu.Lock()
	turn := p.turn
	p.mu.Unlock()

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
	item.Output = contentString(b.Content)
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
	case codex.KindMCPTool:
		out["tool"] = it.Tool
		out["server"] = it.Server
		out["arguments"] = it.Args
		out["result"] = it.Result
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
func contentString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []block
	if json.Unmarshal(raw, &blocks) == nil {
		var b strings.Builder
		for _, block := range blocks {
			if block.Text != "" {
				b.WriteString(block.Text)
			}
		}
		return b.String()
	}
	return string(raw)
}
