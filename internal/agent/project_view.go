package agent

import (
	"maps"
	"slices"

	"my-codex/internal/codex"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo/ui"
)

// projectViewState is the user's work in a project, including unfinished input.
type projectViewState struct {
	SelectedThread                                              string
	SidebarSearch                                               string
	SidebarSearching                                            bool
	Draft                                                       string
	Attachments                                                 []Attachment
	References                                                  []codex.UserPart
	Panel, LastPanel                                            string
	PanelWidth, SidebarWidth, TerminalHeight                    float32
	SidebarOpen, TerminalOpen                                   bool
	TreeOpen, ShowHidden                                        bool
	SelectedPath                                                string
	FindQuery, FindReplace                                      string
	FindOptions                                                 workspace.SearchOptions
	FindFiltersOpen, FindReplaceOpen                            bool
	FindFolded                                                  map[string]bool
	CommitDraft                                                 string
	GitHistoryOpen                                              bool
	GitFolded                                                   map[gitGroup]bool
	TreeScroll, FindScroll, GitScroll, TabScroll, HistoryScroll scrollPosition
}

type scrollPosition struct{ X, Y float32 }

type projectRuntime struct {
	tabs              []Tab
	tabIndex          int
	page              Page
	current           *Session
	lastThread        string
	tree              map[string][]workspace.Entry
	treeErr           map[string]string
	findResult        workspace.Result
	git               workspace.Status
	gitWorkdir        string
	gitLog            []workspace.CommitEntry
	branches, remotes []string
	history           []string
	historyIndex      int
	treeEdit          *treeEdit
	gitQuick          *gitQuick
	pickerList        ui.ListState
	pickerOpen        bool
	pickerIndex       int
	dollar            dollarPicker
	hookReview        *hookReview
	hookEditor        hookEditorState
	hookPanelOpen     bool
	extensions        extensionSettings
}

func scrollPositionOf(state ui.ScrollState) scrollPosition { return scrollPosition{state.X, state.Y} }
func (position scrollPosition) state() ui.ScrollState {
	return ui.ScrollState{X: position.X, Y: position.Y}
}

func (a *App) snapshotProjectView() *projectViewState {
	selectedThread := ""
	if a.current != nil {
		selectedThread = a.current.Info.ID
	}
	return &projectViewState{SelectedThread: selectedThread,
		SidebarSearch: a.search, SidebarSearching: a.searching,
		Draft: a.draft, Attachments: a.draftAttachments(), References: slices.Clone(a.dollars.chosen),
		Panel: panelName(a.panel), LastPanel: panelName(a.lastPanel), PanelWidth: a.panelW, SidebarWidth: a.sideW,
		SidebarOpen: !a.collapsed, TerminalOpen: a.termOpen, TerminalHeight: a.termHeight,
		TreeOpen: a.treeOpen, ShowHidden: a.showHidden, SelectedPath: a.selPath,
		FindQuery: a.findQuery, FindReplace: a.findReplace, FindOptions: a.findOpts,
		FindFiltersOpen: a.findFiltersOpen, FindReplaceOpen: a.findReplaceOpen, FindFolded: maps.Clone(a.findFolded),
		CommitDraft: a.commitDraft, GitHistoryOpen: a.gitHistoryOpen, GitFolded: maps.Clone(a.gitFolded),
		TreeScroll: scrollPositionOf(a.treeScroll), FindScroll: scrollPositionOf(a.findScroll),
		GitScroll: scrollPositionOf(a.gitScroll), TabScroll: scrollPositionOf(a.tabScroll), HistoryScroll: scrollPositionOf(a.gitHistoryScroll),
	}
}

func (a *App) applyProjectView(view *projectViewState) {
	a.composition = composerBuffer{}
	if view == nil {
		view = &projectViewState{Panel: "none", LastPanel: "explorer", PanelWidth: 306, SidebarWidth: defaultSidebarWidth,
			SidebarOpen: true, TerminalHeight: termDefaultHeight, TreeOpen: true, ShowHidden: true, GitHistoryOpen: false}
	}
	a.draft, a.attachments = view.Draft, slices.Clone(view.Attachments)
	a.search, a.searching = view.SidebarSearch, view.SidebarSearching
	a.panel, a.lastPanel = panelFrom(view.Panel), panelFrom(view.LastPanel)
	a.panelW, a.sideW, a.termHeight = view.PanelWidth, view.SidebarWidth, view.TerminalHeight
	a.collapsed, a.termOpen = !view.SidebarOpen, view.TerminalOpen
	a.treeOpen, a.showHidden, a.selPath = view.TreeOpen, view.ShowHidden, view.SelectedPath
	a.findQuery, a.findReplace, a.findOpts = view.FindQuery, view.FindReplace, view.FindOptions
	a.findFiltersOpen, a.findReplaceOpen = view.FindFiltersOpen, view.FindReplaceOpen
	a.findFolded = maps.Clone(view.FindFolded)
	if a.findFolded == nil {
		a.findFolded = make(map[string]bool)
	}
	a.commitDraft, a.gitHistoryOpen, a.gitFolded = view.CommitDraft, view.GitHistoryOpen, maps.Clone(view.GitFolded)
	a.treeScroll, a.findScroll, a.gitScroll = view.TreeScroll.state(), view.FindScroll.state(), view.GitScroll.state()
	a.tabScroll = view.TabScroll.state()
	a.gitHistoryScroll = view.HistoryScroll.state()
	a.dollars.chosen = slices.Clone(view.References)
}

func (a *App) stashProjectRuntime() {
	if a.projectRuntime == nil {
		a.projectRuntime = make(map[string]projectRuntime)
	}
	edit := a.treeEdit
	if edit != nil && edit.kind == "rename" {
		edit = nil
	}
	a.projectRuntime[projectKey(a.cwd)] = projectRuntime{
		tabs: slices.Clone(a.tabs), tabIndex: a.tabIndex, page: a.page, current: a.current, lastThread: a.lastThread,
		tree: a.tree, treeErr: a.treeErr, findResult: a.findRes, git: a.git, gitWorkdir: a.gitWorkdir,
		gitLog: a.gitLog, branches: a.branches, remotes: a.remotes, history: a.hist, historyIndex: a.hi,
		treeEdit: edit, gitQuick: a.gitQuick, pickerOpen: a.pickerOpen, pickerIndex: a.pickerIndex, pickerList: a.pickerList,
		dollar: a.dollars, hookReview: a.hookReview, hookEditor: a.hookEditor, hookPanelOpen: a.hookPanelOpen, extensions: a.extensionSettings,
	}
}

func (a *App) prepareProjectView(path string) {
	a.findSeq++
	a.findBusy = false
	a.gitEpoch++
	a.gitBusy, a.gitPending, a.gitPendingFull = false, false, false
	jobs := a.gitJobsFor(path)
	a.gitBusy = jobs.commit
	a.gitCheckoutBusy, a.gitRemoteBusy = jobs.checkout, jobs.remote
	a.focusCode, a.focusComposer = "", false
	a.taskProjectOpen = false
	a.taskProjectQuery = ""
	a.mentionIndex.invalidate()
	a.mentionRoot, a.mentionQuery, a.mentionFiles = "", "", nil
	a.mentionBusy = false
	generation := a.dollars.generation + 1
	a.dollars = dollarPicker{generation: generation, root: path}
	a.applyProjectView(a.projectTabs[projectKey(path)].View)
	a.pickerOpen, a.pickerIndex = false, 0
	a.pickerList = ui.ListState{}
	a.hist, a.hi = nil, -1
	a.git, a.gitWorkdir = workspace.Status{Root: path}, ""
	a.gitLog, a.branches, a.remotes = nil, nil, nil
	a.findRes = workspace.Result{}
	a.treeEdit, a.gitQuick = nil, nil
	a.gitQuickOpen = false
	a.hookReview, a.hookEditor, a.hookPanelOpen = nil, hookEditorState{}, false
	a.extensionSettings = extensionSettings{root: path}
}

func (a *App) restoreProjectRuntime(path string, activate bool) {
	saved, ok := a.projectRuntime[projectKey(path)]
	if !ok {
		return
	}
	a.tabs = slices.Clone(saved.tabs)
	if activate {
		a.tabIndex, a.page, a.current, a.lastThread = saved.tabIndex, saved.page, saved.current, saved.lastThread
		if a.current != nil {
			a.lastThread = a.current.Info.ID
		}
	}
	a.tree, a.treeErr = saved.tree, saved.treeErr
	a.findRes = saved.findResult
	a.git, a.gitWorkdir = saved.git, saved.gitWorkdir
	a.gitLog, a.branches, a.remotes = saved.gitLog, saved.branches, saved.remotes
	a.hist, a.hi = saved.history, saved.historyIndex
	a.treeEdit, a.gitQuick = saved.treeEdit, saved.gitQuick
	a.gitQuickOpen = saved.gitQuick != nil
	a.pickerOpen, a.pickerIndex = saved.pickerOpen, saved.pickerIndex
	a.pickerList = saved.pickerList
	generation := a.dollars.generation
	a.dollars = saved.dollar
	a.dollars.generation = generation
	if a.dollars.loading > 0 {
		a.dollars.loading = 0
		a.dollars.failed = true
	}
	a.hookReview, a.hookEditor, a.hookPanelOpen = saved.hookReview, saved.hookEditor, saved.hookPanelOpen
	a.hookEditor.busy = false
	a.extensionSettings = saved.extensions
	a.extensionSettings.busy = false
	a.markChanges()
	if activate {
		if tab := a.activeTab(); tab != nil && tab.Loading {
			a.activateTab(a.tabIndex)
		}
	}
}

type projectGitJobs struct{ commit, checkout, remote bool }

func (a *App) gitJobsFor(root string) *projectGitJobs {
	if a.projectGitJobs == nil {
		a.projectGitJobs = make(map[string]*projectGitJobs)
	}
	key := projectKey(root)
	if a.projectGitJobs[key] == nil {
		a.projectGitJobs[key] = &projectGitJobs{}
	}
	return a.projectGitJobs[key]
}

func (a *App) finishProjectCommit(root, message string) {
	if root == a.workdir() {
		if a.commitDraft == message {
			a.commitDraft = ""
		}
		return
	}
	key := projectKey(root)
	saved := a.projectTabs[key]
	if saved.View != nil && saved.View.CommitDraft == message {
		view := *saved.View
		view.CommitDraft = ""
		saved.View = &view
		a.projectTabs[key] = saved
	}
}

// A file tab keeps the project's last selected conversation highlighted.
func (a *App) restoreProjectSelection(path string) {
	tab := a.activeTab()
	view := a.projectTabs[projectKey(path)].View
	if tab == nil || tab.Kind == TabThread || view == nil || view.SelectedThread == "" {
		return
	}
	if session := a.sessions[view.SelectedThread]; session != nil {
		a.current = session
		a.lastThread = session.Info.ID
	}
}
