package agent

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	mygo "github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"my-codex/internal/agentapi"
	"my-codex/internal/claude"
	"my-codex/internal/codex"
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

// startCodex launches the app-server behind a Codex conversation.
func startCodex(dir string) (agentapi.Backend, error) {
	cli, err := codex.Start(codex.Options{
		Dir: dir, Args: []string{"-c", "features.reasoning_effort_override=false"},
	})
	if err != nil {
		return nil, err
	}
	return codexEngine{cli}, nil
}

// startClaude builds the Claude Code backend. It is lazy: the CLI starts
// with the first turn, so a window that never picks it pays nothing.
//
// Tool search is the engine's call: it is off at launch unless the caller
// asked for it, because a gateway that implements only half of the tool
// protocol answers the CLI's late tool declarations with an error the CLI
// cannot recover from.
func startClaude(dir string) (agentapi.Backend, error) {
	return claude.Start(claude.Options{Dir: dir})
}

// agentLabel is the engine's name in the picker and the install notice.
func agentLabel(kind agentapi.Kind) string {
	switch kind {
	case agentapi.KindClaude:
		return "Claude Code"
	}
	return "Codex"
}

// pickAgent chooses the engine for a new task: the one the project was left
// with, else Codex, else Claude Code, else none.
func pickAgent(want agentapi.Kind, ready map[agentapi.Kind]agentapi.Backend) agentapi.Kind {
	for _, kind := range []agentapi.Kind{want, agentapi.KindCodex, agentapi.KindClaude} {
		if kind == agentapi.KindNone {
			continue
		}
		if _, ok := ready[kind]; ok {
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
	if b := a.backends[agentapi.Kind(s.Info.Agent)]; b != nil {
		return b
	}
	if s.Info.Agent == "" {
		if b := a.backends[agentapi.KindCodex]; b != nil {
			return b
		}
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
	Model  string
	Effort string
}

// switchEngine points the composer at an engine and clears the knobs that
// were the other engine's: a Codex model name means nothing to the Claude
// CLI, so the chip falls back to that engine's default until its catalog
// arrives.
func (a *App) switchEngine(kind agentapi.Kind) {
	// Each engine keeps the model and effort it was left on; a shared pair
	// would hand Claude a Codex model name.
	if a.engineChoices == nil {
		a.engineChoices = map[agentapi.Kind]engineChoice{}
	}
	if a.agent != "" && a.agent != kind {
		a.engineChoices[a.agent] = engineChoice{Model: a.model, Effort: a.effort}
	}
	a.agent, a.cli = kind, a.backends[kind]
	if c, ok := a.engineChoices[kind]; ok {
		a.model, a.effort = c.Model, c.Effort
	} else {
		a.model, a.effort = "", "medium"
	}
	a.models = nil
	if kind == agentapi.KindClaude {
		a.account, a.signedIn = codex.Account{}, false
		a.usage = codex.RateLimits{}
	}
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
			if a.agent != kind {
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

	valid := slices.ContainsFunc(models, func(m codex.Model) bool { return m.Model == a.model })
	if !valid {
		for _, m := range models {
			if m.IsDefault {
				a.model = m.Model
				break
			}
		}
	}
	if a.model == "" && cfg.Model != "" && slices.ContainsFunc(models, func(m codex.Model) bool { return m.Model == cfg.Model }) {
		a.model = cfg.Model
	}
	a.effort = a.selectedEffort()
}

// engineMenuIcons are the engine logos as menu images, made once per engine:
// a menu icon is pixels by the time a menu opens, so making one per open
// would redraw the SVG on every press. A template image takes the item's own
// text color — the logo is as inked as the name beside it — and the
// highlight's color while the item is chosen.
var engineMenuIcons sync.Map // agentapi.Kind → ui.MenuIcon

func menuEngineIcon(kind agentapi.Kind) ui.MenuIcon {
	if icon, ok := engineMenuIcons.Load(kind); ok {
		return icon.(ui.MenuIcon)
	}
	made, err := mygo.NewMenuIconSVG(engineIcon(kind), true)
	if err != nil {
		return nil
	}
	engineMenuIcons.Store(kind, made)
	return made
}

// engineIcon is the logo of an engine, for the places that name it: the
// picker chip and every conversation row.
func engineIcon(kind agentapi.Kind) *ui.SVG {
	switch kind {
	case agentapi.KindClaude:
		return kit.Claude
	case agentapi.KindCodex:
		return kit.Codex
	}
	return kit.Agent
}
