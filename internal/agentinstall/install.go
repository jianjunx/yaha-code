// Package agentinstall shares CLI installations with the login shell.
package agentinstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"my-codex/internal/agentapi"
)

type spec struct{ pkg, bin, override string }

var packages = map[agentapi.Kind]spec{
	agentapi.KindCodex:    {"@openai/codex", "codex", "CODEX_PATH"},
	agentapi.KindClaude:   {"@anthropic-ai/claude-code", "claude", "CLAUDE_PATH"},
	agentapi.KindDeepSeek: {"@deepseek-ai/dsh", "dsh", "DSH_PATH"},
}

func Override(k agentapi.Kind) string {
	if key := packages[k].override; os.Getenv(key) != "" {
		return key
	}
	return ""
}

func root(k agentapi.Kind) (string, error) {
	if _, ok := packages[k]; !ok {
		return "", errors.New("未知的 Agent")
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "yaha-code", "engines", string(k)), nil
}

// Path remembers custom npm prefixes as well as private fallback releases.
func Path(k agentapi.Kind) string {
	dir, err := root(k)
	if err != nil || Override(k) != "" {
		return ""
	}
	name, err := os.ReadFile(filepath.Join(dir, "current"))
	if err != nil {
		return ""
	}
	path := string(name)
	if !filepath.IsAbs(path) {
		if !strings.HasPrefix(path, "release-") || filepath.Base(path) != path {
			return ""
		}
		path = filepath.Join(dir, path, packages[k].bin)
	} else if filepath.Base(path) != packages[k].bin {
		return ""
	}
	if _, err := exec.LookPath(path); err != nil {
		return ""
	}
	return path
}

func Private(k agentapi.Kind, path string) bool {
	dir, err := root(k)
	return err == nil && filepath.Dir(filepath.Dir(path)) == dir
}

// NPMPaths locates the package entry and Node runtime behind a CLI.
// A private release launches via a shell script instead of an npm symlink.
func NPMPaths(k agentapi.Kind, path string) (entry, node string, err error) {
	dir := filepath.Dir(path)
	if Private(k, path) {
		path = filepath.Join(dir, "node_modules", ".bin", packages[k].bin)
		dir = filepath.Join(dir, "runtime")
	}
	entry, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", err
	}
	node, err = exec.LookPath(filepath.Join(dir, "node"))
	if err != nil {
		node, err = exec.LookPath("node")
	}
	return entry, node, err
}

func version(output string) string {
	for _, field := range strings.Fields(output) {
		v := strings.TrimPrefix(field, "v")
		if strings.Count(v, ".") >= 2 && semver.IsValid("v"+v) {
			return v
		}
	}
	return ""
}
func Newer(latest, current string) bool {
	return current != "" && semver.IsValid("v"+current) && semver.Compare("v"+latest, "v"+current) > 0
}

func binaryVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(path)+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	v := version(string(out))
	if v == "" {
		return "", errors.New("无法识别 CLI 版本")
	}
	return v, nil
}

// Finder does not normally inherit the login shell's Node version manager.
// Use the shell's active npm before considering other installed Node versions.
func findNPM(ctx context.Context) (string, error) {
	home, _ := os.UserHomeDir()
	var dirs []string
	if p, err := exec.LookPath("npm"); err == nil {
		return filepath.Dir(p), nil
	}
	if shell := os.Getenv("SHELL"); filepath.IsAbs(shell) {
		sub, cancel := context.WithTimeout(ctx, 4*time.Second)
		out, _ := exec.CommandContext(sub, shell, "-lic", `printf '\000%s\000' "$(command -v npm)"`).Output()
		cancel()
		for _, p := range strings.Split(string(out), "\x00") {
			if filepath.IsAbs(p) && filepath.Base(p) == "npm" {
				if _, err := exec.LookPath(p); err == nil {
					return filepath.Dir(p), nil
				}
			}
		}
	}
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin")
	nvm := os.Getenv("NVM_DIR")
	if nvm == "" {
		nvm = filepath.Join(home, ".nvm")
	}
	bins, _ := filepath.Glob(filepath.Join(nvm, "versions/node/v*/bin"))
	dirs = append(dirs, bins...)
	var best, ver string
	seen := map[string]bool{}
	for _, dir := range dirs {
		if seen[dir] || !filepath.IsAbs(dir) {
			continue
		}
		seen[dir] = true
		if _, err := exec.LookPath(filepath.Join(dir, "npm")); err != nil {
			continue
		}
		v, err := binaryVersion(ctx, filepath.Join(dir, "node"))
		if err == nil && (best == "" || Newer(v, ver)) {
			best, ver = dir, v
		}
	}
	if best == "" {
		return "", errors.New("请先安装 Node.js 和 npm")
	}
	return best, nil
}

func npm(ctx context.Context, bin, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, filepath.Join(bin, "npm"), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.WaitDelay = 3 * time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", fmt.Errorf("npm 超时，请检查网络后重试: %w", ctx.Err())
	}
	if err != nil {
		if permissionError(string(out)) {
			return "", os.ErrPermission
		}
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		for _, l := range lines {
			if strings.HasPrefix(l, "npm error") {
				return "", errors.New(l)
			}
		}
		return "", fmt.Errorf("npm: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func latest(ctx context.Context, k agentapi.Kind, bin string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	out, err := npm(ctx, bin, home, "view", packages[k].pkg+"@latest", "version", "--fetch-retries=0", "--loglevel=error")
	if err != nil {
		return "", err
	}
	if v := version(out); v != "" {
		return v, nil
	}
	return "", errors.New("未能获取最新版本")
}

func Check(ctx context.Context, k agentapi.Kind, path string) (current, available string, err error) {
	if BundledCodex(k, path) {
		return "", "", nil
	}
	current, err = binaryVersion(ctx, path)
	if err != nil {
		return
	}
	bin, err := findNPM(ctx)
	if err != nil {
		return
	}
	available, err = latest(ctx, k, bin)
	return
}

func permissionError(msg string) bool {
	for _, code := range []string{"EACCES", "EPERM", "EROFS"} {
		if strings.Contains(msg, code) {
			return true
		}
	}
	return false
}

func BundledCodex(k agentapi.Kind, path string) bool {
	if k != agentapi.KindCodex {
		return false
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	return strings.Contains(strings.ToLower(filepath.ToSlash(path)), "/chatgpt.app/contents/")
}

// Prefer the shell's CLI unless the application had to install a newer
// release in a private directory after a denied global upgrade.
func PreferSaved(k agentapi.Kind, detected, saved string) bool {
	if saved == "" || Override(k) != "" || BundledCodex(k, detected) {
		return false
	}
	if detected == "" {
		return true
	}
	if detected == saved {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	current, err := binaryVersion(ctx, detected)
	fallback, e := binaryVersion(ctx, saved)
	return e == nil && (err != nil || Newer(fallback, current))
}

func remember(dir, path string) error {
	f, err := os.CreateTemp(dir, ".current-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(path)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "current"))
}

// Install updates the active CLI in place. Never escalate npm permissions.
// Only packages in the fixed list above can be installed.
func Install(ctx context.Context, k agentapi.Kind, want, active string) (string, string, error) {
	if BundledCodex(k, active) {
		return "", "", errors.New("ChatGPT 内置 Codex 由 ChatGPT 管理")
	}
	dir, err := root(k)
	if err != nil {
		return "", "", err
	}
	if key := Override(k); key != "" {
		return "", "", fmt.Errorf("请先移除自定义路径 %s", key)
	}
	bin, err := findNPM(ctx)
	if err != nil {
		return "", "", err
	}
	if active != "" {
		sibling := filepath.Dir(active)
		if _, e := exec.LookPath(filepath.Join(sibling, "npm")); e == nil {
			bin = sibling
		}
	}
	if want == "" {
		want, err = latest(ctx, k, bin)
		if err != nil {
			return "", "", err
		}
	}
	if !semver.IsValid("v" + want) {
		return "", "", errors.New("无效版本")
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", "", err
	}
	spec := packages[k]
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	real, _ := filepath.EvalSymlinks(active)
	var path string
	if k == agentapi.KindClaude && strings.Contains(filepath.ToSlash(real), "/.local/share/claude/versions/") {
		cmd := exec.CommandContext(ctx, active, "update")
		cmd.Dir = home
		out, e := cmd.CombinedOutput()
		if e != nil {
			if !permissionError(string(out)) {
				return "", "", fmt.Errorf("claude update: %w", e)
			}
			err = os.ErrPermission
		}
		path = active
	} else {
		prefix, e := npm(ctx, bin, home, "prefix", "-g", "--loglevel=error")
		if e != nil {
			return "", "", e
		}
		if !filepath.IsAbs(prefix) {
			return "", "", errors.New("无法识别 npm 全局目录")
		}
		path = filepath.Join(prefix, "bin", spec.bin)
		if BundledCodex(k, path) {
			return "", "", errors.New("不能覆盖 ChatGPT 内置 Codex")
		}
		_, err = npm(ctx, bin, home, "install", "-g", "--no-audit", "--no-fund", "--loglevel=error", spec.pkg+"@"+want)
	}
	if err == nil {
		got, e := binaryVersion(ctx, path)
		if e != nil {
			return "", "", fmt.Errorf("无法启动 %s，请检查 Node.js 版本: %w", path, e)
		}
		if Newer(want, got) {
			return "", "", fmt.Errorf("期望版本 %s，实际版本 %s", want, got)
		}
		return path, got, remember(dir, path)
	}
	if !errors.Is(err, os.ErrPermission) {
		return "", "", err
	}
	return installPrivate(ctx, dir, bin, spec, want)
}

func installPrivate(ctx context.Context, dir, bin string, spec spec, want string) (string, string, error) {
	stage, err := os.MkdirTemp(dir, "release-")
	if err != nil {
		return "", "", err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(stage)
		}
	}()
	_, err = npm(ctx, bin, stage, "install", "--prefix", stage, "--no-save", "--no-audit", "--no-fund", "--loglevel=error", spec.pkg+"@"+want)
	if err != nil {
		return "", "", err
	}
	// npm entry points often use /usr/bin/env node. A local launcher keeps
	// that runtime discoverable without modifying the user's global PATH.
	if err = os.Symlink(bin, filepath.Join(stage, "runtime")); err != nil {
		return "", "", err
	}
	path := filepath.Join(stage, spec.bin)
	script := "#!/bin/sh\nbase=${0%/*}\nexport PATH=\"$base/runtime:$PATH\"\nexec \"$base/node_modules/.bin/" + spec.bin + "\" \"$@\"\n"
	if err = os.WriteFile(path, []byte(script), 0700); err != nil {
		return "", "", err
	}
	got, err := binaryVersion(ctx, path)
	if err != nil {
		return "", "", fmt.Errorf("启动 %s 失败，请检查 Node.js 版本: %w", spec.bin, err)
	}
	if got != want {
		return "", "", fmt.Errorf("期望版本 %s，实际版本 %s", want, got)
	}
	if err = remember(dir, filepath.Base(stage)); err != nil {
		return "", "", err
	}
	keep = true
	return path, got, nil
}
