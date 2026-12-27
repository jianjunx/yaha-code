// Package acp implements the newline-delimited JSON-RPC transport used by
// Agent Client Protocol servers. A prompt can stay pending across many
// notifications and server-initiated permission requests.
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"sync"
)

type Message struct {
	Sequence uint64          `json:"-"` // receive order on this connection
	ID       json.RawMessage `json:"id"`
	Method   string          `json:"method"`
	Params   json.RawMessage `json:"params"`
	Result   json.RawMessage `json:"result"`
	Error    *struct {
		Code    int
		Message string
	} `json:"error"`
}

type Conn struct {
	cmd     *exec.Cmd
	in      io.WriteCloser
	writeMu sync.Mutex
	mu      sync.Mutex
	next    int64
	pending map[string]chan Message
	done    chan struct{}
	err     error
}

// Start delivers incoming requests and notifications in wire order. The
// handler may reply but must not wait for a call on the same connection.
func Start(cmd *exec.Cmd, handle func(*Conn, Message)) (*Conn, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	c := &Conn{cmd: cmd, in: in, pending: make(map[string]chan Message), done: make(chan struct{})}
	go func() {
		s := bufio.NewScanner(out)
		s.Buffer(nil, 32<<20)
		var failure error
		for seq := uint64(1); s.Scan(); seq++ {
			m := Message{Sequence: seq}
			if err := json.Unmarshal(s.Bytes(), &m); err != nil {
				failure = fmt.Errorf("ACP: %w", err)
				break
			}
			if m.Method != "" {
				handle(c, m)
				continue
			}
			c.mu.Lock()
			ch := c.pending[string(m.ID)]
			delete(c.pending, string(m.ID))
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		}
		c.Close()
		failure = errors.Join(failure, s.Err(), cmd.Wait())
		if failure == nil {
			failure = io.EOF
		}
		c.err = failure
		close(c.done)
	}()
	return c, nil
}

func (c *Conn) Done() <-chan struct{} { return c.done }
func (c *Conn) Close() {
	c.in.Close()
	_ = c.cmd.Process.Kill()
}

func (c *Conn) write(m map[string]any) error {
	m["jsonrpc"] = "2.0"
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return json.NewEncoder(c.in).Encode(m)
}

func (c *Conn) Notify(method string, params any) error {
	return c.write(map[string]any{"method": method, "params": params})
}
func (c *Conn) Reply(id json.RawMessage, result any) error {
	return c.write(map[string]any{"id": id, "result": result})
}
func (c *Conn) Reject(id json.RawMessage, code int, message string) error {
	return c.write(map[string]any{"id": id, "error": map[string]any{"code": code, "message": message}})
}

func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	_, err := c.CallSequenced(ctx, method, params, result)
	return err
}

// CallSequenced also reports the reply's position relative to notifications.
// A newer notification may have run before the waiting goroutine wakes up.
func (c *Conn) CallSequenced(ctx context.Context, method string, params, result any) (uint64, error) {
	wait, err := c.Begin(ctx, method, params)
	if err != nil {
		return 0, err
	}
	return wait(ctx, result)
}

// Begin writes before returning, so a later session/cancel cannot overtake
// session/prompt. The caller owns the response's lifetime independently.
func (c *Conn) Begin(ctx context.Context, method string, params any) (func(context.Context, any) (uint64, error), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ch := make(chan Message, 1)
	c.mu.Lock()
	c.next++
	id := c.next
	key := strconv.FormatInt(id, 10)
	c.pending[key] = ch
	c.mu.Unlock()
	forget := func() { c.mu.Lock(); delete(c.pending, key); c.mu.Unlock() }
	if err := c.write(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		forget()
		return nil, err
	}
	return func(ctx context.Context, result any) (uint64, error) {
		var m Message
		select {
		case m = <-ch:
		case <-ctx.Done():
			forget()
			return 0, ctx.Err()
		case <-c.done:
			select {
			case m = <-ch:
			default:
				return 0, c.err
			}
		}
		if m.Error != nil {
			return 0, fmt.Errorf("%s (%d): %s", method, m.Error.Code, m.Error.Message)
		}
		if result == nil {
			return m.Sequence, nil
		}
		return m.Sequence, json.Unmarshal(m.Result, result)
	}, nil
}
