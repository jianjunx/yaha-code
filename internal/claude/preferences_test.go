package claude

import (
	"encoding/json"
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
