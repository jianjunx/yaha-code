package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// ClientInfo identifies this client in the initialize handshake.
type ClientInfo struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Version string `json:"version"`
}

// InitializeResult is the server's handshake reply.
type InitializeResult struct {
	UserAgent      string `json:"userAgent"`
	PlatformFamily string `json:"platformFamily"`
	PlatformOS     string `json:"platformOS"`
	PlatformOs     string `json:"platformOs"`
}

type initializeParams struct {
	ClientInfo   ClientInfo `json:"clientInfo"`
	Capabilities struct {
		ExperimentalAPI bool `json:"experimentalApi"`
	} `json:"capabilities"`
}

// Initialize performs the handshake: `initialize`, then the `initialized`
// notification. It must run once per connection before any other request.
func (c *Client) Initialize(ctx context.Context, info ClientInfo) (InitializeResult, error) {
	if info.Name == "" {
		info.Name = "my_codex"
	}
	if info.Title == "" {
		info.Title = "Yaha Code"
	}
	if info.Version == "" {
		info.Version = "0.1.0"
	}
	p := initializeParams{ClientInfo: info}
	p.Capabilities.ExperimentalAPI = true
	var res InitializeResult
	if err := c.Call(ctx, "initialize", p, &res); err != nil {
		return res, err
	}
	if err := c.NotifyServer("initialized", nil); err != nil {
		return res, err
	}
	return res, nil
}

// SessionInfo is a row in the sidebar: a stored Codex thread.
type SessionInfo struct {
	ID        string    `json:"id"`
	SessionID string    `json:"sessionId"`
	Name      string    `json:"name"`
	Preview   string    `json:"preview"`
	CWD       string    `json:"cwd"`
	Model     string    `json:"model"`
	Status    string    `json:"status"`
	Branch    string    `json:"branch"`
	UpdatedAt time.Time `json:"updatedAt"`
	CreatedAt time.Time `json:"createdAt"`
	Archived  bool      `json:"archived"`
	// DSHManaged marks sessions with a previous permission override. Their
	// pinned preset must be reset explicitly when following Harness again.
	DSHManaged bool `json:"dshManaged,omitempty"`

	// Agent names the engine this thread belongs to. It is not part of the
	// app-server's payload: the window sets it from the backend that listed
	// the thread, so two engines can share one sidebar.
	Agent string `json:"-"`
}

type threadStatus struct {
	Type string `json:"type"`
}

type gitInfo struct {
	SHA       *string `json:"sha"`
	Branch    *string `json:"branch"`
	OriginURL *string `json:"originUrl"`
}

type threadPayload struct {
	ID         string       `json:"id"`
	SessionID  string       `json:"sessionId"`
	Name       *string      `json:"name"`
	Preview    string       `json:"preview"`
	CWD        string       `json:"cwd"`
	Model      *string      `json:"model"`
	Status     threadStatus `json:"status"`
	Git        *gitInfo     `json:"gitInfo"`
	CreatedAt  int64        `json:"createdAt"`
	UpdatedAt  int64        `json:"updatedAt"`
	Archived   bool         `json:"archived"`
	Ephemeral  bool         `json:"ephemeral"`
	Turns      []rawTurn    `json:"turns"`
	SectionID  *string      `json:"sectionId"`
	SourceKind string       `json:"sourceKind"`
}

type rawTurn struct {
	ID          string            `json:"id"`
	Status      string            `json:"status"`
	Items       []json.RawMessage `json:"items"`
	ItemsView   string            `json:"itemsView"`
	Error       json.RawMessage   `json:"error"`
	StartedAt   int64             `json:"startedAt"`
	CompletedAt int64             `json:"completedAt"`
	DurationMs  int64             `json:"durationMs"`
}

func (t threadPayload) info() SessionInfo {
	s := SessionInfo{
		ID:        t.ID,
		SessionID: t.SessionID,
		Preview:   t.Preview,
		CWD:       t.CWD,
		Status:    t.Status.Type,
		Archived:  t.Archived,
	}
	if t.Name != nil {
		s.Name = *t.Name
	}
	if t.Model != nil {
		s.Model = *t.Model
	}
	if t.Git != nil && t.Git.Branch != nil {
		s.Branch = *t.Git.Branch
	}
	if t.UpdatedAt > 0 {
		s.UpdatedAt = time.Unix(t.UpdatedAt, 0)
	}
	if t.CreatedAt > 0 {
		s.CreatedAt = time.Unix(t.CreatedAt, 0)
	}
	return s
}

// ListThreads returns stored threads, newest first. archived selects the
// archived set instead of the live one.
func (c *Client) ListThreads(ctx context.Context, archived bool, limit int) ([]SessionInfo, error) {
	if limit <= 0 {
		limit = 60
	}
	params := map[string]any{
		"limit":         limit,
		"sortKey":       "updated_at",
		"sortDirection": "desc",
		"archived":      archived,
	}
	var res struct {
		Data []threadPayload `json:"data"`
	}
	if err := c.Call(ctx, "thread/list", params, &res); err != nil {
		return nil, err
	}
	out := make([]SessionInfo, 0, len(res.Data))
	seen := make(map[string]bool, len(res.Data))
	for _, t := range res.Data {
		if t.Ephemeral || t.ID == "" || seen[t.ID] {
			continue
		}
		// The list is sorted by update time, so the first record wins.
		seen[t.ID] = true
		out = append(out, t.info())
	}
	return out, nil
}

// ThreadOptions configures a new thread.
type ThreadOptions struct {
	CWD      string
	Model    string
	Effort   string
	Sandbox  string // read-only | workspace-write | danger-full-access
	Approval string // untrusted | on-request | never
	Reviewer string
	// Permission is the engine's own mode, for one whose enum the pair above
	// cannot spell.
	Permission string
	DSHTeam    string
}

type threadSettings struct {
	Thread      SessionInfo `json:"thread"`
	Model       string      `json:"model"`
	CWD         string      `json:"cwd"`
	Effort      string      `json:"reasoningEffort"`
	TurnsCursor string      `json:"turnsCursor"`
}

// StartThread creates a thread. It also emits `thread/started`.
func (c *Client) StartThread(ctx context.Context, opts ThreadOptions) (SessionInfo, error) {
	params := map[string]any{
		"serviceName": "my_codex",
	}
	if opts.CWD != "" {
		params["cwd"] = opts.CWD
	}
	if opts.Model != "" {
		params["model"] = opts.Model
	}
	if opts.Sandbox != "" {
		params["sandbox"] = opts.Sandbox
	}
	if opts.Approval != "" {
		params["approvalPolicy"] = opts.Approval
	}
	if opts.Reviewer != "" {
		params["approvalsReviewer"] = opts.Reviewer
	}
	var res struct {
		Thread threadPayload `json:"thread"`
		Model  string        `json:"model"`
		CWD    string        `json:"cwd"`
	}
	if err := c.Call(ctx, "thread/start", params, &res); err != nil {
		return SessionInfo{}, err
	}
	return res.Thread.info(), nil
}

// ResumeOptions configures reopening a thread.
type ResumeOptions struct {
	Model    string
	Effort   string
	Approval string
	Sandbox  string
}

// ResumeThread reopens a stored thread and loads its turns.
func (c *Client) ResumeThread(ctx context.Context, id string, opts ResumeOptions) (SessionInfo, []Turn, error) {
	params := map[string]any{"threadId": id}
	if opts.Model != "" {
		params["model"] = opts.Model
	}
	if opts.Approval != "" {
		params["approvalPolicy"] = opts.Approval
	}
	if opts.Sandbox != "" {
		params["sandbox"] = opts.Sandbox
	}
	var res struct {
		Thread threadPayload `json:"thread"`
		Model  string        `json:"model"`
		CWD    string        `json:"cwd"`
	}
	if err := c.Call(ctx, "thread/resume", params, &res); err != nil {
		return SessionInfo{}, nil, err
	}
	turns, err := c.ListTurns(ctx, id, 120)
	if err != nil {
		return res.Thread.info(), nil, err
	}
	return res.Thread.info(), turns, nil
}

// OpenThread opens a conversation for normal use, or reads its history
// without taking the writer lock if a different client still owns it.
func (c *Client) OpenThread(ctx context.Context, id string) (SessionInfo, []Turn, bool, error) {
	info, turns, err := c.ResumeThread(ctx, id, ResumeOptions{})
	var rpc *RPCError
	if !errors.As(err, &rpc) || rpc.Code != -32600 || !strings.Contains(rpc.Message, "already has an active writer") {
		return info, turns, false, err
	}
	var res struct {
		Thread threadPayload `json:"thread"`
	}
	err = c.Call(ctx, "thread/read", map[string]any{"threadId": id, "includeTurns": true}, &res)
	if err != nil {
		return SessionInfo{}, nil, true, err
	}
	turns, err = c.ListTurns(ctx, id, 120)
	if err != nil && len(res.Thread.Turns) != 0 {
		turns, err = parseTurns(res.Thread.Turns), nil
	}
	return res.Thread.info(), turns, true, err
}

// Turn is a user request and the work the agent did for it.
type Turn struct {
	ID          string
	Status      string
	Items       []*Item
	Error       string
	StartedAt   time.Time
	CompletedAt time.Time
	Duration    time.Duration
}

// ListTurns reads a thread's history with full items.
func (c *Client) ListTurns(ctx context.Context, threadID string, limit int) ([]Turn, error) {
	if limit <= 0 {
		limit = 100
	}
	params := map[string]any{
		"threadId":      threadID,
		"limit":         limit,
		"sortDirection": "asc",
		"itemsView":     "full",
	}
	var res struct {
		Data []rawTurn `json:"data"`
	}
	if err := c.Call(ctx, "thread/turns/list", params, &res); err != nil {
		return nil, err
	}
	return parseTurns(res.Data), nil
}

// ParseTurn decodes the turn snapshot carried by a turn notification.
func ParseTurn(raw json.RawMessage) (Turn, error) {
	var payload rawTurn
	if err := json.Unmarshal(raw, &payload); err != nil {
		return Turn{}, err
	}
	return payload.turn(), nil
}

func parseTurns(raw []rawTurn) []Turn {
	turns := make([]Turn, 0, len(raw))
	for _, rt := range raw {
		turns = append(turns, rt.turn())
	}
	return turns
}

func (rt rawTurn) turn() Turn {
	t := Turn{ID: rt.ID, Status: rt.Status}
	for _, r := range rt.Items {
		if it := ParseItem(r); it != nil {
			it.TurnID = rt.ID
			t.Items = append(t.Items, it)
		}
	}
	if len(rt.Error) > 0 && string(rt.Error) != "null" {
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(rt.Error, &e) == nil {
			t.Error = e.Message
		}
	}
	if rt.StartedAt > 0 {
		t.StartedAt = time.Unix(rt.StartedAt, 0)
	}
	if rt.CompletedAt > 0 {
		t.CompletedAt = time.Unix(rt.CompletedAt, 0)
	}
	t.Duration = time.Duration(rt.DurationMs) * time.Millisecond
	if t.Duration == 0 && !t.StartedAt.IsZero() && t.CompletedAt.After(t.StartedAt) {
		t.Duration = t.CompletedAt.Sub(t.StartedAt)
	}
	return t
}

// TurnOptions overrides the thread's settings for one turn.
type TurnOptions struct {
	// ServiceTierForTurn overrides only newly started turns. "default" selects
	// standard speed even when the thread inherited priority from config.
	ServiceTierForTurn string
	References         []UserPart
	Model              string
	Effort             string
	// Approval overrides the thread's policy for this turn, so a session can
	// go from asking to running unattended without a new thread.
	Approval string
	Reviewer string
	Sandbox  string
	// Permission is the engine's own mode word when it has one — Claude Code
	// names its modes itself, and its enum is not a pair of policies.
	Permission string
	DSHTeam    string
	// Images are absolute paths to pictures the model should look at, as
	// pasted screenshots and attached files.
	Images []string
}

func turnInput(text string, opts TurnOptions) []map[string]any {
	input := []map[string]any{}
	if text != "" {
		input = append(input, map[string]any{"type": "text", "text": text, "text_elements": []any{}})
	}
	for _, path := range opts.Images {
		input = append(input, map[string]any{"type": "localImage", "path": path})
	}
	for _, ref := range opts.References {
		input = append(input, map[string]any{"type": ref.Type, "name": ref.Name, "path": ref.Path})
	}
	return input
}

// StartTurn sends a user message and returns the new turn's id.
func (c *Client) StartTurn(ctx context.Context, threadID, text string, opts TurnOptions) (string, error) {
	params := map[string]any{
		"threadId": threadID,
		"input":    turnInput(text, opts),
	}
	if opts.Model != "" {
		params["model"] = opts.Model
	}
	if opts.Effort != "" {
		params["effort"] = opts.Effort
	}
	if opts.ServiceTierForTurn != "" {
		params["serviceTierForTurn"] = opts.ServiceTierForTurn
	}
	if opts.Approval != "" {
		params["approvalPolicy"] = opts.Approval
	}
	if opts.Reviewer != "" {
		params["approvalsReviewer"] = opts.Reviewer
	}
	switch opts.Sandbox {
	case "read-only":
		params["sandboxPolicy"] = map[string]string{"type": "readOnly"}
	case "workspace-write":
		params["sandboxPolicy"] = map[string]string{"type": "workspaceWrite"}
	case "danger-full-access":
		params["sandboxPolicy"] = map[string]string{"type": "dangerFullAccess"}
	}
	var res struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if err := c.Call(ctx, "turn/start", params, &res); err != nil {
		return "", err
	}
	return res.Turn.ID, nil
}

// SteerTurn adds input to a turn already in flight.
func (c *Client) SteerTurn(ctx context.Context, threadID, turnID, text string, opts TurnOptions) error {
	params := map[string]any{
		"threadId":       threadID,
		"expectedTurnId": turnID,
		"input":          turnInput(text, opts),
	}
	return c.Call(ctx, "turn/steer", params, nil)
}

// InterruptTurn stops a turn.
func (c *Client) InterruptTurn(ctx context.Context, threadID, turnID string) error {
	return c.Call(ctx, "turn/interrupt", map[string]any{"threadId": threadID, "turnId": turnID}, nil)
}

// SetThreadName renames a thread.
func (c *Client) SetThreadName(ctx context.Context, threadID, name string) error {
	return c.Call(ctx, "thread/name/set", map[string]any{"threadId": threadID, "name": name}, nil)
}

// ArchiveThread moves a thread to the Done group, or back out of it. The
// server keeps it; listing archived threads still finds it.
func (c *Client) ArchiveThread(ctx context.Context, threadID string, archived bool) error {
	method := "thread/unarchive"
	if archived {
		method = "thread/archive"
	}
	return c.Call(ctx, method, map[string]any{"threadId": threadID}, nil)
}

// DeleteThread removes a thread and everything stored for it. Unlike
// archiving, this cannot be undone.
func (c *Client) DeleteThread(ctx context.Context, threadID string) error {
	return c.Call(ctx, "thread/delete", map[string]any{"threadId": threadID}, nil)
}

type ReasoningEffort = struct {
	Effort      string `json:"reasoningEffort"`
	Description string `json:"description"`
}

// Model describes one entry of the model picker.
type Model struct {
	ID            string            `json:"id"`
	Model         string            `json:"model"`
	DisplayName   string            `json:"displayName"`
	Description   string            `json:"description"`
	IsDefault     bool              `json:"isDefault"`
	DefaultEffort string            `json:"defaultReasoningEffort"`
	Hidden        bool              `json:"hidden"`
	ContextWindow int               `json:"modelContextWindow"`
	Efforts       []ReasoningEffort `json:"supportedReasoningEfforts"`

	ServiceTiers         []ModelServiceTier `json:"serviceTiers"`
	DefaultServiceTier   string             `json:"defaultServiceTier"`
	AdditionalSpeedTiers []string           `json:"additionalSpeedTiers"`
}

type ModelServiceTier struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// FastTier returns the wire ID advertised for Fast, never Ultrafast.
func (m Model) FastTier() string {
	for _, tier := range m.ServiceTiers {
		if tier.ID == "priority" || tier.ID == "fast" || strings.EqualFold(tier.Name, "Fast") {
			return tier.ID
		}
	}
	// Earlier catalogs called priority "fast" in additionalSpeedTiers.
	if len(m.ServiceTiers) == 0 && slices.Contains(m.AdditionalSpeedTiers, "fast") {
		return "priority"
	}
	return ""
}

// ListModels returns the models the account can use.
func (c *Client) ListModels(ctx context.Context) ([]Model, error) {
	var res struct {
		Data []Model `json:"data"`
	}
	if err := c.Call(ctx, "model/list", map[string]any{"limit": 100}, &res); err != nil {
		return nil, err
	}
	out := res.Data[:0]
	for _, m := range res.Data {
		if !m.Hidden {
			out = append(out, m)
		}
	}
	return out, nil
}

// Account is the signed-in account summary.
type Account struct {
	Type     string `json:"type"`
	Email    string `json:"email"`
	PlanType string `json:"planType"`
}

// ReadAccount returns the current account, if any.
func (c *Client) ReadAccount(ctx context.Context) (Account, bool, error) {
	var res struct {
		Account *Account `json:"account"`
	}
	if err := c.Call(ctx, "account/read", map[string]any{}, &res); err != nil {
		return Account{}, false, err
	}
	if res.Account == nil {
		return Account{}, false, nil
	}
	return *res.Account, true, nil
}

// RateLimits is the account's remaining allowance.
type RateLimits struct {
	Primary   *RateWindow `json:"primary"`
	Secondary *RateWindow `json:"secondary"`
}

// RateWindow is one of the rate limit windows.
type RateWindow struct {
	UsedPercent float64 `json:"usedPercent"`
	ResetsAt    int64   `json:"resetsAt"`
	WindowDur   int64   `json:"windowDurationMins"`
}

// ReadRateLimits returns the account rate limits.
func (c *Client) ReadRateLimits(ctx context.Context) (RateLimits, error) {
	var res struct {
		RateLimits RateLimits `json:"rateLimits"`
	}
	err := c.Call(ctx, "account/rateLimits/read", map[string]any{}, &res)
	return res.RateLimits, err
}

// Config is the effective Codex configuration.
type Config struct {
	ServiceTier     string
	Model           string
	ModelProvider   string
	ReasoningEffort string
	ApprovalPolicy  string
	CWD             string
}

// ReadConfig reads the effective configuration.
func (c *Client) ReadConfig(ctx context.Context) (Config, error) {
	var res struct {
		Config struct {
			ServiceTier     string `json:"service_tier"`
			Model           string `json:"model"`
			ModelProvider   string `json:"model_provider"`
			ReasoningEffort string `json:"model_reasoning_effort"`
			ApprovalPolicy  any    `json:"approval_policy"`
			CWD             string `json:"cwd"`
		} `json:"config"`
	}
	if err := c.Call(ctx, "config/read", map[string]any{}, &res); err != nil {
		return Config{}, err
	}
	cfg := Config{
		ServiceTier:     res.Config.ServiceTier,
		Model:           res.Config.Model,
		ModelProvider:   res.Config.ModelProvider,
		ReasoningEffort: res.Config.ReasoningEffort,
		CWD:             res.Config.CWD,
	}
	if s, ok := res.Config.ApprovalPolicy.(string); ok {
		cfg.ApprovalPolicy = s
	}
	return cfg, nil
}

// TurnPlanStep is one row of the agent's plan.
type TurnPlanStep struct {
	Step   string `json:"step"`
	Status string `json:"status"`
}

// DisplayName uses the thread's name, else its first user message.
func (s SessionInfo) DisplayName() string {
	if strings.TrimSpace(s.Name) != "" {
		return s.Name
	}
	p := strings.TrimSpace(s.Preview)
	if p == "" {
		return "New session"
	}
	p = strings.ReplaceAll(p, "\n", " ")
	const previewBytes = 60
	if len(p) > previewBytes {
		// Native confirmation dialogs require valid UTF-8.
		end := previewBytes
		for end > 0 && !utf8.RuneStart(p[end]) {
			end--
		}
		p = p[:end] + "…"
	}
	return p
}

// ProjectName is the last element of the thread's working directory.
// ProjectName is the folder a thread works in, as the sidebar groups it.
// A temporary folder's last part is a number, so it reads with its parent
// to stay distinguishable.
func (s SessionInfo) ProjectName() string {
	if s.CWD == "" {
		return ""
	}
	parts := strings.Split(strings.TrimRight(s.CWD, "/"), "/")
	if len(parts) == 0 {
		return s.CWD
	}
	name := parts[len(parts)-1]
	if name != "" && isDigits(name) && len(parts) > 1 {
		parent := parts[len(parts)-2]
		if parent == "T" || strings.HasPrefix(parent, "Test") {
			return "临时目录"
		}
		return parent + "/" + name
	}
	return name
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// TokenUsage is the token accounting reported for a thread.
type TokenUsage struct {
	InputTokens   int64 `json:"inputTokens"`
	CachedTokens  int64 `json:"cachedInputTokens"`
	OutputTokens  int64 `json:"outputTokens"`
	ContextWindow int64 `json:"modelContextWindow"`
}

func (u TokenUsage) Total() int64 {
	return u.InputTokens + u.OutputTokens
}

func (u TokenUsage) String() string {
	n := u.Total()
	switch {
	case n <= 0:
		return ""
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1000:
		return fmt.Sprintf("%dk", n/1000)
	default:
		return fmt.Sprint(n)
	}
}

// RequestPrediction only acknowledges the request. The optional suggestion
// arrives separately in thread/prediction/updated.
func (c *Client) RequestPrediction(ctx context.Context, threadID, turnID string) error {
	return c.Call(ctx, "thread/prediction/request", map[string]string{
		"threadId": threadID, "sourceTurnId": turnID,
	}, nil)
}
