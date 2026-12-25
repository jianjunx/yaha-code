package deepseek

import (
	"os"
	"testing"

	"my-codex/internal/agentapi"
)

func TestPreferencesACPServers(t *testing.T) {
	cmd, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := new(Client)
	c.SetPreferences(agentapi.Preferences{Servers: []agentapi.MCPServer{
		{Name: "a", Command: cmd}, {Name: "b", URL: "https://example.org/mcp"}, {Name: "c", Disabled: true},
	}})
	servers, err := c.mcpServers()
	if err != nil || len(servers) != 2 || servers[0]["command"] != cmd || servers[0]["type"] != nil || servers[0]["env"] == nil || servers[1]["type"] != "http" || servers[1]["headers"] == nil {
		t.Fatal(servers, err)
	}
}
