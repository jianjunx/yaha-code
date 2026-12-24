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
	// reader uses only mu so that it can always deliver pending RPC replies.
	op       sync.Mutex
	conn     *acp.Conn
	sessions map[string][]option
	images   bool

	mu        sync.Mutex
	active    map[string]*run
	next      int64
	approvals map[int64]permission
	models    []codex.Model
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

func (c *Client) connect(ctx context.Context) error {
	select {
	case <-c.done:
		return errors.New("DeepSeek 已关闭")
	default:
	}
	if c.conn != nil {
		select {
		case <-c.conn.Done():
		default:
			return nil
		}
	}
	c.mu.Lock()
	c.stderr = ""
	c.mu.Unlock()
	cmd := exec.Command(c.path, "--profile", "acp")
	cmd.Dir = c.dir
	// Finder may lack the Node installation alongside the npm launcher.
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(c.path)+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Stderr = diagnostics{c}
	conn, err := acp.Start(cmd, c.handle)
	if err != nil {
		return err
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
	c.sessions = map[string][]option{}
	c.conn = conn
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
