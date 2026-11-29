package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// state is the little that survives a launch: the thread to reopen, the
// choices the composer shows, and what each project left open.
type state struct {
	LastThread  string `json:"lastThread"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	Approval    string `json:"approval"`
	Sandbox     string `json:"sandbox"`
	Theme       string `json:"theme"`
	SidebarOpen bool   `json:"sidebarOpen"`
	Workspace   string `json:"workspace"`

	// SidebarWidth and PanelWidth are the widths the dividers were left at.
	SidebarWidth float32 `json:"sidebarWidth"`
	PanelWidth   float32 `json:"panelWidth"`

	// Projects is the strip each project left behind, by folder.
	Projects map[string]projectTabs `json:"projects"`

	// Pinned threads and projects rise to the top of their list; removed
	// ones stay out of the sidebar without their chats being lost.
	PinnedThreads   []string `json:"pinnedThreads"`
	PinnedProjects  []string `json:"pinnedProjects"`
	RemovedProjects []string `json:"removedProjects"`

	// RecentOpen and RecentArchived fold 最近 and show its archive.
	RecentOpen     bool `json:"recentOpen"`
	RecentArchived bool `json:"recentArchived"`
}

func statePath() string {
	// MYCODEX_STATE pins the file, so a test run does not overwrite the
	// state of the app the user is running.
	if p := os.Getenv("MYCODEX_STATE"); p != "" {
		return p
	}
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
		LastThread:     a.lastThread,
		Model:          a.model,
		Effort:         a.effort,
		Approval:       a.approvalPolicy,
		Sandbox:        a.sandbox,
		Theme:          a.themeMode,
		SidebarOpen:    !a.collapsed,
		Workspace:      a.cwd,
		SidebarWidth:   a.sideW,
		PanelWidth:     a.panelW,
		PinnedThreads:  keysWhere(a.pinned),
		PinnedProjects: append([]string(nil), a.pinnedProjects...),
		RemovedProjects: func() []string {
			out := make([]string, 0, len(a.removed))
			for p := range a.removed {
				out = append(out, p)
			}
			return out
		}(),
		RecentOpen:     a.recentOpen,
		RecentArchived: a.recentArchived,
	}
	if a.current != nil && a.current.Info.ID != "" {
		st.LastThread = a.current.Info.ID
	}
	// The project on screen is not in projectTabs yet; it is captured here.
	st.Projects = make(map[string]projectTabs, len(a.projectTabs)+1)
	for k, v := range a.projectTabs {
		st.Projects[k] = v
	}
	st.Projects[projectKey(a.cwd)] = projectTabs{Tabs: a.snapshotTabs(), Index: a.tabIndex}
	go func() {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		data, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			return
		}
		_ = os.WriteFile(path, data, 0o644)
	}()
}

// keysWhere lists a set's members.
func keysWhere(set map[string]bool) []string {
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for k, on := range set {
		if on {
			out = append(out, k)
		}
	}
	return out
}
