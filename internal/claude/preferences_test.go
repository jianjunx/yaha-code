package claude

import (
	"encoding/json"
	"slices"
	"testing"

	"my-codex/internal/agentapi"
)

func TestPreferencesOverride(t *testing.T) {
	c := new(Client)
	c.SetPreferences(agentapi.Preferences{
		Models:  []agentapi.ModelEntry{{ID: "custom-gateway", Custom: true}},
		Servers: []agentapi.MCPServer{{Name: "api", URL: "https://example.org/mcp"}, {Name: "local", Command: "tool"}, {Name: "off", Disabled: true}},
	})
	if c.selectedModel("custom-gateway") != "custom-gateway" {
		t.Fatal("selected custom model was discarded")
	}
	var config struct {
		MCPServers map[string]struct {
			Type, URL, Command string
			Args               []string
		}
	}
	if err := json.Unmarshal([]byte(c.mcpConfig), &config); err != nil {
		t.Fatal(err)
	}
	if len(config.MCPServers) != 2 || config.MCPServers["api"].Type != "http" || config.MCPServers["local"].Args == nil {
		t.Fatal(c.mcpConfig)
	}
	c.SetPreferences(agentapi.Preferences{})
	if c.mcpConfig != "" {
		t.Fatal("old MCP configuration still active")
	}
}

func TestPromptSuggestion(t *testing.T) {
	p := &sessionProc{threadID: "chat", turn: "one"}
	if slices.Contains(p.args(), "--prompt-suggestions") {
		t.Fatal("unexpected opt-in")
	}
	p.suggestions = true
	if !slices.Contains(p.args(), "--prompt-suggestions") {
		t.Fatal("missing opt-in")
	}
	c := new(Client)
	count := 0
	c.notify = func(method string, data json.RawMessage) {
		if method != "thread/prediction/updated" {
			return
		}
		var ev struct {
			ThreadID, SourceTurnID string
			Result                 struct{ Type, Text string }
		}
		if json.Unmarshal(data, &ev) != nil || ev.SourceTurnID != "one" || ev.ThreadID != "chat" || ev.Result.Type != "completed" || ev.Result.Text != "run it" {
			t.Fatal(string(data))
		}
		count++
	}
	var suggestion event
	if err := json.Unmarshal([]byte(`{"type":"prompt_suggestion","suggestion":"run it","session_id":"chat"}`), &suggestion); err != nil {
		t.Fatal(err)
	}
	c.handleEvent(p, event{Type: "result", Subtype: "success"})
	c.handleEvent(p, suggestion)
	c.handleEvent(p, suggestion)
	if count != 1 {
		t.Fatal(count)
	}
}
