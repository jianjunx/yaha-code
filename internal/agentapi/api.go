// Package agentapi is the seam between the window and an agent engine.
// Codex speaks its app-server protocol and Claude Code its stream-json one;
// both are narrowed to this one session API so the page, the strip and the
// composer do not care which one is answering.
package agentapi

import (
	"context"
	"encoding/json"

	"my-codex/internal/codex"
)

// Kind names the engine behind a conversation.
type Kind string

const (
	KindNone   Kind = ""
	KindCodex  Kind = "codex"
	KindClaude Kind = "claude"
)

// Backend is what a conversation needs from an engine. The methods mirror
// codex.Client so the Codex engine is served by a thin adapter, and a second
// engine only has to speak the same shape.
type Backend interface {
	Kind() Kind
	// Label is the engine's name in the picker.
	Label() string

	Initialize(ctx context.Context, info codex.ClientInfo) error
	// Hooks delivers the engine's traffic. They must be set before the
	// first request, and are called off the UI thread.
	SetHooks(notify func(method string, params json.RawMessage), request func(codex.ServerRequest), log func(string))

	ListThreads(ctx context.Context, archived bool, limit int) ([]codex.SessionInfo, error)
	ListModels(ctx context.Context) ([]codex.Model, error)
	ReadAccount(ctx context.Context) (codex.Account, bool, error)
	ReadConfig(ctx context.Context) (codex.Config, error)
	ReadRateLimits(ctx context.Context) (codex.RateLimits, error)

	StartThread(ctx context.Context, opts codex.ThreadOptions) (codex.SessionInfo, error)
	ResumeThread(ctx context.Context, id string, opts codex.ResumeOptions) (codex.SessionInfo, []codex.Turn, error)
	OpenThread(ctx context.Context, id string) (codex.SessionInfo, []codex.Turn, bool, error)
	ListTurns(ctx context.Context, threadID string, limit int) ([]codex.Turn, error)

	StartTurn(ctx context.Context, threadID, text string, opts codex.TurnOptions) (string, error)
	SteerTurn(ctx context.Context, threadID, turnID, text string, opts codex.TurnOptions) error
	InterruptTurn(ctx context.Context, threadID, turnID string) error

	SetThreadName(ctx context.Context, threadID, name string) error
	ArchiveThread(ctx context.Context, threadID string, archived bool) error
	DeleteThread(ctx context.Context, threadID string) error

	Respond(id int64, result any) error
	RespondError(id int64, code int, message string) error

	Close() error
	Done() <-chan struct{}
	Stderr() string
	BinaryPath() string
}
