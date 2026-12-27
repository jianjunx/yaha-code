package deepseek

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"my-codex/internal/acp"
	"my-codex/internal/codex"
)

var errBusy = errors.New("DeepSeek 正在执行，请等待完成或先停止当前任务")

type run struct {
	conn  *acp.Conn
	info  codex.SessionInfo
	turn  codex.Turn
	items map[string]*codex.Item
}

func (c *Client) busy(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active[id] != nil
}

func (c *Client) StartTurn(ctx context.Context, id, text string, opts codex.TurnOptions) (string, error) {
	c.op.Lock()
	defer c.op.Unlock()
	if c.busy(id) {
		return "", errBusy
	}
	info, _, err := c.history.read(id, false)
	if err != nil {
		return "", err
	}
	if err = c.resume(ctx, info, opts.Permission, opts.DSHTeam); err != nil {
		return "", err
	}
	if len(opts.Images) > 0 && !c.images {
		return "", errors.New("当前 DeepSeek 配置不支持图片输入")
	}
	if err = c.configure(ctx, id, info.SessionID, opts); err != nil {
		return "", err
	}
	now := time.Now()
	tid := fmt.Sprintf("dsh-%d", now.UnixNano())
	user := &codex.Item{ID: tid + "-user", TurnID: tid, Kind: codex.KindUserMessage, Text: text, StartedAt: now, Complete: true}
	var blocks []params
	if text != "" {
		blocks = append(blocks, params{"type": "text", "text": text})
	}
	for _, path := range opts.Images {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		mime := http.DetectContentType(b)
		if !strings.HasPrefix(mime, "image/") {
			return "", errors.New("无法识别图片格式")
		}
		blocks = append(blocks, params{"type": "image", "mimeType": mime, "data": base64.StdEncoding.EncodeToString(b)})
		user.Inputs = append(user.Inputs, codex.UserPart{Type: "localImage", Path: path})
	}
	info.Model = c.sessionOption(id, "model").CurrentValue
	r := &run{conn: c.conn, info: info, items: map[string]*codex.Item{}, turn: codex.Turn{ID: tid, StartedAt: now, Items: []*codex.Item{user}}}
	c.mu.Lock()
	c.active[id] = r
	c.mu.Unlock()
	c.emit("turn/started", params{"threadId": id, "turn": params{"id": tid}})
	wait, err := c.conn.Begin(ctx, "session/prompt", params{"sessionId": info.SessionID, "prompt": blocks})
	if err != nil {
		c.finish(r, "", err)
		return "", err
	}
	go func() {
		var res struct{ StopReason string }
		_, err := wait(context.Background(), &res)
		c.finish(r, res.StopReason, err)
	}()
	return tid, nil
}

func (c *Client) finish(r *run, reason string, err error) {
	id := r.info.ID
	c.mu.Lock()
	t := &r.turn
	t.CompletedAt = time.Now()
	t.Duration = t.CompletedAt.Sub(t.StartedAt)
	t.Status = "completed"
	if reason == "cancelled" {
		t.Status = "interrupted"
	} else if err != nil {
		t.Status = "failed"
		t.Error = err.Error()
	} else if reason != "end_turn" {
		t.Status = "failed"
		t.Error = "DeepSeek 提前停止: " + reason
	}
	for _, it := range t.Items {
		if !it.Complete {
			it.Complete = true
			if it.Status == "inProgress" {
				it.Status = "failed"
			}
			c.emitItem(r, it)
		}
	}
	for k, p := range c.approvals {
		if p.run == r {
			delete(c.approvals, k)
			c.emit("serverRequest/resolved", params{"threadId": id, "requestId": k})
		}
	}
	r.items = nil // no more updates once the prompt has settled
	c.mu.Unlock()
	err = c.history.save(r.info, func(info *codex.SessionInfo) {
		info.UpdatedAt = t.CompletedAt
		info.Model = r.info.Model
		if info.Preview == "" {
			info.Preview = t.Items[0].Text
		}
	}, t)
	if err != nil {
		t.Error += " 保存 DeepSeek 历史失败: " + err.Error()
	}
	result := params{"id": t.ID, "status": t.Status, "durationMs": t.Duration.Milliseconds()}
	if t.Error != "" {
		result["error"] = params{"message": t.Error}
	}
	c.mu.Lock()
	delete(c.active, id)
	c.mu.Unlock()
	c.emit("turn/completed", params{"threadId": id, "turn": result})
}
func (c *Client) SteerTurn(context.Context, string, string, string, codex.TurnOptions) error {
	return errBusy
}
func (c *Client) InterruptTurn(ctx context.Context, id, tid string) error {
	// Do not let a click during session/resume overtake the prompt.
	c.op.Lock()
	defer c.op.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	r := c.active[id]
	c.mu.Unlock()
	if r == nil || tid != "" && tid != r.turn.ID {
		return nil
	}
	if err := r.conn.Notify("session/cancel", params{"sessionId": r.info.SessionID}); err != nil {
		return err
	}
	c.mu.Lock()
	pending := map[int64]permission{}
	for key, p := range c.approvals {
		if p.run == r {
			pending[key] = p
			delete(c.approvals, key)
		}
	}
	c.mu.Unlock()
	for key, p := range pending {
		_ = r.conn.Reply(p.id, params{"outcome": params{"outcome": "cancelled"}})
		c.emit("serverRequest/resolved", params{"threadId": id, "requestId": key})
	}
	return nil
}
