package deepseek

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"
)

//go:embed plugins.mjs
var pluginScript string

type Plugin struct {
	ID, Title, Version, Spec         string
	Enabled, Locked, Removable, Tool bool
}

type PluginRequest struct {
	Action, Target string
	Enabled        bool
}

var packageSpec = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*(@[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?)?$`)

// Run profile management separately from the conversation process. A private
// result file keeps arbitrary plugin stdout and diagnostics out of the UI.
func Plugins(ctx context.Context, path string, req PluginRequest) ([]Plugin, error) {
	if req.Action == "install" && !packageSpec.MatchString(req.Target) {
		return nil, errors.New("请输入 npm 包名，可附带完整版本号")
	}
	dir, err := os.MkdirTemp("", "yaha-dsh-plugins-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "plugins.mjs")
	if err = os.WriteFile(script, []byte(pluginScript), 0600); err != nil {
		return nil, err
	}
	patch := filepath.Join(dir, "plugins.yml")
	b, err := json.Marshal([]any{params{"id": "acp", "disabled": true}, params{"insert": []any{params{"id": "yaha-plugins", "name": script, "config": req}}}})
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(patch, b, 0600); err != nil {
		return nil, err
	}
	timeout := 25 * time.Second
	if req.Action == "install" || req.Action == "remove" {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "acp", "--patch", patch)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(path)+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err = cmd.Run(); err != nil {
		return nil, errors.New("无法启动 Harness 插件管理器或操作超时")
	}
	var res struct {
		Entries []Plugin
		Error   string
	}
	b, err = os.ReadFile(filepath.Join(dir, "result.json"))
	if err != nil || json.Unmarshal(b, &res) != nil {
		return nil, errors.New("未收到 Harness 插件列表，请检查 dsh 版本")
	}
	if res.Error != "" {
		return res.Entries, errors.New(res.Error)
	}
	return res.Entries, nil
}
