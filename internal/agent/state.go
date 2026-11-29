package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// state is the little that survives a launch: the thread to reopen and the
// choices the composer shows.
type state struct {
	LastThread  string `json:"lastThread"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	Approval    string `json:"approval"`
	Sandbox     string `json:"sandbox"`
	Theme       string `json:"theme"`
	SidebarOpen bool   `json:"sidebarOpen"`
	Workspace   string `json:"workspace"`
}

func statePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "my-codex", "state.json")
}

func loadState() state {
	st := state{SidebarOpen: true}
	path := statePath()
	if path == "" {
		return st
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return st
	}
	_ = json.Unmarshal(data, &st)
	return st
}

// saveState writes the state off the UI thread; failures are not worth
// interrupting the user for.
func (a *App) saveState() {
	path := statePath()
	if path == "" {
		return
	}
	st := state{
		LastThread:  a.lastThread,
		Model:       a.model,
		Effort:      a.effort,
		Approval:    a.approvalPolicy,
		Sandbox:     a.sandbox,
		Theme:       a.themeMode,
		SidebarOpen: !a.collapsed,
		Workspace:   a.cwd,
	}
	if a.current != nil && a.current.Info.ID != "" {
		st.LastThread = a.current.Info.ID
	}
	go func() {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		data, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			return
		}
		_ = os.WriteFile(path, data, 0o644)
	}()
}
