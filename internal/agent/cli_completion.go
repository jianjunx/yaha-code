package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"my-codex/internal/agentapi"
)

// Run a one-off completion outside the project and chat history. Pass the
// prompt on stdin so conversation snippets and diffs stay out of argv.
func isolatedCLICompletion(ctx context.Context, kind agentapi.Kind, path, model, prompt string) (string, error) {
	if path == "" {
		return "", errors.New("Agent 未连接")
	}
	var args []string
	switch kind {
	case agentapi.KindCodex:
		args = []string{"exec", "--ephemeral", "--skip-git-repo-check", "--sandbox", "read-only", "--color", "never",
			"--disable", "shell_tool", "--disable", "hooks", "--disable", "apps", "--disable", "plugins", "--no-subagents", "--no-read-memories", "--web-search", "disabled", "-c", "mcp_servers={}"}
	case agentapi.KindClaude:
		args = []string{"-p", "--output-format", "text", "--no-session-persistence", "--safe-mode", "--tools", "", "--strict-mcp-config", "--disable-slash-commands"}
	default:
		return "", errors.New("不支持的 Agent")
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if kind == agentapi.KindCodex {
		args = append(args, "-")
	}
	dir, err := os.MkdirTemp("", "yaha-completion-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(path)+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Stdin = strings.NewReader(prompt)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	return string(out), err
}
