// Package codex speaks to the Codex app-server over its stdio JSON-RPC
// transport. It starts the process, performs the initialize handshake and
// exposes the thread/turn methods the app needs, plus the notification and
// approval traffic the server sends back.
package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// RPCError is a JSON-RPC error returned for a request.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s (code %d)", e.Message, e.Code)
}

// ServerRequest is a request the server sends the client. The client must
// answer it with Respond or RespondError, possibly frames later.
type ServerRequest struct {
	ID     int64
	Method string
	Params json.RawMessage
}

type rawMessage struct {
	ID     *int64          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *RPCError       `json:"error"`
}

// Client is a connection to a running `codex app-server` process.
type Client struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser

	writeMu sync.Mutex
	nextID  atomic.Int64

	mu      sync.Mutex
	pending map[int64]chan rawMessage
	closed  bool

	// Notify receives every server notification on the reader goroutine.
	Notify func(method string, params json.RawMessage)
	// Request receives server-to-client requests on the reader goroutine. The
	// handler may return immediately and answer later through Respond.
	Request func(req ServerRequest)
	// Log receives diagnostics, including the server's stderr.
	Log func(string)

	stderr *ringBuffer
	done   chan struct{}
	err    error
}

type ringBuffer struct {
	mu   sync.Mutex
	data []byte
	max  int
}

func (r *ringBuffer) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.data = append(r.data, p...)
	if r.max > 0 && len(r.data) > r.max {
		r.data = r.data[len(r.data)-r.max:]
	}
	return len(p), nil
}

func (r *ringBuffer) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.data)
}

// Options configures the process.
type Options struct {
	// Path to the codex executable. Empty finds one.
	Path string
	// Dir is the working directory of the server process.
	Dir string
	// Env adds environment variables on top of the current ones.
	Env []string
	// Args are extra arguments passed after `app-server`.
	Args []string
}

// Start launches `codex app-server` and returns a connected client.
func Start(opts Options) (*Client, error) {
	path, searchPath, err := findBinary(opts.Path)
	if err != nil {
		return nil, err
	}
	args := append([]string{"app-server"}, opts.Args...)
	cmd := exec.Command(path, args...)
	cmd.Dir = opts.Dir
	env := os.Environ()
	if searchPath == "" {
		searchPath = os.Getenv("PATH")
	}
	env = append(env, "PATH="+filepath.Dir(path)+string(os.PathListSeparator)+searchPath)
	env = append(env, "RUST_BACKTRACE=1")
	env = append(env, opts.Env...)
	cmd.Env = env
	cmd.Stderr = nil

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	c := &Client{
		cmd:     cmd,
		stdin:   stdin,
		pending: make(map[int64]chan rawMessage),
		stderr:  &ringBuffer{max: 16 << 10},
		done:    make(chan struct{}),
	}
	cmd.Stderr = c.stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start codex app-server: %w", err)
	}
	go c.readLoop(stdout)
	go func() {
		err := cmd.Wait()
		c.mu.Lock()
		c.closed = true
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.err = err
		c.mu.Unlock()
		close(c.done)
	}()
	return c, nil
}

func (c *Client) readLoop(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		line := sc.Bytes()
		// A blank line says nothing; trimming its copy would cost the
		// whole line in allocation on every message the engine sends.
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var msg rawMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			c.logf("codex: bad message: %v (%s)", err, truncate(string(line), 200))
			continue
		}
		switch {
		case msg.Method != "" && msg.ID != nil:
			if c.Request != nil {
				c.Request(ServerRequest{ID: *msg.ID, Method: msg.Method, Params: msg.Params})
			} else {
				c.RespondError(*msg.ID, -32601, "no handler for "+msg.Method)
			}
		case msg.Method != "":
			if c.Notify != nil {
				c.Notify(msg.Method, msg.Params)
			}
		case msg.ID != nil:
			c.mu.Lock()
			ch := c.pending[*msg.ID]
			delete(c.pending, *msg.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- msg
			}
		}
	}
	if err := sc.Err(); err != nil {
		c.logf("codex: read: %v", err)
	}
}

func (c *Client) logf(format string, args ...any) {
	if c.Log != nil {
		c.Log(fmt.Sprintf(format, args...))
	}
}

// ErrClosed reports that the server process is gone.
var ErrClosed = errors.New("codex app-server is not running")

// Call sends a request and waits for its result.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	select {
	case <-c.done:
		return fmt.Errorf("%w: %s", ErrClosed, strings.TrimSpace(c.stderr.String()))
	default:
	}
	id := c.nextID.Add(1)
	payload := map[string]any{"method": method, "id": id}
	if params != nil {
		payload["params"] = params
	}
	ch := make(chan rawMessage, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	c.pending[id] = ch
	c.mu.Unlock()

	if err := c.write(payload); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return err
	}
	select {
	case msg, ok := <-ch:
		if !ok {
			return ErrClosed
		}
		if msg.Error != nil {
			return msg.Error
		}
		if result != nil && len(msg.Result) > 0 {
			if err := json.Unmarshal(msg.Result, result); err != nil {
				return fmt.Errorf("decode %s result: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	case <-c.done:
		return ErrClosed
	}
}

// NotifyServer sends a notification (a request without an id).
func (c *Client) NotifyServer(method string, params any) error {
	payload := map[string]any{"method": method}
	if params != nil {
		payload["params"] = params
	}
	return c.write(payload)
}

// Respond answers a server request.
func (c *Client) Respond(id int64, result any) error {
	return c.write(map[string]any{"id": id, "result": result})
}

// RespondError answers a server request with an error.
func (c *Client) RespondError(id int64, code int, message string) error {
	return c.write(map[string]any{
		"id":    id,
		"error": map[string]any{"code": code, "message": message},
	})
}

func (c *Client) write(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(data)
	if err != nil {
		return fmt.Errorf("write to codex: %w", err)
	}
	return nil
}

// Close terminates the server process.
func (c *Client) Close() error {
	select {
	case <-c.done:
		return nil
	default:
	}
	_ = c.stdin.Close()
	select {
	case <-c.done:
		return nil
	case <-time.After(2 * time.Second):
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		<-c.done
		return nil
	}
}

// Done is closed when the server process exits.
func (c *Client) Done() <-chan struct{} { return c.done }

// Stderr returns the tail of the server's stderr.
func (c *Client) Stderr() string { return c.stderr.String() }

// ErrBinaryNotFound indicates that no installed Codex engine could be located.
var ErrBinaryNotFound = errors.New("找不到 Codex 引擎：请安装 ChatGPT 或 Codex CLI，或通过 CODEX_PATH 指定路径")

// FindBinary locates the codex executable: an explicit path, $CODEX_PATH, the
// ChatGPT app bundle, PATH, login shell PATH, then editor extension caches.
func FindBinary(explicit string) (string, error) {
	path, _, err := findBinary(explicit)
	return path, err
}

// BinaryPath identifies the CLI serving this connection.
func (c *Client) BinaryPath() string {
	if c.cmd == nil {
		return ""
	}
	return c.cmd.Path
}

func findBinary(explicit string) (string, string, error) {
	home, _ := os.UserHomeDir()
	var bundles []string
	if runtime.GOOS == "darwin" {
		for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
			bundles = append(bundles, filepath.Join(dir, "ChatGPT.app", "Contents", "Resources", "codex-cli", "CodexCLI.app", "Contents", "MacOS", "codex"))
		}
	}
	return findBinaryWithBundles(explicit, bundles)
}

func findBinaryWithBundles(explicit string, bundles []string) (string, string, error) {
	if runtime.GOOS == "windows" {
		return findWindowsBinary(explicit)
	}
	if explicit != "" {
		if isExecutable(explicit) {
			return explicit, "", nil
		}
		return "", "", fmt.Errorf("codex not executable: %s", explicit)
	}
	if p := os.Getenv("CODEX_PATH"); p != "" && isExecutable(p) {
		return p, "", nil
	}
	// Prefer the desktop app's maintained engine over potentially stale editor caches.
	for _, p := range bundles {
		if isExecutable(p) {
			return p, "", nil
		}
	}
	if p, err := exec.LookPath("codex"); err == nil {
		return p, "", nil
	}
	if path, searchPath := loginShellCodex(); path != "" {
		return path, searchPath, nil
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		"/opt/homebrew/bin/codex",
		"/usr/local/bin/codex",
		filepath.Join(home, ".local", "bin", "codex"),
		filepath.Join(home, ".bun", "bin", "codex"),
		filepath.Join(home, ".npm-global", "bin", "codex"),
	}
	for _, p := range candidates {
		if isExecutable(p) {
			return p, "", nil
		}
	}
	// Codex for VS Code and Zed cache the CLI per version.
	patterns := []string{
		filepath.Join(home, "Library", "Application Support", "Code", "agent-host", "sdk-cache", "codex", "*", runtime.GOOS+"-"+runtime.GOARCH, "node_modules", "@openai", "codex-"+runtime.GOOS+"-"+runtime.GOARCH, "vendor", "*", "bin", "codex"),
		filepath.Join(home, "Library", "Application Support", "Zed", "external_agents", "*", "codex-acp", "node_modules", "@openai", "codex", "vendor", "*", "bin", "codex"),
	}
	var found []string
	for _, pat := range patterns {
		matches, _ := filepath.Glob(pat)
		for _, m := range matches {
			if isExecutable(m) {
				found = append(found, m)
			}
		}
	}
	if len(found) > 0 {
		return found[len(found)-1], "", nil
	}
	return "", "", ErrBinaryNotFound
}

// Finder-launched apps do not inherit version-manager paths from the user's shell.
func loginShellCodex() (string, string) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-lic", `printf '\000%s\000%s\000' "$PATH" "$(command -v codex)"`)
	output, err := cmd.Output()
	if err != nil {
		return "", ""
	}
	parts := strings.Split(string(output), "\x00")
	if len(parts) < 4 {
		return "", ""
	}
	searchPath, path := parts[len(parts)-3], parts[len(parts)-2]
	if !filepath.IsAbs(path) || !isExecutable(path) {
		return "", ""
	}
	return path, searchPath
}

func findWindowsBinary(explicit string) (string, string, error) {
	candidates := []string{explicit}
	if explicit == "" {
		candidates = []string{os.Getenv("CODEX_PATH"), "codex.exe"}
		if shim, err := exec.LookPath("codex"); err == nil {
			candidates = append(candidates, shim)
		}
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		path, err := exec.LookPath(candidate)
		if err != nil {
			continue
		}
		if strings.EqualFold(filepath.Ext(path), ".exe") && isExecutable(path) {
			return path, "", nil
		}
		// The npm launchers sit beside node_modules. Start the native binary
		// directly so arguments are never interpreted by cmd.exe.
		pkg := "codex-win32-" + runtime.GOARCH
		if runtime.GOARCH == "amd64" {
			pkg = "codex-win32-x64"
		}
		for _, modules := range []string{filepath.Join(filepath.Dir(path), "node_modules"), filepath.Join(filepath.Dir(path), "node_modules", "@openai", "codex", "node_modules")} {
			matches, _ := filepath.Glob(filepath.Join(modules, "@openai", pkg, "vendor", "*", "bin", "codex.exe"))
			legacy, _ := filepath.Glob(filepath.Join(modules, "@openai", pkg, "vendor", "*", "codex", "codex.exe"))
			for _, binary := range append(matches, legacy...) {
				if isExecutable(binary) {
					return binary, "", nil
				}
			}
		}
	}
	if explicit != "" {
		return "", "", fmt.Errorf("codex not executable: %s", explicit)
	}
	return "", "", ErrBinaryNotFound
}

func isExecutable(path string) bool {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Ext(path), ".exe")
	}
	return st.Mode()&0o111 != 0
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
