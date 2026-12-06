package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"my-codex/internal/codex"
)

// TestMain keeps the suite off the state file of the app the user runs.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "my-codex-test")
	if err == nil {
		_ = os.Setenv("MYCODEX_STATE", filepath.Join(dir, "state.json"))
	}
	code := m.Run()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}

func TestProjectTabsFollowTheFolder(t *testing.T) {
	a := New()
	a.projectTabs = map[string]projectTabs{}
	dir := t.TempDir()
	file := filepath.Join(dir, "x.go")
	if err := os.WriteFile(file, []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	home := &Session{Info: codex.SessionInfo{ID: "a1", CWD: dir}}
	away := &Session{Info: codex.SessionInfo{ID: "b1", CWD: t.TempDir()}}
	a.sessions = map[string]*Session{"a1": home, "b1": away}
	a.cwd = dir
	a.tabs = []Tab{{Kind: TabThread, S: home}, {Kind: TabFile, Path: file, Wrap: true}}
	a.tabIndex = 0

	// Leaving puts the strip away under the folder it belonged to.
	a.openProject(away.Info.CWD)
	if len(a.tabs) != 0 || a.tabIndex != -1 {
		t.Fatalf("a new project starts on its own page: %+v index=%d", a.tabs, a.tabIndex)
	}
	if saved, ok := a.projectTabs[dir]; !ok || len(saved.Tabs) != 2 || saved.Index != 0 {
		t.Fatalf("the strip left behind: %+v", a.projectTabs)
	}

	// Opening a conversation elsewhere takes the window to its project and
	// brings back that project's strip.
	a.tabs = []Tab{{Kind: TabThread, S: away}}
	a.tabIndex = 0
	a.openProject(dir)
	if len(a.tabs) != 2 || a.tabIndex != 0 || a.tabs[0].S != home {
		t.Fatalf("back home: %+v index=%d", a.tabs, a.tabIndex)
	}
	if a.tabs[1].Path != file || !a.tabs[1].Wrap {
		t.Fatalf("the file came back as it was: %+v", a.tabs[1])
	}
	if a.cwd != dir {
		t.Fatalf("the window is in %s", a.cwd)
	}
}

func TestGroupsPinAndRemove(t *testing.T) {
	a := New()
	a.pinned = map[string]bool{}
	a.removed = map[string]bool{}
	a.pinnedProjects = nil
	a.sessions = map[string]*Session{}
	a.order = nil
	a.search = ""
	now := time.Now()
	for _, info := range []codex.SessionInfo{
		{ID: "a1", CWD: "/proj/a", Name: "A one", UpdatedAt: now},
		{ID: "b1", CWD: "/proj/b", Name: "B one", UpdatedAt: now.Add(-time.Hour)},
		{ID: "a2", CWD: "/proj/a", Name: "A two", UpdatedAt: now.Add(-2 * time.Hour)},
		{ID: "c1", CWD: "/proj/c", Name: "C one", UpdatedAt: now.Add(-3 * time.Hour)},
	} {
		a.ensureSession(info)
		a.order = append(a.order, info.ID)
	}

	groups := a.groups()
	if len(groups) != 3 || groups[0].path != "/proj/a" || groups[0].name != "a" {
		t.Fatalf("projects by recency: %+v", groups)
	}

	// A pinned conversation rises to the top of its project.
	a.pinned["a2"] = true
	if g := a.groups(); g[0].items[0] != "a2" || g[0].items[1] != "a1" {
		t.Fatalf("pinned thread first: %+v", g[0].items)
	}

	// A pinned project rises above the others, count intact.
	a.pinnedProjects = []string{"/proj/c"}
	g := a.groups()
	if g[0].path != "/proj/c" || len(g[0].items) != 1 || g[1].path != "/proj/a" {
		t.Fatalf("pinned project first: %+v", g)
	}

	// Removing a project takes only its group out.
	a.removed["/proj/c"] = true
	if g := a.groups(); len(g) != 2 {
		t.Fatalf("a removed project is out: %+v", g)
	}
}

func TestRecentThreadsAreNewestFirst(t *testing.T) {
	a := New()
	a.sessions = map[string]*Session{}
	a.order = nil
	now := time.Now()
	for _, info := range []codex.SessionInfo{
		{ID: "old", CWD: "/proj/a", Name: "Old", UpdatedAt: now.Add(-48 * time.Hour)},
		{ID: "new", CWD: "/proj/b", Name: "New", UpdatedAt: now},
		{ID: "mid", CWD: "/proj/a", Name: "Mid", UpdatedAt: now.Add(-2 * time.Hour)},
	} {
		a.ensureSession(info)
		a.order = append(a.order, info.ID)
	}
	a.archived = []codex.SessionInfo{
		{ID: "gone", CWD: "/proj/a", Name: "Gone", Archived: true, UpdatedAt: now.Add(-time.Hour)},
	}
	a.recentArchived = false

	got := a.recentThreads(10)
	if len(got) != 3 || got[0].ID != "new" || got[1].ID != "mid" || got[2].ID != "old" {
		t.Fatalf("recent: %+v", got)
	}
	// The archive joins in only when asked for.
	a.recentArchived = true
	if got := a.recentThreads(10); len(got) != 4 || got[1].ID != "gone" {
		t.Fatalf("recent with archive: %+v", got)
	}
	if got := a.recentThreads(2); len(got) != 2 {
		t.Fatalf("limit: %+v", got)
	}
	// Zero means no cut, so the row can count what it does not show.
	if got := a.recentThreads(0); len(got) != 4 {
		t.Fatalf("no limit: %+v", got)
	}
}

func TestForgetThread(t *testing.T) {
	a := New()
	a.sessions = map[string]*Session{}
	s := a.ensureSession(codex.SessionInfo{ID: "t1", CWD: "/proj/a", Name: "One"})
	a.order = []string{"t1"}
	a.pinned = map[string]bool{"t1": true}
	a.tabs = []Tab{{Kind: TabThread, S: s}}
	a.tabIndex = 0
	a.current = s

	a.forgetThread("t1")
	if len(a.sessions) != 0 || len(a.order) != 0 || len(a.tabs) != 0 {
		t.Fatalf("forgotten: %+v %+v %+v", a.sessions, a.order, a.tabs)
	}
	if a.pinned["t1"] || a.current != nil || a.page != PageHome {
		t.Fatalf("pinned/current/page: %v %v %v", a.pinned["t1"], a.current, a.page)
	}
}

func TestDividerWidthsClamp(t *testing.T) {
	if got := clampf(100, 190, 420); got != 190 {
		t.Fatalf("low: %v", got)
	}
	if got := clampf(900, 190, 420); got != 420 {
		t.Fatalf("high: %v", got)
	}
	if got := clampf(300, 190, 420); got != 300 {
		t.Fatalf("inside: %v", got)
	}
}

// waitState waits for the writer to put something the test expects on disk.
func waitState(t *testing.T, want func(state) bool) state {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st := loadState(); want(st) {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	st := loadState()
	t.Fatalf("state never settled: %+v", st)
	return st
}

func TestStateRoundTrip(t *testing.T) {
	t.Setenv("MYCODEX_STATE", filepath.Join(t.TempDir(), "state.json"))
	a := New()
	a.projectTabs = map[string]projectTabs{}
	a.pinned = map[string]bool{}
	a.removed = map[string]bool{}
	dir := t.TempDir()
	s := &Session{Info: codex.SessionInfo{ID: "t1", CWD: dir, Name: "One"}}
	a.sessions = map[string]*Session{"t1": s}
	a.cwd = dir
	a.tabs = []Tab{{Kind: TabThread, S: s}}
	a.tabIndex = 0
	a.current = s
	a.sideW = 300
	a.pinned["t1"] = true
	a.pinProject(dir)
	a.saveState()

	st := waitState(t, func(st state) bool { return st.SidebarWidth == 300 })
	got, ok := st.Projects[dir]
	if !ok || len(got.Tabs) != 1 || got.Tabs[0].ID != "t1" || got.Index != 0 {
		t.Fatalf("the strip on disk: %+v", got)
	}
	if st.LastThread != "t1" || st.Workspace != dir {
		t.Fatalf("thread and workspace: %q %q", st.LastThread, st.Workspace)
	}
	if len(st.PinnedThreads) != 1 || len(st.PinnedProjects) != 1 {
		t.Fatalf("pins: %+v %+v", st.PinnedThreads, st.PinnedProjects)
	}
	// The file is replaced whole, never left half written.
	if raw, err := os.ReadFile(os.Getenv("MYCODEX_STATE")); err != nil || len(raw) == 0 {
		t.Fatalf("read the state: %v", err)
	}
}

// A project entered for the first time must not inherit the strip of the
// one the window walked in with.
func TestSwitchProjectSavesItsOwnStrip(t *testing.T) {
	t.Setenv("MYCODEX_STATE", filepath.Join(t.TempDir(), "state.json"))
	a := New()
	a.projectTabs = map[string]projectTabs{}
	a.pinned = map[string]bool{}
	a.removed = map[string]bool{}
	home := t.TempDir()
	away := t.TempDir()
	file := filepath.Join(home, "x.go")
	if err := os.WriteFile(file, []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Session{Info: codex.SessionInfo{ID: "a1", CWD: home}}
	a.sessions = map[string]*Session{"a1": s}
	a.cwd = home
	a.tabs = []Tab{{Kind: TabThread, S: s}, {Kind: TabFile, Path: file, Wrap: true}}
	a.tabIndex = 0
	a.removed[away] = true

	a.openProject(away)
	if a.removed[away] {
		t.Fatal("entering a project puts it back in the sidebar")
	}
	st := waitState(t, func(st state) bool { return st.Workspace == away })
	if got := st.Projects[away]; len(got.Tabs) != 0 || got.Index != -1 {
		t.Fatalf("an empty project took the old strip: %+v", got)
	}
	if got := st.Projects[home]; len(got.Tabs) != 2 || got.Index != 0 {
		t.Fatalf("the project left behind: %+v", got)
	}
}

func TestForgetNeverLoadedThreadKeepsThePage(t *testing.T) {
	a := New()
	a.sessions = map[string]*Session{}
	a.order = nil
	a.pinned = map[string]bool{}
	a.archived = []codex.SessionInfo{{ID: "gone", CWD: "/proj/a", Archived: true}}
	a.tabs = []Tab{{Kind: TabFile, Path: "/tmp/x.go", Wrap: true}}
	a.tabIndex = 0
	a.current = nil
	a.page = PageChat

	a.forgetThread("gone")
	if a.tabIndex != 0 || a.page != PageChat {
		t.Fatalf("deleting another thread must not leave the page: index=%d page=%v", a.tabIndex, a.page)
	}
	if len(a.archived) != 0 {
		t.Fatalf("the archive keeps it: %+v", a.archived)
	}
}

// A launch must open the window the way it was closed: the tool beside
// the rail, the drawer under the conversation, and the folders the tree
// had unfolded — and only those of the project it belongs to.
func TestWindowFurnitureSurvivesALaunch(t *testing.T) {
	t.Setenv("MYCODEX_STATE", filepath.Join(t.TempDir(), "state.json"))
	root := t.TempDir()
	sub := filepath.Join(root, "internal")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "elsewhere")

	a := New()
	a.projectTabs = map[string]projectTabs{}
	a.pinned = map[string]bool{}
	a.removed = map[string]bool{}
	a.cwd = root
	a.panel = PanelGit
	a.lastPanel = PanelGit
	a.termOpen = true
	a.termHeight = 340
	a.showHidden = false
	a.treeOpen = false
	a.gitHistoryOpen = false
	a.expanded[sub] = true
	a.expanded[other] = true
	a.saveState()

	st := waitState(t, func(st state) bool { return st.Panel == "git" && st.TermHeight == 340 })
	if st.LastPanel != "git" || !st.TermOpen || st.ShowHidden || st.TreeOpen || st.GitHistoryOpen {
		t.Fatalf("the furniture on disk: %+v", st)
	}
	got := st.Projects[projectKey(root)]
	if len(got.Expanded) != 1 || got.Expanded[0] != sub {
		t.Fatalf("one project keeps its own unfolded folders: %+v", got.Expanded)
	}

	b := New()
	if b.panel != PanelGit || b.lastPanel != PanelGit {
		t.Fatalf("panel: %v %v", b.panel, b.lastPanel)
	}
	if !b.termOpen || b.termHeight != 340 {
		t.Fatalf("drawer: %v %v", b.termOpen, b.termHeight)
	}
	if b.showHidden || b.treeOpen || b.gitHistoryOpen {
		t.Fatalf("tree: %v %v %v", b.showHidden, b.treeOpen, b.gitHistoryOpen)
	}
	b.restoreTabs(projectKey(root))
	if !b.expanded[sub] {
		t.Fatalf("the unfolded folder came back: %+v", b.expanded)
	}
	if b.expanded[other] {
		t.Fatalf("another project's folder leaked in: %+v", b.expanded)
	}
}

// A name the file does not carry must not open a panel by accident.
func TestUnknownPanelIsNoPanel(t *testing.T) {
	if p := panelFrom("git"); p != PanelGit {
		t.Fatalf("git: %v", p)
	}
	if p := panelFrom(""); p != PanelNone {
		t.Fatalf("empty: %v", p)
	}
	if p := panelFrom("bogus"); p != PanelNone {
		t.Fatalf("bogus: %v", p)
	}
	if got := panelName(PanelNone); got != "none" {
		t.Fatalf("name of none: %q", got)
	}
}

// Quitting writes the newest snapshot even when the window's own save is
// still in flight.
func TestFlushWritesTheNewestSnapshot(t *testing.T) {
	t.Setenv("MYCODEX_STATE", filepath.Join(t.TempDir(), "state.json"))
	a := New()
	a.projectTabs = map[string]projectTabs{}
	a.pinned = map[string]bool{}
	a.removed = map[string]bool{}
	a.cwd = t.TempDir()
	a.sideW = 312
	a.panelW = 404
	a.saveState()
	flushState()

	st := loadState()
	if st.SidebarWidth != 312 || st.PanelWidth != 404 {
		t.Fatalf("the file the quit left: %+v", st)
	}
}

// Folders unfolded in one project are not unfolded in the next: the tree
// is part of what a project remembers, not of the window.
func TestEachProjectKeepsItsOwnTree(t *testing.T) {
	a := New()
	a.projectTabs = map[string]projectTabs{}
	a.pinned = map[string]bool{}
	a.removed = map[string]bool{}
	home, away := t.TempDir(), t.TempDir()
	homeSub := filepath.Join(home, "internal")
	awaySub := filepath.Join(away, "src")
	for _, dir := range []string{homeSub, awaySub} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	a.cwd = home
	a.treeRoot = home
	a.expanded[homeSub] = true

	a.openProject(away)
	if a.expanded[homeSub] {
		t.Fatalf("the old project's folder came along: %+v", a.expanded)
	}
	a.expanded[awaySub] = true

	a.openProject(home)
	if !a.expanded[homeSub] || a.expanded[awaySub] {
		t.Fatalf("coming back: %+v", a.expanded)
	}
}

// TestSearchMatchesCaseFoldsWithoutLowercasing checks the sidebar's search
// against the letters it is meant to match, including the ones Unicode folds
// in both directions.
func TestSearchMatchesCaseFoldsWithoutLowercasing(t *testing.T) {
	for _, tc := range []struct {
		name, query string
		want        bool
	}{
		{"修复 OpenWrt 存储", "openwrt", true},
		{"修复 OpenWrt 存储", "OPENWRT", true},
		{"统一错误弹窗", "错误", true},
		{"Fix the parser", "the", true},
		{"Fix the parser", "", true},
		{"Fix the parser", "nomatch", false},
		{"Ångström", "ång", true},
		{"Ärger", "ä", true},
		{"İstanbul", "i", false}, // İ folds to itself in Unicode's simple fold
	} {
		info := codex.SessionInfo{Name: tc.name}
		if got := matchSession(info, tc.query); got != tc.want {
			t.Errorf("matchSession(%q, %q) = %v", tc.name, tc.query, got)
		}
	}
}

// TestChatGroupsReusesItsBuffers guards the frame path: the transcript's rows
// are built into the session's own slices, not made anew every frame.
func TestChatGroupsReusesItsBuffers(t *testing.T) {
	a := New()
	s := a.ensureSession(codex.SessionInfo{ID: "thr", CWD: "/proj/a"})
	a.upsert(s, &codex.Item{ID: "u1", TurnID: "t1", Kind: codex.KindUserMessage, Text: "hi", Complete: true})
	a.upsert(s, &codex.Item{ID: "a1", TurnID: "t1", Kind: codex.KindAgentMessage, Text: "there", Complete: true, Phase: "final_answer"})
	s.finishedTurns = map[string]finishedTurn{"t1": {status: "completed"}}
	first := chatGroups(s)
	if len(first) == 0 {
		t.Fatal("no rows")
	}
	at := &first[0]
	again := chatGroups(s)
	if len(again) == 0 || &again[0] != at {
		t.Fatal("the rows were built into a new slice")
	}
}
