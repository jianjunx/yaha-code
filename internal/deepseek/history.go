package deepseek

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
)

// ACP resume restores context but never replays it. Keep only sessions
// created here. The first JSON record is a cheap sidebar index; each
// subsequent record is a finished turn, independent of DSH's private log.
type history struct {
	dir string
	mu  sync.Mutex
}

func (h *history) path(id string) string {
	return filepath.Join(h.dir, fmt.Sprintf("%x.jsonl", sha256.Sum256([]byte(id))))
}

func readInfo(d *json.Decoder) (codex.SessionInfo, error) {
	var info codex.SessionInfo
	err := d.Decode(&info)
	info.Agent = string(agentapi.KindDeepSeek)
	if err == nil && (info.ID != "dsh:"+info.SessionID || info.SessionID == "" || !filepath.IsAbs(info.CWD)) {
		err = errors.New("无效的 DeepSeek 会话")
	}
	return info, err
}

func (c *Client) ListThreads(ctx context.Context, archived bool, limit int) ([]codex.SessionInfo, error) {
	h := &c.history
	h.mu.Lock()
	defer h.mu.Unlock()
	files, err := os.ReadDir(h.dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var infos []codex.SessionInfo
	for _, f := range files {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !f.Type().IsRegular() || !strings.HasSuffix(f.Name(), ".jsonl") {
			continue
		}
		file, err := os.Open(filepath.Join(h.dir, f.Name()))
		if err != nil {
			continue
		}
		info, err := readInfo(json.NewDecoder(file))
		file.Close()
		if err == nil && info.Archived == archived && filepath.Base(h.path(info.ID)) == f.Name() {
			infos = append(infos, info)
		}
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].UpdatedAt.After(infos[j].UpdatedAt) })
	if limit > 0 && len(infos) > limit {
		infos = infos[:limit]
	}
	return infos, nil
}

func (h *history) read(id string, full bool) (codex.SessionInfo, []codex.Turn, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f, err := os.Open(h.path(id))
	if err != nil {
		return codex.SessionInfo{}, nil, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	info, err := readInfo(d)
	if err != nil {
		return info, nil, err
	}
	if info.ID != id {
		return info, nil, errors.New("DeepSeek 会话 ID 不匹配")
	}
	var turns []codex.Turn
	for full {
		var t codex.Turn
		if err = d.Decode(&t); err == io.EOF {
			break
		} else if err != nil {
			return info, nil, err
		}
		turns = append(turns, t)
	}
	return info, turns, nil
}

// Replace atomically, preserving old turns without decoding tool payloads.
func (h *history) save(info codex.SessionInfo, change func(*codex.SessionInfo), turn *codex.Turn) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := os.MkdirAll(h.dir, 0700); err != nil {
		return err
	}
	path := h.path(info.ID)
	var rest io.Reader
	if change != nil {
		old, err := os.Open(path)
		if err != nil {
			return err
		}
		defer old.Close()
		d := json.NewDecoder(old)
		info, err = readInfo(d)
		if err != nil {
			return err
		}
		change(&info)
		rest = io.MultiReader(d.Buffered(), old)
	} else if _, err := os.Stat(path); !os.IsNotExist(err) {
		return errors.New("DeepSeek 会话文件已存在或不可访问")
	}
	tmp, err := os.CreateTemp(h.dir, ".saving-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	enc := json.NewEncoder(tmp)
	header, err := json.Marshal(info)
	if err == nil {
		if rest == nil {
			header = append(header, '\n')
		}
		_, err = tmp.Write(header)
	}
	if err == nil && rest != nil {
		_, err = io.Copy(tmp, rest)
	}
	if err == nil && turn != nil {
		err = enc.Encode(turn)
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (c *Client) SetThreadName(_ context.Context, id, name string) error {
	return c.history.save(codex.SessionInfo{ID: id}, func(i *codex.SessionInfo) { i.Name = name }, nil)
}
func (c *Client) ArchiveThread(_ context.Context, id string, archive bool) error {
	return c.history.save(codex.SessionInfo{ID: id}, func(i *codex.SessionInfo) { i.Archived = archive }, nil)
}
func (c *Client) DeleteThread(ctx context.Context, id string) error {
	c.op.Lock()
	defer c.op.Unlock()
	if c.busy(id) {
		return errBusy
	}
	if _, ok := c.sessionOptions(id); ok {
		select {
		case <-c.conn.Done():
		default:
			if err := c.conn.Call(ctx, "session/close", params{"sessionId": strings.TrimPrefix(id, "dsh:")}, nil); err != nil {
				return err
			}
		}
		c.mu.Lock()
		delete(c.sessions, id)
		c.mu.Unlock()
	}
	c.history.mu.Lock()
	defer c.history.mu.Unlock()
	return os.Remove(c.history.path(id))
}
func (c *Client) ListTurns(_ context.Context, id string, limit int) ([]codex.Turn, error) {
	_, turns, err := c.history.read(id, true)
	if limit > 0 && len(turns) > limit {
		turns = turns[len(turns)-limit:]
	}
	return turns, err
}
func (c *Client) OpenThread(ctx context.Context, id string) (codex.SessionInfo, []codex.Turn, bool, error) {
	info, turns, err := c.history.read(id, true)
	return info, turns, false, err
}
func (c *Client) ResumeThread(ctx context.Context, id string, _ codex.ResumeOptions) (codex.SessionInfo, []codex.Turn, error) {
	info, turns, err := c.history.read(id, true)
	if err == nil {
		c.op.Lock()
		defer c.op.Unlock()
		err = c.resume(ctx, info, "", "")
	}
	return info, turns, err
}
func (c *Client) StartThread(ctx context.Context, opts codex.ThreadOptions) (codex.SessionInfo, error) {
	c.op.Lock()
	defer c.op.Unlock()
	var info codex.SessionInfo
	cwd, err := filepath.Abs(opts.CWD)
	if err != nil {
		return info, err
	}
	mode, err := permissionMode(opts.Permission, false)
	if err != nil {
		return info, err
	}
	if err = c.connect(ctx, mode, opts.DSHTeam); err != nil {
		return info, err
	}
	servers, err := c.mcpServers()
	if err != nil {
		return info, err
	}
	var res session
	if err = c.conn.Call(ctx, "session/new", params{"cwd": cwd, "mcpServers": servers}, &res); err != nil {
		return info, err
	}
	if res.SessionID == "" {
		return info, errors.New("DeepSeek 未返回 sessionId")
	}
	if err := c.verifyPermission(res.SessionID); err != nil {
		return info, err
	}
	now := time.Now()
	info = codex.SessionInfo{DSHManaged: mode != "", ID: "dsh:" + res.SessionID, SessionID: res.SessionID, CWD: cwd, CreatedAt: now, UpdatedAt: now, Agent: string(c.Kind()), Status: "idle"}
	if err = c.history.save(info, nil, nil); err != nil {
		return info, err
	}
	c.setSessionOptions(info.ID, res)
	return info, nil
}
func (c *Client) resume(ctx context.Context, i codex.SessionInfo, requested, team string) error {
	mode, err := c.prepareMode(i, requested)
	if err != nil {
		return err
	}
	if err := c.connect(ctx, mode, team); err != nil {
		return err
	}
	if _, ok := c.sessionOptions(i.ID); ok {
		return nil
	}
	servers, err := c.mcpServers()
	if err != nil {
		return err
	}
	var res session
	if err := c.conn.Call(ctx, "session/resume", params{"sessionId": i.SessionID, "cwd": i.CWD, "mcpServers": servers}, &res); err != nil {
		return err
	}
	if err := c.verifyPermission(i.SessionID); err != nil {
		return err
	}
	c.setSessionOptions(i.ID, res)
	return nil
}
