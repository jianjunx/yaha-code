package deepseek

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"my-codex/internal/acp"
	"my-codex/internal/codex"
)

type update struct {
	SessionUpdate, MessageID, ToolCallID, Title, Kind, Status string
	RawInput, Content                                         json.RawMessage
	Used, Size                                                int64
	ConfigOptions                                             []option
}

func (c *Client) handle(conn *acp.Conn, m acp.Message) {
	if len(m.ID) > 0 {
		if m.Method == "session/request_permission" {
			c.ask(conn, m)
		} else {
			_ = conn.Reject(m.ID, -32601, "unsupported method")
		}
		return
	}
	var p struct {
		SessionID string
		Update    update
	}
	if m.Method != "session/update" || json.Unmarshal(m.Params, &p) != nil {
		return
	}
	id := "dsh:" + p.SessionID
	u := p.Update
	if u.SessionUpdate == "config_option_update" {
		c.mu.Lock()
		if current, ok := c.sessions[id]; !ok || c.conn != conn || current.sequence > m.Sequence {
			c.mu.Unlock()
			return
		}
		c.sessions[id] = session{ConfigOptions: u.ConfigOptions, sequence: m.Sequence}
		c.mu.Unlock()
		c.publishModels(id)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.active[id]
	if r == nil || r.conn != conn || r.items == nil {
		return
	}
	switch u.SessionUpdate {
	case "usage_update":
		c.emit("thread/tokenUsage/updated", params{"threadId": id, "tokenUsage": params{"modelContextWindow": u.Size, "total": params{"inputTokens": u.Used}}})
	case "agent_message_chunk", "agent_thought_chunk":
		var content struct{ Type, Text string }
		if json.Unmarshal(u.Content, &content) != nil || content.Type != "text" {
			return
		}
		kind := codex.KindAgentMessage
		method := "item/agentMessage/delta"
		if u.SessionUpdate == "agent_thought_chunk" {
			kind = codex.KindReasoning
			method = "item/reasoning/textDelta"
		}
		it := r.item(u.SessionUpdate+":"+u.MessageID, kind)
		if kind == codex.KindReasoning {
			if len(it.Detail) == 0 {
				it.Detail = []string{""}
			}
			it.Detail[0] += content.Text
		} else {
			it.Text += content.Text
		}
		c.emit(method, params{"threadId": id, "turnId": r.turn.ID, "itemId": it.ID, "delta": content.Text})
	case "tool_call", "tool_call_update":
		it := r.item("tool:"+u.ToolCallID, codex.KindDynamicTool)
		if u.Title != "" {
			it.Tool = u.Title
		}
		if len(u.RawInput) > 0 {
			it.Args = string(u.RawInput)
		}
		var args struct{ Command string }
		_ = json.Unmarshal([]byte(it.Args), &args)
		if (u.Kind == "execute" || strings.EqualFold(it.Tool, "bash") || strings.EqualFold(it.Tool, "shell")) && args.Command != "" {
			it.Kind = codex.KindCommand
			it.Command = args.Command
			it.CWD = r.info.CWD
		}
		var blocks []struct{ Content struct{ Text string } }
		_ = json.Unmarshal(u.Content, &blocks)
		for _, block := range blocks {
			it.Output += block.Content.Text
		}
		it.Result = it.Output
		it.Status = "inProgress"
		if u.Status == "completed" || u.Status == "failed" {
			it.Status = u.Status
			it.Complete = true
			it.CompletedAt = time.Now()
			it.Duration = it.CompletedAt.Sub(it.StartedAt)
		}
		c.emitItem(r, it)
	}
}

func (r *run) item(key string, kind codex.ItemKind) *codex.Item {
	if it := r.items[key]; it != nil {
		return it
	}
	it := &codex.Item{ID: r.turn.ID + ":" + key, TurnID: r.turn.ID, StartedAt: time.Now(), Kind: kind}
	r.items[key] = it
	r.turn.Items = append(r.turn.Items, it)
	return it
}
func (c *Client) emitItem(r *run, it *codex.Item) {
	method := "item/started"
	if it.Complete {
		method = "item/completed"
	}
	item := params{"id": it.ID, "type": it.Kind, "status": it.Status, "durationMs": it.Duration.Milliseconds()}
	switch it.Kind {
	case codex.KindCommand:
		item["command"] = it.Command
		item["cwd"] = it.CWD
		item["aggregatedOutput"] = it.Output
	case codex.KindDynamicTool:
		item["tool"] = it.Tool
		if it.Args != "" {
			item["arguments"] = json.RawMessage(it.Args)
		}
		if it.Result != "" {
			item["result"] = it.Result
		}
	case codex.KindReasoning:
		item["content"] = it.Detail
	case codex.KindAgentMessage:
		item["text"] = it.Text
	}
	c.emit(method, params{"threadId": r.info.ID, "turnId": r.turn.ID, "item": item})
}

type permission struct {
	run           *run
	id            json.RawMessage
	allow, reject string
}

// DSH sends only a toolCallId in the request. Match its earlier tool_call
// within this exact session so the approval shows the actual arguments.
func (c *Client) ask(conn *acp.Conn, m acp.Message) {
	var p struct {
		SessionID string
		ToolCall  struct{ ToolCallID string }
		Options   []struct{ Kind, OptionID string }
	}
	if json.Unmarshal(m.Params, &p) != nil || p.ToolCall.ToolCallID == "" {
		_ = conn.Reject(m.ID, -32602, "invalid permission request")
		return
	}
	perm := permission{id: m.ID}
	for _, o := range p.Options {
		switch o.Kind {
		case "allow_once":
			perm.allow = o.OptionID
		case "reject_once":
			perm.reject = o.OptionID
		}
	}
	c.mu.Lock()
	id := "dsh:" + p.SessionID
	r := c.active[id]
	if r != nil && r.conn == conn && c.request != nil && perm.allow != "" && perm.reject != "" {
		if it := r.items["tool:"+p.ToolCall.ToolCallID]; it != nil && !it.Complete && it.Tool != "" && it.Args != "" {
			perm.run = r
			c.next++
			key := c.next
			c.approvals[key] = perm
			raw, _ := json.Marshal(params{"threadId": id, "cwd": r.info.CWD, "reason": it.Tool + "\n" + it.Args})
			c.mu.Unlock()
			c.request(codex.ServerRequest{ID: key, Method: "item/permissions/requestApproval", Params: raw})
			return
		}
	}
	c.mu.Unlock()
	_ = conn.Reply(m.ID, params{"outcome": params{"outcome": "cancelled"}})
}

func (c *Client) Respond(id int64, result any) error {
	c.mu.Lock()
	p, ok := c.approvals[id]
	delete(c.approvals, id)
	c.mu.Unlock()
	if !ok {
		return errors.New("DeepSeek 审批已结束")
	}
	decision, _ := result.(params)
	value := p.reject
	if decision["decision"] == "accept" {
		value = p.allow
	}
	return p.run.conn.Reply(p.id, params{"outcome": params{"outcome": "selected", "optionId": value}})
}
func (c *Client) RespondError(id int64, _ int, _ string) error { return c.Respond(id, nil) }
