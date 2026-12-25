package agentapi

// Preferences are user-owned additions to a single engine. Published slices
// are immutable so a running client and the state writer can share a snapshot.
type Preferences struct {
	Models  []ModelEntry `json:"models,omitempty"`
	Servers []MCPServer  `json:"servers,omitempty"`
}

type ModelEntry struct {
	ID     string `json:"id"`
	Label  string `json:"label,omitempty"`
	Custom bool   `json:"custom,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
}

type MCPServer struct {
	Name     string   `json:"name"`
	Command  string   `json:"command,omitempty"`
	Args     []string `json:"args,omitempty"`
	URL      string   `json:"url,omitempty"`
	Disabled bool     `json:"disabled,omitempty"`
}

// Configurable clients consume Yaha's additions at their native launch boundary.
type Configurable interface {
	SetPreferences(Preferences)
}
