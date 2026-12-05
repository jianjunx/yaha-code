// Package claude speaks to the Claude Code CLI: it starts `claude` in its
// stream-json mode, one process per conversation, and narrows the events it
// prints into the thread/turn/item shapes the window already draws for Codex.
package claude

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	// ErrBinaryNotFound reports that no Claude Code CLI could be located.
	ErrBinaryNotFound = errors.New("找不到 Claude Code：请安装 claude CLI，或通过 CLAUDE_PATH 指定路径")
	// ErrNotSupported is returned for Codex-only methods.
	ErrNotSupported = errors.New("Claude Code 不支持这个操作")
)

// Available reports whether the CLI can be found.
func Available() bool {
	_, err := findBinary("")
	return err == nil
}

// FindBinary locates the claude executable: an explicit path, $CLAUDE_PATH,
// PATH, the login shell's PATH, then the usual install spots.
func FindBinary(explicit string) (string, error) {
	return findBinary(explicit)
}

func findBinary(explicit string) (string, error) {
	if explicit != "" {
		if isExecutable(explicit) {
			return explicit, nil
		}
		return "", errors.New("claude not executable: " + explicit)
	}
	if p := os.Getenv("CLAUDE_PATH"); p != "" && isExecutable(p) {
		return p, nil
	}
	if p, err := exec.LookPath("claude"); err == nil && isExecutable(p) {
		return p, nil
	}
	if p, _ := loginShellPath(); p != "" {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		"/opt/homebrew/bin/claude",
		"/usr/local/bin/claude",
		filepath.Join(home, ".local", "bin", "claude"),
		filepath.Join(home, ".bun", "bin", "claude"),
		filepath.Join(home, ".npm-global", "bin", "claude"),
		filepath.Join(home, ".claude", "local", "claude"),
	}
	if runtime.GOOS == "windows" {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", "claude.exe"))
	}
	for _, p := range candidates {
		if isExecutable(p) {
			return p, nil
		}
	}
	return "", ErrBinaryNotFound
}

// Finder-launched apps do not inherit the version managers' paths from a
// login shell, so the shell is asked once where claude really is.
var loginOnce struct {
	sync.Once
	path string
}

func loginShellPath() (string, string) {
	loginOnce.Do(func() {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/zsh"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, shell, "-lic", `printf '\000%s\000' "$(command -v claude)"`)
		out, err := cmd.Output()
		if err != nil {
			return
		}
		for _, part := range strings.Split(string(out), "\x00") {
			if strings.HasPrefix(part, "/") && isExecutable(part) {
				loginOnce.path = part
				return
			}
		}
	})
	return loginOnce.path, ""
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

// Version asks the CLI for its version; an answer also proves it runs.
func Version(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// authStatus is the subset of `claude auth status` the window shows.
type authStatus struct {
	LoggedIn   bool   `json:"loggedIn"`
	AuthMethod string `json:"authMethod"`
	Provider   string `json:"apiProvider"`
}

func readAuthStatus(path string) (authStatus, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "auth", "status")
	out, err := cmd.Output()
	if err != nil {
		return authStatus{}, false
	}
	var st authStatus
	if json.Unmarshal(out, &st) != nil {
		return authStatus{}, false
	}
	return st, true
}

// claudeSettings is the slice of ~/.claude/settings.json the engine reads.
type claudeSettings struct {
	Model string            `json:"model"`
	Env   map[string]string `json:"env"`
}

func readSettings() claudeSettings {
	home, _ := os.UserHomeDir()
	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		return claudeSettings{}
	}
	var s claudeSettings
	_ = json.Unmarshal(data, &s)
	return s
}

// configuredModel is the model the CLI would use on its own.
func configuredModel() string {
	s := readSettings()
	if m := s.Model; m != "" {
		return m
	}
	return s.Env["ANTHROPIC_MODEL"]
}
