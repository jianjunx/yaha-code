package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"my-codex/internal/codex"
	"my-codex/internal/workspace"
)

func TestNewProjectUsesSafePermissionsAfterRestart(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Setenv("MYCODEX_CWD", "")
	rootA, rootB := t.TempDir(), t.TempDir()
	t.Cleanup(flushState)
	a := New()
	a.cwd = rootA
	a.sandbox, a.approvalPolicy = "danger-full-access", "never"
	a.saveState()
	flushState()
	restarted := New()
	if restarted.sandbox != "danger-full-access" || restarted.approvalPolicy != "never" {
		t.Fatal("the original project's choices were not restored")
	}
	restarted.changeProject(rootB, nil)
	opts := restarted.turnOptions(nil)
	if opts.Sandbox != "workspace-write" || opts.Approval != "on-request" || opts.Reviewer != "auto_review" {
		t.Fatalf("unexpected new project permissions: %+v", opts)
	}
}

func TestProjectReviewerDefaults(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct{ sandbox, saved, want string }{
		{"workspace-write", "", "auto_review"},
		{"workspace-write", "user", "user"},
		{"read-only", "", ""},
	} {
		opts := &projectOptions{Approval: "on-request", Sandbox: tc.sandbox, Reviewer: tc.saved}
		a := &App{projectTabs: map[string]projectTabs{projectKey(root): {Options: opts}}}
		a.restoreProjectOptions(root)
		if a.approvalReviewer != tc.want {
			t.Fatalf("%+v: got reviewer %q, want %q", tc, a.approvalReviewer, tc.want)
		}
	}
}

func TestStateKeepsDraftsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("YAHA_CODE_STATE", path)
	legacy := []byte(`{"workspace":"/example","projects":{"/example":{"view":{"Draft":"unsent draft"}}}}`)
	if err := os.WriteFile(path, legacy, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	checkMode := func() {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("state file permissions = %o, want 600", mode)
		}
	}
	st := loadState()
	checkMode()
	writeState(&st, path)
	checkMode()
	if view := loadState().Projects["/example"].View; view == nil || view.Draft != "unsent draft" {
		t.Fatalf("state replacement lost the draft: %+v", view)
	}
}

func TestProjectsRestoreDraftAndPanelState(t *testing.T) {
	t.Setenv("MYCODEX_STATE", filepath.Join(t.TempDir(), "state.json"))
	rootA, rootB := t.TempDir(), t.TempDir()
	t.Cleanup(flushState)
	a := New()
	a.cwd = rootA
	a.projectTabs = make(map[string]projectTabs)
	a.treeRoot = rootA
	a.draft = "Draft A"
	a.attachments = []Attachment{{Path: filepath.Join(rootA, "notes.txt"), Name: "notes.txt"}}
	a.panel, a.lastPanel = PanelSearch, PanelGit
	a.panelW, a.termHeight = 340, 310
	a.findQuery, a.findReplace = "find A", "replace A"
	a.findOpts = workspace.SearchOptions{Regex: true, Include: "*.go"}
	a.findFiltersOpen, a.findReplaceOpen = true, true
	a.findFolded = map[string]bool{"main.go": true}
	a.findRes = workspace.Result{Query: "find A", Files: 3}
	a.commitDraft = "Commit A"
	a.gitHistoryOpen = false
	a.gitFolded = map[gitGroup]bool{gitUntracked: true}
	a.selPath = filepath.Join(rootA, "selected.go")
	a.treeOpen, a.showHidden = false, false
	a.treeScroll = scrollPosition{Y: 81}.state()
	a.pickerOpen, a.pickerIndex = true, 2
	a.dollars = dollarPicker{root: rootA, chosen: []codex.UserPart{{Type: "skill", Name: "review", Path: filepath.Join(rootA, "SKILL.md")}}}
	a.git = workspace.Status{Root: rootA}
	a.changeProject(rootB, nil)
	if a.draft != "" || len(a.attachments) != 0 || a.findQuery != "" || a.commitDraft != "" || a.panel != PanelNone || a.git.Root != rootB {
		t.Fatalf("project B inherited project A's input or panels: draft=%q search=%q commit=%q panel=%v git=%s", a.draft, a.findQuery, a.commitDraft, a.panel, a.git.Root)
	}
	a.draft, a.commitDraft, a.findQuery = "Draft B", "Commit B", "find B"
	a.panel = PanelGit
	a.changeProject(rootA, nil)
	if a.draft != "Draft A" || a.commitDraft != "Commit A" || a.findQuery != "find A" || a.findReplace != "replace A" || len(a.attachments) != 1 {
		t.Fatal("project A lost its unfinished input")
	}
	if a.panel != PanelSearch || a.lastPanel != PanelGit || a.panelW != 340 || a.termHeight != 310 {
		t.Fatal("project A lost its layout")
	}
	if a.treeOpen || a.showHidden || a.selPath != filepath.Join(rootA, "selected.go") || scrollPositionOf(a.treeScroll).Y != 81 {
		t.Fatal("explorer or scrolling state was not restored")
	}
	if !a.findOpts.Regex || !a.findFiltersOpen || !a.findReplaceOpen || !a.findFolded["main.go"] || !a.gitFolded[gitUntracked] || a.gitHistoryOpen {
		t.Fatal("project control states leaked")
	}
	if a.findRes.Query != "find A" || a.findRes.Files != 3 || !a.pickerOpen || a.pickerIndex != 2 || len(a.dollars.chosen) != 1 {
		t.Fatal("project runtime state was not restored")
	}
	a.changeProject(rootB, nil)
	if a.draft != "Draft B" || a.commitDraft != "Commit B" || a.findQuery != "find B" || a.panel != PanelGit {
		t.Fatal("project B lost its own edits")
	}
	a.saveState()
	flushState()
	restarted := New()
	if restarted.cwd != rootB || restarted.draft != "Draft B" || restarted.commitDraft != "Commit B" || restarted.panel != PanelGit {
		t.Fatal("project input and controls did not survive restart")
	}
	restarted.changeProject(rootA, nil)
	if restarted.draft != "Draft A" || restarted.findQuery != "find A" || len(restarted.attachments) != 1 {
		t.Fatal("inactive project input did not survive restart")
	}
}

func TestMoreRowAlignsWithConversationText(t *testing.T) {
	a := New()
	s := a.ensureSession(codex.SessionInfo{ID: "example", Name: "Conversation text"})
	s.Info.CWD = t.TempDir()
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			a.sessionRow("example", 20)
			a.groupMoreRow(s.Info.CWD, 4, false, a.saveState)
		})
	}, 300, 100)
	conversation, ok := tt.Find("Conversation text")
	if !ok {
		t.Fatal("conversation missing")
	}
	more, ok := tt.Find("更多 4 个")
	if !ok {
		t.Fatal("more label missing")
	}
	if more.X < conversation.X+20 || more.X-conversation.X > 40 {
		t.Fatalf("more row is not left aligned: conversation=%+v more=%+v", conversation, more)
	}
}

func TestSessionMenuStaysOpenWhenPointerLeavesRow(t *testing.T) {
	a := New()
	s := a.ensureSession(codex.SessionInfo{ID: "example", Name: "Conversation text"})
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { a.sessionRow(s.Info.ID, 20) })
	}, 300, 300)
	row, ok := tt.Find("Conversation text")
	if !ok {
		t.Fatal("conversation missing")
	}
	tt.MoveTo(ui.Point{X: row.X + 2, Y: row.Y + row.H/2})
	if err := tt.Click("任务操作"); err != nil {
		t.Fatal(err)
	}
	rename, ok := tt.Find("重命名")
	if !ok {
		t.Fatal("menu did not open")
	}
	tt.MoveTo(ui.Point{X: rename.X + rename.W/2, Y: rename.Y + rename.H/2})
	tt.Frame()
	if err := tt.Click("重命名"); err != nil {
		t.Fatal(err)
	}
	if a.renaming != s.Info.ID || tt.HasText("重命名") {
		t.Fatal("selecting the menu item did not close the menu and start renaming")
	}
}

func TestProjectCommitCompletionOnlyClearsItsOwnDraft(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	other := t.TempDir()
	a.commitDraft = "current draft"
	a.projectTabs = map[string]projectTabs{other: {View: &projectViewState{CommitDraft: "old draft"}}}
	a.finishProjectCommit(other, "old draft")
	if a.commitDraft != "current draft" || a.projectTabs[other].View.CommitDraft != "" {
		t.Fatal("background commit changed another project's draft")
	}
}

// Ensure draft state contains paths rather than native image handles.
func TestProjectViewPersistsAttachmentPath(t *testing.T) {
	t.Setenv("MYCODEX_STATE", filepath.Join(t.TempDir(), "state.json"))
	a := New()
	a.cwd = t.TempDir()
	file := filepath.Join(a.cwd, "attachment.txt")
	if err := os.WriteFile(file, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	a.attachments = []Attachment{{Path: file, Name: "attachment.txt"}}
	a.saveState()
	flushState()
	view := loadState().Projects[projectKey(a.cwd)].View
	if view == nil || len(view.Attachments) != 1 || view.Attachments[0].Path != file {
		t.Fatal("attachment path was not saved")
	}
}

// TestPanelRowsSurviveAProjectSwitch keeps the place a virtual list showed
// when its project comes back: the row is saved with the project's view,
// as the results and the changes come back with its runtime.
func TestPanelRowsSurviveAProjectSwitch(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Setenv("MYCODEX_CWD", "")
	rootA, rootB := t.TempDir(), t.TempDir()
	t.Cleanup(flushState)
	a := New()
	a.cwd, a.conn, a.page = rootA, ConnReady, PageChat
	a.themeMode = "light"
	a.panel = PanelSearch
	a.findRes = workspace.Result{Query: "Panel", Files: 6, Hits: make([]workspace.Hit, 0, 60)}
	for i := range 60 {
		a.findRes.Hits = append(a.findRes.Hits, workspace.Hit{
			Path: fmt.Sprintf("internal/agent/file%02d.go", i/10), Line: i + 1,
			Text: "\ta.railView(c, kit.GitBranch, \"源代码管理\", PanelGit)",
		})
	}
	tt := ui.NewTester(func() { a.view() }, 1180, 820)
	tt.SetScale(2)
	tt.Frame()
	if got := firstRow(a.findList); got != 0 {
		t.Fatalf("a fresh list showed row %d", got)
	}
	a.findList.current.ScrollTo(30, style.Start)
	tt.Frame()
	shown := firstRow(a.findList)
	if shown == 0 {
		t.Fatal("the list did not scroll")
	}
	if view := a.snapshotProjectView(); view.FindRow != shown {
		t.Fatalf("the view kept row %d, want %d", view.FindRow, shown)
	}
	a.changeProject(rootB, nil)
	a.changeProject(rootA, nil)
	a.refresh()
	tt.Frame()
	if got := firstRow(a.findList); got != shown {
		t.Fatalf("the list came back at row %d, want %d", got, shown)
	}
}

// TestSavedPanelRowComesBackOnStart covers a project the run has not shown
// yet: with no list of its own to put back, the row state.json kept is
// scrolled to, as near as a row can be.
func TestSavedPanelRowComesBackOnStart(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Setenv("MYCODEX_CWD", "")
	root := t.TempDir()
	t.Cleanup(flushState)
	a := New()
	a.cwd, a.conn, a.page = root, ConnReady, PageChat
	a.themeMode = "light"
	a.projectTabs[projectKey(root)] = projectTabs{View: &projectViewState{
		Panel: "search", LastPanel: "explorer", PanelWidth: 306, SidebarWidth: 244,
		SidebarOpen: true, TerminalHeight: 250, TreeOpen: true, ShowHidden: true, FindRow: 20,
	}}
	a.prepareProjectView(root)
	if a.panel != PanelSearch {
		t.Fatalf("the view's panel = %v", a.panel)
	}
	// prepareProjectView drops the results with the project; the search
	// this project saved runs again and brings rows back below.
	a.findRes = workspace.Result{Query: "Panel", Files: 6, Hits: make([]workspace.Hit, 0, 60)}
	for i := range 60 {
		a.findRes.Hits = append(a.findRes.Hits, workspace.Hit{
			Path: fmt.Sprintf("internal/agent/file%02d.go", i/10), Line: i + 1,
			Text: "\ta.railView(c, kit.GitBranch, \"源代码管理\", PanelGit)",
		})
	}
	tt := ui.NewTester(func() { a.view() }, 1180, 820)
	tt.SetScale(2)
	tt.Frame()
	if got := firstRow(a.findList); got < 18 || got > 21 {
		t.Fatalf("the list came back at row %d, want near 20", got)
	}
}

func TestReplaceFieldKeepsCaretAcrossSearchUpdates(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	a := New()
	a.themeMode = "light"
	a.panel = PanelSearch
	a.findReplaceOpen = true
	a.findFocus = true
	tt := ui.NewTester(a.view, 1180, 820)
	tt.Type("ac")
	tt.Key(0, ui.KeyLeft)
	a.refresh()
	tt.Frame()
	tt.Type("b")
	if a.findReplace != "abc" || a.findQuery != "" {
		t.Fatalf("replacement focus or caret lost: replace=%q query=%q", a.findReplace, a.findQuery)
	}
}
