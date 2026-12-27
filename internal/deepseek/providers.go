package deepseek

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Run against the installed Harness's own YAML, locking, credential schema and
// model catalog. Only stdin carries the draft key. Never forward Node errors,
// which can include excerpts from user files.
//
//go:embed providers.mjs
var providerScript string

type ProviderModel struct {
	ID, Original, Name, ContextWindow, MaxTokens, DefaultEffort string
	Efforts                                                     []string
	EffortsChanged                                              bool
}
type Provider struct {
	ID, Name, Source, API, URL, Ref string
	Models                          []ProviderModel
	Inherited, Stored, Shadowed     bool
}
type PredictionInput struct {
	Model, User, Reply string
}

// Predict uses the provider that handled this turn. If the ACP connection
// or provider configuration changed, skip the request instead of rerouting it.
func (c *Client) Predict(ctx context.Context, thread string, input PredictionInput) string {
	if !c.op.TryLock() {
		return ""
	}
	model := find(c.sessions[thread], "model").CurrentValue
	stamp := c.config
	c.op.Unlock()
	if model == "" || model != input.Model || stamp != configStamp() {
		return ""
	}
	result, err := Providers(ctx, c.path, ProviderRequest{Action: "predict", Prediction: &input})
	if err != nil {
		return ""
	}
	return result.Suggestion
}

type CommitInput struct {
	Model, Instructions, Changes string
}

type ProviderRequest struct {
	Action, Revision, Key string
	Prediction            *PredictionInput `json:",omitempty"`
	Commit                *CommitInput     `json:",omitempty"`
	Provider              Provider
}
type ProviderResult struct {
	Revision, Error, Message string
	Suggestion               string
	Models                   []ProviderModel
	Providers                []Provider
	Builtins                 []string
	Patch                    json.RawMessage
}

func Providers(ctx context.Context, path string, request ProviderRequest) (ProviderResult, error) {
	var res ProviderResult
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return res, err
	}
	root := filepath.Dir(filepath.Dir(real))
	meta, err := os.ReadFile(filepath.Join(root, "package.json"))
	var pkg struct{ Name string }
	if err != nil || json.Unmarshal(meta, &pkg) != nil || pkg.Name != "@deepseek-ai/dsh" {
		return res, errors.New("需要 npm 安装的 DeepSeek Harness 才能管理提供商")
	}
	node := filepath.Join(filepath.Dir(path), "node")
	if _, err := os.Stat(node); err != nil {
		node = "node"
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--input-type=module", "-e", providerScript)
	cmd.Dir = root
	data, err := json.Marshal(request)
	if err != nil {
		return res, err
	}
	cmd.Stdin = bytes.NewReader(data)
	output, err := cmd.Output()
	if err != nil || json.Unmarshal(output, &res) != nil {
		return res, errors.New("无法加载 Harness 配置模块，请检查 Node 和 dsh 版本")
	}
	if res.Error != "" {
		return res, errors.New(res.Error)
	}
	return res, nil
}

func configPaths() []string {
	home := strings.TrimSpace(os.Getenv("DSH_HOME"))
	if home == "" {
		user, _ := os.UserHomeDir()
		home = filepath.Join(user, ".dsh")
	}
	files := []string{filepath.Join(home, "cordis.patch.yml")}
	for _, profile := range []string{"acp", "web", "tui"} {
		files = append(files, filepath.Join(home, "profiles", profile, "cordis.patch.yml"))
	}
	return files
}

type stamp struct {
	Time time.Time
	Size int64
}

func configStamp() (s [5]stamp) {
	paths := configPaths()
	for i, path := range append(paths, filepath.Join(filepath.Dir(paths[1]), "package.json")) {
		if info, err := os.Stat(path); err == nil {
			s[i] = stamp{info.ModTime(), info.Size()}
		}
	}
	return
}

// Only project provider fields into ACP. Web/TUI plugin stacks, commands,
// permissions and other settings must never be inherited by the agent.
func (c *Client) providerPatch(ctx context.Context) (string, error) {
	result, err := Providers(ctx, c.path, ProviderRequest{Action: "patch"})
	if err != nil || len(result.Patch) == 0 {
		return "", err
	}
	file, err := os.CreateTemp("", "yaha-dsh-*.yml")
	if err != nil {
		return "", err
	}
	_, err = file.Write(result.Patch)
	closeErr := file.Close()
	if err = errors.Join(err, closeErr); err != nil {
		os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}
