package deepseek

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-codex/internal/codex"
)

// Optional interoperability check with the real CLI and a local Messages
// endpoint. No workspace files, provider keys or paid requests are needed.
func TestHarnessLocal(t *testing.T) {
	path := os.Getenv("YAHA_TEST_DSH")
	if path == "" {
		t.Skip("set YAHA_TEST_DSH to the absolute dsh executable")
	}
	for _, source := range []string{"", "home", "web", "acp"} {
		t.Run("profile-"+source, func(t *testing.T) { testHarnessProvider(t, path, source) })
	}
}
func testHarnessProvider(t *testing.T, path, source string) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		if (source == "home" || source == "web") && r.Header.Get("x-api-key") != "test-provider-key" {
			t.Errorf("missing provider credential")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"deepseek-v4-flash","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":7,"output_tokens":0}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"local reply"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":2}}`,
			`{"type":"message_stop"}`,
		} {
			var v struct{ Type string }
			_ = json.Unmarshal([]byte(event), &v)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", v.Type, event)
		}
	}))
	defer server.Close()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DSH_HOME", filepath.Join(home, ".dsh"))
	t.Setenv("DEEPSEEK_API_KEY", "local-test")
	t.Setenv("DEEPSEEK_BASE_URL", server.URL)
	cwd := t.TempDir()
	store := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	opts := codex.TurnOptions{Effort: "low"}
	if source == "acp" {
		v, err := Providers(ctx, path, ProviderRequest{Action: "list"})
		if err != nil {
			t.Fatal(err)
		}
		p := v.Providers[0]
		p.URL = server.URL
		if _, err := Providers(ctx, path, ProviderRequest{Action: "connection", Provider: p, Key: "local-test", Revision: v.Revision}); err != nil {
			t.Fatal(err)
		}
	} else if source != "" {
		call := func(r ProviderRequest) ProviderResult {
			t.Helper()
			v, e := Providers(ctx, path, r)
			if e != nil {
				t.Fatal(e)
			}
			return v
		}
		if source == "web" {
			file := configPaths()[2]
			os.MkdirAll(filepath.Dir(file), 0700)
			if err := os.WriteFile(file, []byte("- id: llm-pi-ai\n  config:\n    providers:\n      local-test:\n        api: anthropic-messages\n        apiKeyEnv: LOCAL_TEST_KEY\n        baseURL: "+server.URL+"\n        models: [{id: custom-model}]\n"), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("LOCAL_TEST_KEY", "test-provider-key")
		} else {
			v := call(ProviderRequest{Action: "list"})
			p := Provider{ID: "local-test", URL: server.URL, API: "anthropic-messages"}
			r := ProviderRequest{Action: "connection", Revision: v.Revision, Provider: p, Key: "test-provider-key"}
			call(r)
			if _, err := Providers(ctx, path, r); err == nil {
				t.Fatal("stale save accepted")
			}
			v = call(ProviderRequest{Action: "list"})
			p = v.Providers[0]
			if p.ID != "local-test" || len(p.Models) != 0 || !p.Stored {
				t.Fatal("empty provider not preserved")
			}
			probe := newClient(path, cwd, t.TempDir())
			if _, err := probe.StartThread(ctx, codex.ThreadOptions{CWD: cwd}); err != nil {
				probe.Close()
				t.Fatal(err)
			}
			probe.Close()
			<-probe.conn.Done()
			for _, id := range []string{"custom-model", "second-model"} {
				v = call(ProviderRequest{Action: "list"})
				p = v.Providers[0]
				p.Models = append(p.Models, ProviderModel{ID: id, Efforts: []string{"low", "high"}, EffortsChanged: true})
				call(ProviderRequest{Action: "models", Revision: v.Revision, Provider: p})
			}
		}
		v := call(ProviderRequest{Action: "list"})
		p := v.Providers[0]
		if p.ID != "local-test" || p.Source != source || len(p.Models) != map[string]int{"home": 2, "web": 1}[source] {
			t.Fatal(p)
		}
		if source == "home" && !p.Stored {
			t.Fatal("missing stored key")
		}
		if !strings.Contains(call(ProviderRequest{Action: "test", Provider: p, Revision: v.Revision}).Message, "200") {
			t.Fatal("test")
		}
		opts = codex.TurnOptions{Model: `["local-test","custom-model"]`}
		if source == "home" {
			if len(p.Models[0].Efforts) != 2 {
				t.Fatal(p.Models)
			}
			opts.Effort = "high"
		}
	}
	finished := make(chan string, 2)
	c := newClient(path, cwd, store)
	defer c.Close()
	c.SetHooks(func(method string, b json.RawMessage) {
		if method == "turn/completed" {
			finished <- string(b)
		}
	}, nil, nil)
	info, err := c.StartThread(ctx, codex.ThreadOptions{CWD: cwd})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.StartTurn(ctx, info.ID, "Reply briefly", opts); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-finished:
		t.Log(result)
	case <-ctx.Done():
		t.Fatal(ctx.Err(), c.Stderr())
	}
	if source == "home" {
		if got := c.sessionOption(info.ID, "reasoning_effort").CurrentValue; got != "high" {
			t.Fatalf("effort=%q", got)
		}
		opts.Effort = ""
		if err := c.configure(ctx, info.ID, info.SessionID, opts); err != nil {
			t.Fatal(err)
		}
		if got := c.sessionOption(info.ID, "reasoning_effort").CurrentValue; got != "" {
			t.Fatalf("default effort=%q", got)
		}
	}
	c.Close()
	<-c.conn.Done()
	next := newClient(path, cwd, store)
	defer next.Close()
	_, turns, err := next.ResumeThread(ctx, info.ID, codex.ResumeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 1 || turns[0].Status != "completed" || len(turns[0].Items) < 2 || turns[0].Items[1].Text != "local reply" {
		t.Fatal(turns)
	}
}

func TestHarnessLocalPrivateProviders(t *testing.T) {
	path := os.Getenv("YAHA_TEST_DSH")
	if path == "" {
		t.Skip("set YAHA_TEST_DSH")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("DSH_HOME", home)
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(config, "yaha-code", "engines", "deepseek", "release-test")
	bin := filepath.Join(stage, "node_modules", ".bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, filepath.Join(bin, "dsh")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(path), filepath.Join(stage, "runtime")); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(stage, "dsh")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	result, err := Providers(t.Context(), wrapper, ProviderRequest{Action: "list"})
	if err != nil || len(result.Providers) == 0 {
		t.Fatal("cannot load providers from private release", err)
	}
}

func TestHarnessLocalProviderFiles(t *testing.T) {
	path := os.Getenv("YAHA_TEST_DSH")
	if path == "" {
		t.Skip("set YAHA_TEST_DSH")
	}
	home := t.TempDir()
	t.Setenv("DSH_HOME", home)
	t.Setenv("HOME", home)
	call := func(r ProviderRequest) ProviderResult {
		t.Helper()
		v, e := Providers(t.Context(), path, r)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	list := func() ProviderResult { return call(ProviderRequest{Action: "list"}) }
	file := configPaths()[2]
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`# preserve
- id: llm-pi-ai
  config:
    providers:
      team:
        api: openai-responses
        apiKeyEnv: TEAM_SECRET
        baseURL: https://gateway.example/v1
        models:
          - id: previous
            input: [text, image]
      openai: {}
- id: other
  config: {untouched: true}
`), 0600); err != nil {
		t.Fatal(err)
	}
	v := list()
	p := v.Providers[0]
	if len(v.Providers[1].Models) == 0 || !v.Providers[1].Inherited {
		t.Fatal("missing native catalog")
	}
	p.Models[0].ID = "next"
	p.Name = "Team"
	call(ProviderRequest{Action: "connection", Provider: p, Key: "example-test-key", Revision: v.Revision})
	v = list()
	if v.Providers[0].Models[0].ID != "previous" {
		t.Fatal("connection changed models")
	}
	p.Name = "must not overwrite connection"
	call(ProviderRequest{Action: "models", Provider: p, Revision: v.Revision})
	v = list()
	if v.Providers[0].Name != "Team" {
		t.Fatal("model edit changed connection")
	}
	b, err := os.ReadFile(file)
	if err != nil || !v.Providers[0].Stored || v.Providers[0].Models[0].ID != "next" {
		t.Fatal(err)
	}
	for _, want := range []string{"# preserve", "image", "untouched", "openai:"} {
		if !strings.Contains(string(b), want) {
			t.Fatal(want)
		}
	}
	data, _ := json.Marshal(v)
	if strings.Contains(string(b)+string(data), "example-test-key") {
		t.Fatal("credential leak")
	}
	p = v.Providers[0]
	p.Models = nil
	call(ProviderRequest{Action: "models", Provider: p, Revision: v.Revision})
	v = list()
	for _, provider := range v.Providers {
		if provider.ID == "team" {
			p = provider
		}
	}
	if len(p.Models) != 0 || p.Source != "web" {
		t.Fatal("last model removal")
	}
	p.Models = []ProviderModel{{ID: "back"}}
	call(ProviderRequest{Action: "models", Provider: p, Revision: v.Revision})
	v = list()
	call(ProviderRequest{Action: "delete", Provider: p, Revision: v.Revision})
	v = list()
	if len(v.Providers) != 2 || v.Providers[0].ID != "openai" {
		t.Fatal("delete affected neighbors")
	}
}

func TestHarnessLocalDiscovery(t *testing.T) {
	path := os.Getenv("YAHA_TEST_DSH")
	if path == "" {
		t.Skip("set YAHA_TEST_DSH")
	}
	home := t.TempDir()
	t.Setenv("DSH_HOME", home)
	t.Setenv("HOME", home)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error(r.Method)
		}
		switch r.URL.Path {
		case "/anthropic/v1/models":
			if r.Header.Get("x-api-key") != "fixture" {
				t.Error("anthropic auth")
			}
			if r.URL.Query().Get("after_id") == "" {
				fmt.Fprint(w, `{"data":[{"id":"one","display_name":"One"}],"last_id":"one","has_more":true}`)
			} else {
				fmt.Fprint(w, `{"data":[{"id":"two"}]}`)
			}
		case "/gemini/models":
			if r.Header.Get("x-goog-api-key") != "fixture" {
				t.Error("gemini auth")
			}
			if r.URL.Query().Get("pageToken") == "" {
				fmt.Fprint(w, `{"models":[{"name":"models/one","displayName":"One"},{"name":"models/skip","supportedGenerationMethods":["embedContent"]}],"nextPageToken":"next"}`)
			} else {
				fmt.Fprint(w, `{"models":[{"name":"models/two"}]}`)
			}
		case "/chat/models", "/responses/models":
			if r.Header.Get("Authorization") != "Bearer fixture" {
				t.Error("openai auth")
			}
			fmt.Fprint(w, `{"data":[{"id":"one","name":"One","context_length":4096,"supported_reasoning_efforts":["low","high","invalid"]},{"id":"two"},{"id":"two"}]}`)
		default:
			http.Error(w, "fixture", 401)
		}
	}))
	defer s.Close()
	for id, api := range map[string]string{"chat": "openai-completions", "responses": "openai-responses", "anthropic": "anthropic-messages", "gemini": "google-generative-ai", "bad": "openai-completions"} {
		t.Run(id, func(t *testing.T) {
			call := func(req ProviderRequest) ProviderResult {
				t.Helper()
				res, err := Providers(t.Context(), path, req)
				if err != nil {
					t.Fatal(err)
				}
				return res
			}
			list := func() ProviderResult { return call(ProviderRequest{Action: "list"}) }
			p := Provider{ID: "my-" + id, URL: s.URL + "/" + id, API: api}
			call(ProviderRequest{Action: "connection", Provider: p, Revision: list().Revision, Key: "fixture"})
			p.Source = "home"
			req := ProviderRequest{Action: "discover", Provider: p, Revision: list().Revision}
			if id == "bad" {
				_, err := Providers(t.Context(), path, req)
				if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "fixture") {
					t.Fatal(err)
				}
				return
			}
			p.Models = call(req).Models
			if id == "chat" && (len(p.Models) == 0 || len(p.Models[0].Efforts) != 2) {
				t.Fatal(p.Models)
			}
			if len(p.Models) != 2 || p.Models[0].ID != "one" || p.Models[0].Name != "One" || p.Models[1].ID != "two" {
				t.Fatal(p.Models)
			}
			call(ProviderRequest{Action: "models", Provider: p, Revision: req.Revision})
			for _, v := range list().Providers {
				if v.ID == p.ID && len(v.Models) == 2 {
					return
				}
			}
			t.Fatal("batch was not persisted")
		})
	}
}

func TestHarnessLocalPermissions(t *testing.T) {
	path := os.Getenv("YAHA_TEST_DSH")
	if path == "" {
		t.Skip("set YAHA_TEST_DSH")
	}
	home := t.TempDir()
	dir := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DSH_HOME", filepath.Join(home, ".dsh"))
	t.Setenv("DSH_PERMISSION_MODE", "read-only")
	t.Setenv("DEEPSEEK_BASE_URL", "http://127.0.0.1:1")
	t.Setenv("DEEPSEEK_API_KEY", "fixture")
	c := newClient(path, dir, t.TempDir())
	defer c.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	info, err := c.StartThread(ctx, codex.ThreadOptions{CWD: dir})
	if err != nil {
		t.Fatal(err, c.Stderr())
	}
	if c.mode != "" || info.DSHManaged {
		t.Fatal("unexpected permission override")
	}
	for _, mode := range []string{"workspace-write", "read-only", "workspace-write", ""} {
		info, _, err = c.history.read(info.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.resume(ctx, info, mode, ""); err != nil {
			t.Fatal(err, c.Stderr())
		}
		if mode == "" && c.mode != "native" {
			t.Fatal("did not restore the user's configured preset")
		}
	}
	for _, team := range []string{"on", "off"} {
		if err := c.resume(ctx, info, "workspace-write", team); err != nil {
			t.Fatal(err, c.Stderr())
		}
	}
	if os.Getenv("DSH_PERMISSION_MODE") != "read-only" {
		t.Fatal("modified inherited default")
	}

}

func TestHarnessLocalPlugins(t *testing.T) {
	path := os.Getenv("YAHA_TEST_DSH")
	if path == "" {
		t.Skip("set YAHA_TEST_DSH")
	}
	t.Setenv("DSH_HOME", t.TempDir())
	const id = "@deepseek-ai/dsh-timeline"
	check := func(req PluginRequest, want bool) {
		t.Helper()
		entries, err := Plugins(t.Context(), path, req)
		if err != nil {
			t.Fatal(err)
		}
		var seen, tools bool
		for _, e := range entries {
			if e.Tool {
				tools = true
			}
			if e.ID == id {
				seen = true
				if e.Enabled != want {
					t.Fatal(e)
				}
			}
		}
		if !seen || !tools {
			t.Fatal(entries)
		}
	}
	check(PluginRequest{Action: "list"}, false)
	before := configStamp()
	check(PluginRequest{Action: "toggle", Target: id, Enabled: true}, true)
	if configStamp() == before {
		t.Fatal("plugin changes must trigger ACP reconnect")
	}
	check(PluginRequest{Action: "list"}, true)
	check(PluginRequest{Action: "toggle", Target: id}, false)
}

func TestHarnessLocalPrediction(t *testing.T) {
	path := os.Getenv("YAHA_TEST_DSH")
	if path == "" {
		t.Skip("set YAHA_TEST_DSH")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DSH_HOME", home)
	t.Setenv("DEEPSEEK_API_KEY", "local-test")
	requested := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "local-test" || body["tools"] != nil || body["max_tokens"] != float64(96) {
			t.Error(r.URL.Path, body)
		}
		w.Header().Set("Content-Type", "application/json")
		if body["system"] == "生成中文标题" {
			if !strings.Contains(fmt.Sprint(body["messages"]), "+hello") {
				t.Error("missing diff")
			}
			fmt.Fprint(w, `{"content":[{"type":"text","text":"新增问候语"}]}`)
			return
		}
		select {
		case requested <- fmt.Sprint(body["model"]):
		default:
			t.Error("duplicate prediction request")
		}
		fmt.Fprint(w, `{"content":[{"type":"text","text":"运行测试"}]}`)
	}))
	defer server.Close()
	t.Setenv("DEEPSEEK_BASE_URL", server.URL)
	cwd := t.TempDir()
	c := newClient(path, cwd, t.TempDir())
	defer c.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	info, err := c.StartThread(ctx, codex.ThreadOptions{CWD: cwd})
	if err != nil {
		t.Fatal(err)
	}
	model := c.sessionOption(info.ID, "model").CurrentValue
	input := PredictionInput{Model: model, User: "修复", Reply: "已修复"}
	if got := c.Predict(ctx, info.ID, input); got != "运行测试" {
		t.Fatalf("model=%q, before=%v after=%v suggestion=%q", model, c.config, configStamp(), got)
	}
	var choice []string
	if json.Unmarshal([]byte(model), &choice) != nil || len(choice) != 2 || <-requested != choice[1] {
		t.Fatal("prediction used a different model")
	}
	commit := CommitInput{Model: model, Instructions: "生成中文标题", Changes: "+hello"}
	title, err := Providers(ctx, path, ProviderRequest{Action: "commit", Commit: &commit})
	if err != nil || title.Suggestion != "新增问候语" {
		t.Fatal("commit message", title, err)
	}
	input.Model = `["unknown","deepseek-v4-flash"]`
	result, err := Providers(ctx, path, ProviderRequest{Action: "predict", Prediction: &input})
	if err != nil || result.Suggestion != "" {
		t.Fatal("unexpected provider fallback", result, err)
	}
}
