package claude

// Catalog is what the CLI says it carries once a session starts: the
// commands a person can ask for, the skills and agents behind them, the MCP
// servers it connected, and where it is allowed to work.
type Catalog struct {
	Commands       []string    `json:"commands"`
	Skills         []string    `json:"skills"`
	Agents         []string    `json:"agents"`
	MCPServers     []MCPServer `json:"mcpServers"`
	Plugins        []Plugin    `json:"plugins"`
	Directories    []string    `json:"directories"`
	Model          string      `json:"model"`
	Native         bool        `json:"native"`
	PermissionMode string      `json:"permissionMode"`
}

// MCPServer is one server the CLI reports on its extension card.
type MCPServer struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Source string `json:"source"`
}

// Plugin is one installed plugin behind a skill or command.
type Plugin struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Source  string `json:"source"`
}

// Catalog is the last catalog a session reported. It is replaced whenever a
// conversation starts a CLI process, which is when the CLI announces itself.
func (c *Client) Catalog() Catalog {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.catalog
}
