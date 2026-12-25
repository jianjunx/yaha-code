package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"my-codex/internal/agentapi"
	"my-codex/internal/agentinstall"
	"my-codex/internal/claude"
	"my-codex/internal/codex"
	"my-codex/internal/deepseek"
	"my-codex/internal/kit"
)

// codexEngine adapts codex.Client to the window's session API. Codex is the
// reference engine, so the adapter only bridges the hooks it keeps as fields.
type codexEngine struct{ *codex.Client }

func (b codexEngine) Kind() agentapi.Kind { return agentapi.KindCodex }
func (b codexEngine) Label() string       { return "Codex" }

func (b codexEngine) Initialize(ctx context.Context, info codex.ClientInfo) error {
	_, err := b.Client.Initialize(ctx, info)
	return err
}

func (b codexEngine) SetHooks(notify func(string, json.RawMessage), request func(codex.ServerRequest), log func(string)) {
	b.Client.Notify = notify
	b.Client.Request = request
	b.Client.Log = log
}

// The app-server does not say which engine a thread belongs to; the adapter
// does, on every thread it hands back. Without this a Codex conversation
// carries no owner and the window would keep whatever engine the composer
// was left on.
func (b codexEngine) ListThreads(ctx context.Context, archived bool, limit int) ([]codex.SessionInfo, error) {
	infos, err := b.Client.ListThreads(ctx, archived, limit)
	for i := range infos {
		infos[i].Agent = string(agentapi.KindCodex)
	}
	return infos, err
}

func (b codexEngine) StartThread(ctx context.Context, opts codex.ThreadOptions) (codex.SessionInfo, error) {
	info, err := b.Client.StartThread(ctx, opts)
	if info.Agent == "" {
		info.Agent = string(agentapi.KindCodex)
	}
	return info, err
}

func (b codexEngine) ResumeThread(ctx context.Context, id string, opts codex.ResumeOptions) (codex.SessionInfo, []codex.Turn, error) {
	info, turns, err := b.Client.ResumeThread(ctx, id, opts)
	if info.Agent == "" {
		info.Agent = string(agentapi.KindCodex)
	}
	return info, turns, err
}

func (b codexEngine) OpenThread(ctx context.Context, id string) (codex.SessionInfo, []codex.Turn, bool, error) {
	info, turns, busy, err := b.Client.OpenThread(ctx, id)
	if info.Agent == "" {
		info.Agent = string(agentapi.KindCodex)
	}
	return info, turns, busy, err
}

// Let each backend retain its normal search order and login-shell environment.
func enginePath(k agentapi.Kind) string {
	saved := agentinstall.Path(k)
	if saved == "" {
		return ""
	}
	var detected string
	switch k {
	case agentapi.KindCodex:
		detected, _ = codex.FindBinary("")
	case agentapi.KindClaude:
		detected, _ = claude.FindBinary("")
	case agentapi.KindDeepSeek:
		detected, _ = deepseek.FindBinary()
	}
	if agentinstall.PreferSaved(k, detected, saved) {
		return saved
	}
	return ""
}

// Both startup discovery and a newly installed engine use the same hooks.
// Initializing one more backend must not restart existing conversations.
func (a *App) startEngine(kind agentapi.Kind, dir, path string) (agentapi.Backend, error) {
	var cli agentapi.Backend
	var err error
	switch kind {
	case agentapi.KindCodex:
		var client *codex.Client
		client, err = codex.Start(codex.Options{Path: path, Dir: dir, Args: []string{"-c", "features.reasoning_effort_override=false"}})
		cli = codexEngine{client}
	case agentapi.KindClaude:
		cli, err = claude.Start(claude.Options{Path: path, Dir: dir})
	case agentapi.KindDeepSeek:
		cli, err = deepseek.Start(dir, path)
	default:
		return nil, fmt.Errorf("未知的 Agent %q", kind)
	}
	if err != nil {
		return nil, err
	}
	cli.SetHooks(func(method string, params json.RawMessage) {
		a.update(func() { a.onNotify(method, params) })
	}, func(req codex.ServerRequest) { a.update(func() { a.onRequestFrom(kind, req) }) }, func(line string) { fmt.Fprintln(os.Stderr, line) })
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err = cli.Initialize(ctx, codex.ClientInfo{Name: "yaha_code", Title: "Yaha Code"}); err != nil {
		_ = cli.Close()
		return nil, err
	}
	return cli, nil
}

var engineKinds = []agentapi.Kind{agentapi.KindCodex, agentapi.KindClaude, agentapi.KindDeepSeek}

// agentLabel is the engine's name in the picker and the install notice.
func agentLabel(kind agentapi.Kind) string {
	switch kind {
	case agentapi.KindClaude:
		return "Claude Code"
	case agentapi.KindDeepSeek:
		return "DeepSeek Harness"
	}
	return "Codex"
}

// pickAgent chooses the engine for a new task: the one the project was left
// with, then the remaining installed engines in preference order.
func pickAgent(want agentapi.Kind, ready map[agentapi.Kind]agentapi.Backend) agentapi.Kind {
	if want != agentapi.KindNone && ready[want] != nil {
		return want
	}
	for _, kind := range engineKinds {
		if ready[kind] != nil {
			return kind
		}
	}
	return agentapi.KindNone
}

// backendFor returns the started engine of that kind, or nil.
func (a *App) backendFor(kind agentapi.Kind) agentapi.Backend {
	return a.backends[kind]
}

// backendForSession routes a conversation to the engine that opened it. A
// conversation without an owner is one the window has not started yet, so
// the composer's engine answers; a stored one with no owner predates the
// second engine and is Codex's.
func (a *App) backendForSession(s *Session) agentapi.Backend {
	if s == nil || s.Info.ID == "" {
		return a.cli
	}
	if s.Info.Agent != "" {
		return a.backends[agentapi.Kind(s.Info.Agent)]
	}
	if b := a.backends[agentapi.KindCodex]; b != nil {
		return b
	}
	return a.cli
}

// codexClient is the concrete Codex client, for the requests only Codex
// answers — its config, hook and skill catalogs.
func (a *App) codexClient() *codex.Client {
	if b, ok := a.cli.(codexEngine); ok {
		return b.Client
	}
	return nil
}

// Settings can edit Codex without changing the engine of the open conversation.
func (a *App) settingsCodexClient() *codex.Client {
	b, _ := a.backends[agentapi.KindCodex].(codexEngine)
	return b.Client
}

// agentReady reports whether an engine started and passed its handshake.
func (a *App) agentReady(kind agentapi.Kind) bool {
	return a.backends[kind] != nil
}

// selectAgent points the composer at another engine. The catalogs and
// account of that engine replace the ones on screen.
func (a *App) selectAgent(kind agentapi.Kind) {
	b := a.backends[kind]
	if b == nil {
		a.setNotice(agentLabel(kind) + " 尚未就绪")
		return
	}
	if a.agent == kind && a.cli == b {
		return
	}
	a.resetThread()
	a.switchEngine(kind)
	a.saveState()
}

// engineChoice is one engine's composer selection.
type engineChoice struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

// engineInfo is shared across projects. Choices belong to one project only.
type engineInfo struct {
	models   []codex.Model
	account  codex.Account
	signedIn bool
	cfg      codex.Config
}

func (a *App) choiceFor(kind agentapi.Kind) engineChoice {
	if a.agent == kind {
		return engineChoice{Model: a.model, Effort: a.effort}
	}
	if choice, ok := a.engineChoices[kind]; ok {
		return choice
	}
	return engineChoice{Effort: "medium"}
}

func (a *App) rememberChoice() {
	if a.agent != agentapi.KindNone {
		a.engineChoices[a.agent] = a.choiceFor(a.agent)
	}
}

func (a *App) setChoice(kind agentapi.Kind, models []codex.Model, choice engineChoice) {
	_, choice.Effort = choice.efforts(kind, models)
	if kind == a.agent {
		a.model, a.effort = choice.Model, choice.Effort
		if kind == agentapi.KindDeepSeek && a.current != nil && a.current.Info.Agent == string(kind) {
			a.current.sessionChoice = choice
		}
	} else {
		a.engineChoices[kind] = choice
	}
	a.saveState()
}

// switchEngine remembers the outgoing selection before changing the composer.
func (a *App) switchEngine(kind agentapi.Kind) {
	a.rememberChoice()
	choice := a.choiceFor(kind)
	a.model, a.effort = choice.Model, choice.Effort
	a.activateEngine(kind)
}

// A project restore already loaded its own choices, so it skips rememberChoice.
func (a *App) activateEngine(kind agentapi.Kind) {
	a.agent, a.cli = kind, a.backends[kind]
	info := a.engineInfos[kind]
	a.models, a.account, a.signedIn = info.models, info.account, info.signedIn
	if kind == agentapi.KindDeepSeek {
		a.models = nil
		a.loadProviders()
	}
	a.usage, a.usageErr, a.usageBusy = codex.RateLimits{}, "", false
	a.refreshAgentInfo(kind)
}

// refreshAgentInfo loads an engine's model catalog and account off the UI
// thread and publishes them when they arrive.
func (a *App) refreshAgentInfo(kind agentapi.Kind) {
	b := a.backends[kind]
	if b == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		models, _ := b.ListModels(ctx)
		account, signedIn, _ := b.ReadAccount(ctx)
		cfg, _ := b.ReadConfig(ctx)
		a.update(func() {
			if a.backends[kind] != b {
				return
			}
			a.engineInfos[kind] = engineInfo{models: models, account: account, signedIn: signedIn, cfg: cfg}
			if a.agent != kind || kind == agentapi.KindDeepSeek && a.current != nil && a.current.Info.ID != "" {
				return
			}
			a.applyEngineInfo(kind, models, account, signedIn, cfg)
		})
	}()
}

// applyEngineInfo publishes one engine's catalog, account and a model choice
// that fits it.
func (a *App) applyEngineInfo(kind agentapi.Kind, models []codex.Model, account codex.Account, signedIn bool, cfg codex.Config) {
	a.models, a.account, a.signedIn = models, account, signedIn
	a.usage, a.usageErr, a.usageBusy = codex.RateLimits{}, "", false
	if kind == agentapi.KindCodex {
		a.refreshUsage()
	}

	if kind == dshKind && a.providers.data.Revision == "" && len(models) == 0 {
		return
	}
	choice := a.choiceFor(kind).normalized(kind, a.visibleModels(kind, models), cfg)
	a.model, a.effort = choice.Model, choice.Effort
}

// DSH can start with no session catalog. Once models are available the
// first visible entry is the default unless this project/session picked one.
func (choice engineChoice) dshDefault(models []codex.Model) engineChoice {
	if len(models) == 0 {
		return choice
	}
	if choice.Model == "" || !slices.ContainsFunc(models, func(m codex.Model) bool { return m.Model == choice.Model }) {
		choice = engineChoice{Model: models[0].Model}
	}
	_, choice.Effort = choice.efforts(dshKind, models)
	return choice
}

// Use the same catalog defaults in the composer and in inactive Agent pages.
func (choice engineChoice) normalized(kind agentapi.Kind, models []codex.Model, cfg codex.Config) engineChoice {
	if kind == dshKind {
		return choice.dshDefault(models)
	}
	valid := slices.ContainsFunc(models, func(m codex.Model) bool { return m.Model == choice.Model })
	if !valid {
		for _, m := range models {
			if m.IsDefault {
				choice.Model = m.Model
				break
			}
		}
	}
	if choice.Model == "" && cfg.Model != "" && slices.ContainsFunc(models, func(m codex.Model) bool { return m.Model == cfg.Model }) {
		choice.Model = cfg.Model
	}
	_, choice.Effort = choice.efforts(kind, models)
	return choice
}

// engineIcon is the logo of an engine, for the places that name it: the
// picker chip and every conversation row.
func engineIcon(kind agentapi.Kind) *ui.SVG {
	switch kind {
	case agentapi.KindClaude:
		return kit.Claude
	case agentapi.KindDeepSeek:
		return kit.DeepSeek
	case agentapi.KindCodex:
		return kit.Codex
	}
	return kit.Agent
}
