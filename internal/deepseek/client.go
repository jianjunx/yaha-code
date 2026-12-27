// Package deepseek adapts DeepSeek Harness's ACP profile to Yaha's Backend.
package deepseek

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"my-codex/internal/acp"
	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
)

type params = map[string]any
type session struct {
	sequence      uint64
	SessionID     string
	ConfigOptions []option
}

type Client struct {
	path, dir string
	history   history
	done      chan struct{}
	notify    func(string, json.RawMessage)
	request   func(codex.ServerRequest)

	// Serialize setup and configuration, never the prompt lifetime. The
	// reader never takes op so it can always deliver pending RPC replies.
	op                        sync.Mutex
	conn                      *acp.Conn
	config                    [5]stamp
	mode, team, permissionDir string
	images                    bool

	publishMu sync.Mutex // preserve model notification order without holding mu across callbacks
	mu        sync.Mutex
	sessions  map[string]session // immutable snapshots shared with the ACP reader
	active    map[string]*run
	next      int64
	approvals map[int64]permission
	models    []codex.Model
	servers   []agentapi.MCPServer
	stderr    string
}

func FindBinary() (string, error) {
	if path := os.Getenv("DSH_PATH"); path != "" {
		return exec.LookPath(path)
	}
	if path, err := exec.LookPath("dsh"); err == nil {
		return path, nil
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".local/bin"), filepath.Join(home, ".npm-global/bin")} {
		if path, err := exec.LookPath(filepath.Join(dir, "dsh")); err == nil {
			return path, nil
		}
	}
	if shell := os.Getenv("SHELL"); shell != "" && runtime.GOOS != "windows" {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		out, _ := exec.CommandContext(ctx, shell, "-lic", `printf '\000%s\000' "$(command -v dsh)"`).Output()
		for _, p := range strings.Split(string(out), "\x00") {
			if filepath.IsAbs(p) {
				if path, err := exec.LookPath(p); err == nil {
					return path, nil
				}
			}
		}
	}
	return "", errors.New("找不到 DeepSeek Harness，请安装 @deepseek-ai/dsh 或设置 DSH_PATH")
}

func Start(dir, path string) (agentapi.Backend, error) {
	if path == "" {
		var err error
		path, err = FindBinary()
		if err != nil {
			return nil, err
		}
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return newClient(path, dir, filepath.Join(root, "yaha-code", "deepseek")), nil
}
func newClient(path, dir, store string) *Client {
	return &Client{path: path, dir: dir, history: history{dir: store}, done: make(chan struct{}), active: map[string]*run{}, approvals: map[int64]permission{}, next: 1 << 42}
}
func (c *Client) Kind() agentapi.Kind   { return agentapi.KindDeepSeek }
func (c *Client) Label() string         { return "DeepSeek Harness" }
func (c *Client) BinaryPath() string    { return c.path }
func (c *Client) Done() <-chan struct{} { return c.done }
func (c *Client) SetHooks(n func(string, json.RawMessage), r func(codex.ServerRequest), _ func(string)) {
	c.notify = n
	c.request = r
}
func (c *Client) emit(method string, v any) {
	if c.notify != nil {
		b, _ := json.Marshal(v)
		c.notify(method, b)
	}
}
func (c *Client) Initialize(context.Context, codex.ClientInfo) error { return nil } // lazy, like Claude
func (c *Client) Close() error {
	c.op.Lock()
	defer c.op.Unlock()
	select {
	case <-c.done:
		return nil
	default:
		close(c.done)
	}
	if c.conn != nil {
		c.conn.Close()
	}
	return nil
}
func (c *Client) Stderr() string { c.mu.Lock(); defer c.mu.Unlock(); return c.stderr }

type diagnostics struct{ c *Client }

func (d diagnostics) Write(b []byte) (int, error) {
	d.c.mu.Lock()
	defer d.c.mu.Unlock()
	s := d.c.stderr + string(b)
	d.c.stderr = s[max(0, len(s)-4096):]
	return len(b), nil
}

func (c *Client) connect(ctx context.Context, mode, team string) error {
	select {
	case <-c.done:
		return errors.New("DeepSeek 已关闭")
	default:
	}
	if team != "" && team != "on" && team != "off" {
		return errors.New("无效的团队协作选项")
	}
	current := configStamp()
	if c.conn != nil {
		select {
		case <-c.conn.Done():
		default:
			c.mu.Lock()
			busy := len(c.active) > 0
			c.mu.Unlock()
			changed := mode != c.mode || team != c.team
			if busy && changed {
				return errors.New("其他 DeepSeek 任务执行中，请在完成后重试切换权限或协作模式")
			}
			if busy || (current == c.config && !changed) {
				return nil
			}
			c.conn.Close()
			select {
			case <-c.conn.Done():
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	c.mu.Lock()
	c.stderr = ""
	c.mu.Unlock()
	cmd := exec.Command(c.path, "--profile", "acp")
	if current[2].Size > 0 || current[3].Size > 0 {
		patch, err := c.providerPatch(ctx)
		if err != nil {
			return err
		}
		if patch != "" {
			defer os.Remove(patch)
			cmd.Args = append(cmd.Args, "--patch", patch)
		}
	}
	var dir string
	if mode != "" || team != "" {
		var err error
		dir, err = permissionPatch(mode, team)
		if err != nil {
			return err
		}
		cmd.Args = append(cmd.Args, "--patch", filepath.Join(dir, "permission.yml"))
	}
	cmd.Dir = c.dir
	// Finder may lack the Node installation alongside the npm launcher.
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(c.path)+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Stderr = diagnostics{c}
	conn, err := acp.Start(cmd, c.handle)
	if err != nil {
		if dir != "" {
			os.RemoveAll(dir)
		}
		return err
	}
	if dir != "" {
		go func() { <-conn.Done(); os.RemoveAll(dir) }()
	}
	var hello struct {
		ProtocolVersion   int
		AgentCapabilities struct {
			PromptCapabilities  struct{ Image bool }
			SessionCapabilities struct{ Resume json.RawMessage }
		}
	}
	err = conn.Call(ctx, "initialize", params{"protocolVersion": 1, "clientCapabilities": params{}, "clientInfo": params{"name": "yaha-code", "version": "0.2.0"}}, &hello)
	if err != nil {
		conn.Close()
		return fmt.Errorf("DeepSeek ACP 启动失败: %w %s", err, strings.TrimSpace(c.Stderr()))
	}
	if hello.ProtocolVersion != 1 || len(hello.AgentCapabilities.SessionCapabilities.Resume) == 0 {
		conn.Close()
		return errors.New("需要支持 session/resume 的 DeepSeek Harness ACP v1")
	}
	c.images = hello.AgentCapabilities.PromptCapabilities.Image
	c.mode, c.team, c.permissionDir = mode, team, dir
	// On first launch Harness creates its ACP patch and package manifest
	// during initialization. Those files already belong to this connection.
	if current[1] == (stamp{}) && current[4] == (stamp{}) {
		initialized := configStamp()
		current[1], current[4] = initialized[1], initialized[4]
	}
	c.config = current
	// The reader must never wait for op while op is waiting for a reply.
	c.mu.Lock()
	c.sessions = map[string]session{}
	c.conn = conn
	c.mu.Unlock()
	return nil
}

func (c *Client) ListModels(context.Context) ([]codex.Model, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.models, nil
}
func (c *Client) ReadAccount(context.Context) (codex.Account, bool, error) {
	return codex.Account{}, false, nil
}
func (c *Client) ReadConfig(context.Context) (codex.Config, error) { return codex.Config{}, nil }
func (c *Client) ReadRateLimits(context.Context) (codex.RateLimits, error) {
	return codex.RateLimits{}, errors.New("DeepSeek ACP 不提供账户额度")
}

func (c *Client) SetPreferences(prefs agentapi.Preferences) {
	c.mu.Lock()
	c.servers = prefs.Servers
	c.mu.Unlock()
}

func (c *Client) mcpServers() ([]params, error) {
	c.mu.Lock()
	servers := c.servers
	c.mu.Unlock()
	out := make([]params, 0, len(servers))
	for _, s := range servers {
		if s.Disabled {
			continue
		}
		if s.URL != "" {
			out = append(out, params{"type": "http", "name": s.Name, "url": s.URL, "headers": []any{}})
			continue
		}
		command, err := exec.LookPath(s.Command)
		if err != nil || !filepath.IsAbs(command) {
			return nil, fmt.Errorf("MCP %s 需要可执行文件的绝对路径或 PATH 中的命令", s.Name)
		}
		out = append(out, params{"name": s.Name, "command": command, "args": append([]string{}, s.Args...), "env": []any{}})
	}
	return out, nil
}
