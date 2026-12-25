package agent

import (
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"my-codex/internal/agentapi"
)

// state is the little that survives a launch: the thread to reopen, the
// choices the composer shows, and what each project left open.
type state struct {
	AgentPreferences map[agentapi.Kind]agentapi.Preferences `json:"agentPreferences,omitempty"`

	LastThread       string `json:"lastThread"`
	Model            string `json:"model"`
	Effort           string `json:"effort"`
	Approval         string `json:"approval"`
	ApprovalReviewer string `json:"approvalReviewer,omitempty"`
	Sandbox          string `json:"sandbox"`
	ClaudeMode       string `json:"claudeMode,omitempty"`
	Theme            string `json:"theme"`
	SidebarOpen      bool   `json:"sidebarOpen"`
	Workspace        string `json:"workspace"`

	// AutoSave is how a file's text gets back to disk — "off", "focus" or
	// "delay" — and AutoSaveDelay the wait the delay is, in milliseconds.
	AutoSave      string `json:"autoSave"`
	AutoSaveDelay int    `json:"autoSaveDelay"`

	// SidebarWidth and PanelWidth are the widths the dividers were left at.
	SidebarWidth float32 `json:"sidebarWidth"`
	PanelWidth   float32 `json:"panelWidth"`

	// Projects is the strip each project left behind, by folder.
	Projects map[string]projectTabs `json:"projects"`

	// Pinned threads and projects rise to the top of their list; removed
	// ones stay out of the sidebar without their chats being lost.
	FoldedProjects        []string `json:"foldedProjects,omitempty"`
	ExpandedProjectGroups []string `json:"expandedProjectGroups,omitempty"`
	PinnedThreads         []string `json:"pinnedThreads"`
	PinnedProjects        []string `json:"pinnedProjects"`
	RemovedProjects       []string `json:"removedProjects"`

	// RecentOpen and RecentArchived fold 最近 and show its archive.
	RecentOpen     bool `json:"recentOpen"`
	RecentArchived bool `json:"recentArchived"`

	// The window's furniture: which tool the right strip shows and the one
	// folding brings back, the drawer under the conversation, and how much
	// of the tree is open.
	Panel                   string  `json:"panel"`
	LastPanel               string  `json:"lastPanel"`
	TermOpen                bool    `json:"termOpen"`
	TermHeight              float32 `json:"termHeight"`
	ShowHidden              bool    `json:"showHidden"`
	TreeOpen                bool    `json:"treeOpen"`
	GitHistoryOpen          bool    `json:"gitHistoryOpen"`
	GitHistoryLayoutVersion int     `json:"gitHistoryLayoutVersion,omitempty"`
}

// The state lives under the app's own name. The app used to be called
// My Codex, so the folder it left behind is still read once, and the
// window the user had comes back with the new name.
const (
	stateDir  = "yaha-code"
	legacyDir = "my-codex"
)

func statePath() string {
	// YAHA_CODE_STATE pins the file, so a test run does not overwrite the
	// state of the app the user is running. The old name still works.
	if p := os.Getenv("YAHA_CODE_STATE"); p != "" {
		return p
	}
	if p := os.Getenv("MYCODEX_STATE"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, stateDir, "state.json")
}

// migrateState brings the state of the old name along, the first time the
// new name runs: a state file that is already there wins, and the old one
// is left where it is, so nothing is thrown away. A pinned path — a test
// run, a second copy — is left alone.
func migrateState() {
	if os.Getenv("YAHA_CODE_STATE") != "" || os.Getenv("MYCODEX_STATE") != "" {
		return
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return
	}
	newPath := filepath.Join(dir, stateDir, "state.json")
	if _, err := os.Stat(newPath); err == nil {
		return
	}
	data, err := os.ReadFile(filepath.Join(dir, legacyDir, "state.json"))
	if err != nil {
		return
	}
	writeStateFile(newPath, data)
}

func loadState() state {
	// The defaults are the window a first launch opens: the tree with
	// hidden files, the tree expanded, history collapsed and a 250 DIP drawer. A
	// field the file does not carry keeps them.
	st := state{
		SidebarOpen:    true,
		ShowHidden:     true,
		TreeOpen:       true,
		GitHistoryOpen: false,
		TermHeight:     termDefaultHeight,
	}
	path := statePath()
	if path == "" {
		return st
	}
	migrateState()
	file, err := os.Open(path)
	if err != nil {
		return st
	}
	defer file.Close()
	// Tighten older state files as soon as their drafts are loaded.
	if info, err := file.Stat(); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o077 != 0 {
		_ = file.Chmod(0o600)
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return st
	}
	_ = json.Unmarshal(data, &st)
	// Earlier versions saved an expanded default before the fixed history footer existed.
	if st.GitHistoryLayoutVersion == 0 {
		st.GitHistoryOpen = false
		for _, project := range st.Projects {
			if project.View != nil {
				project.View.GitHistoryOpen = false
			}
		}
	}
	return st
}

// saveState hands a snapshot to the one writer. It never writes the file
// from the caller: two saves in a frame used to race over the same path,
// which can leave the older snapshot on disk or a truncated file, and a
// file that will not parse is a silent reset of every choice the window
// remembers.
func (a *App) saveState() {
	path := statePath()
	if path == "" {
		return
	}
	st := state{
		AgentPreferences:        maps.Clone(a.preferences),
		GitHistoryLayoutVersion: 1,
		LastThread:              a.lastThread,
		Model:                   a.model,
		Effort:                  a.effort,
		Approval:                a.approvalPolicy,
		ApprovalReviewer:        a.approvalReviewer,
		Sandbox:                 a.sandbox,
		ClaudeMode:              a.claudeMode,
		Theme:                   a.themeMode,
		SidebarOpen:             !a.collapsed,
		Workspace:               a.cwd,
		AutoSave:                a.autoSave,
		AutoSaveDelay:           a.autoSaveDelay,
		SidebarWidth:            a.sideW,
		PanelWidth:              a.panelW,
		FoldedProjects:          keysWhere(a.folded),
		ExpandedProjectGroups:   keysWhere(a.groupExpanded),
		PinnedThreads:           keysWhere(a.pinned),
		PinnedProjects:          append([]string(nil), a.pinnedProjects...),
		RemovedProjects:         keysWhere(a.removed),
		RecentOpen:              a.recentOpen,
		RecentArchived:          a.recentArchived,
		Panel:                   panelName(a.panel),
		LastPanel:               panelName(a.lastPanel),
		TermOpen:                a.termOpen,
		TermHeight:              a.termHeight,
		ShowHidden:              a.showHidden,
		TreeOpen:                a.treeOpen,
		GitHistoryOpen:          a.gitHistoryOpen,
	}
	if a.current != nil && a.current.Info.ID != "" {
		st.LastThread = a.current.Info.ID
	}
	// The project on screen is not in projectTabs yet; it is captured here.
	st.Projects = make(map[string]projectTabs, len(a.projectTabs)+1)
	for k, v := range a.projectTabs {
		st.Projects[k] = v
	}
	key := projectKey(a.cwd)
	st.Projects[key] = projectTabs{
		Tabs:     a.snapshotTabs(),
		Index:    a.tabIndex,
		Expanded: a.expandedUnder(key),
		Options:  a.currentProjectOptions(),
		View:     a.snapshotProjectView(),
	}

	stateMu.Lock()
	stateWant, stateWantPath = &st, path
	writing := stateWriting
	stateWriting = true
	stateMu.Unlock()
	if !writing {
		go drainState()
	}
}

// The writer's mailbox: the newest snapshot waiting for the disk, and at
// most one goroutine draining it. A save that arrives while a write runs
// replaces the one waiting, so the file always ends on the latest state.
var (
	stateMu       sync.Mutex
	stateWant     *state
	stateWantPath string
	stateWriting  bool
)

func drainState() {
	for {
		stateMu.Lock()
		st, path := stateWant, stateWantPath
		stateWant = nil
		if st == nil {
			stateWriting = false
			stateMu.Unlock()
			return
		}
		stateMu.Unlock()

		writeState(st, path)
	}
}

// flushState writes the newest snapshot before the window is gone. The
// window's own saves are asynchronous, and a process that quits in the
// middle of one would otherwise leave the file a step behind — the drawer
// a drag opened, the panel a click unfolded.
func flushState() {
	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		stateMu.Lock()
		if !stateWriting {
			// The writer is idle, so the mailbox holds every save made
			// while it ran: taking it here cannot lose one.
			st, path := stateWant, stateWantPath
			stateWant = nil
			stateMu.Unlock()
			if st != nil && path != "" {
				writeState(st, path)
			}
			return
		}
		stateMu.Unlock()
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func writeState(st *state, path string) {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	writeStateFile(path, data)
}

func writeStateFile(path string, data []byte) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	// CreateTemp opens a fresh 0600 file, even when an older state file was shared.
	file, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr == nil && closeErr == nil {
		_ = os.Rename(file.Name(), path)
	}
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
