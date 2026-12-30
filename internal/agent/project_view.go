package agent

import (
	"maps"
	"slices"

	"my-codex/internal/codex"
	"my-codex/internal/workspace"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// projectViewState is the user's work in a project, including unfinished input.
type projectViewState struct {
	SelectedThread                           string
	SidebarSearch                            string
	SidebarSearching                         bool
	Draft                                    string
	DraftCode                                []codeRange `json:",omitempty"`
	Attachments                              []Attachment
	References                               []codex.UserPart
	Panel, LastPanel                         string
	PanelWidth, SidebarWidth, TerminalHeight float32
	SidebarOpen, TerminalOpen                bool
	TreeOpen, ShowHidden                     bool
	SelectedPath                             string
	FindQuery, FindReplace                   string
	FindOptions                              workspace.SearchOptions
	FindFiltersOpen, FindReplaceOpen         bool
	FindFolded                               map[string]bool
	CommitDraft                              string
	GitHistoryOpen                           bool
	GitFolded                                map[gitGroup]bool
	TreeScroll, TabScroll, HistoryScroll     scrollPosition
	// FindRow, GitRow are the rows the results and the changes showed at
	// the top: a virtual list keeps no offset to save, and its rows are
	// other rows when the project is back.
	FindRow, GitRow int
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
	branchTips        map[string]workspace.CommitEntry
	history           []string
	historyIndex      int
	treeEdit          *treeEdit
	gitQuick          *gitQuick
	pickerList        *ui.ScrollState
	// findList and gitList keep the place of the results and the changes
	// as the run left them: a List's state is its place among its rows,
	// finer than the row state.json keeps.
	findList, gitList panelList
	pickerOpen        bool
	pickerIndex       int
	dollar            dollarPicker
	hookReview        *hookReview
	hookEditor        hookEditorState
	hookPanelOpen     bool
	extensions        extensionSettings
}

func scrollPositionOf(state *ui.ScrollState) scrollPosition {
	if state == nil {
		return scrollPosition{}
	}
	if x, y, ok := state.Target(); ok {
		return scrollPosition{x, y}
	}
	return scrollPosition{state.X(), state.Y()}
}

func (position scrollPosition) state() *ui.ScrollState {
	st := ui.NewScrollState()
	st.ScrollTo(position.X, position.Y)
	return st
}

// panelList keeps the scroll offset across mounts. The current list exposes
// the top row for serialization, and restores a saved row on its first layout.
type panelList struct {
	scroll  *ui.ScrollState
	current interface {
		Visible() (int, int)
		ScrollTo(int, s.Alignment, ...ui.Animation)
	}
	pending int
}

func trackPanelList[T any](state *panelList, list *ui.ListElement[T, string]) {
	list.TrackScroll(scrollState(&state.scroll))
	state.current = list
	if state.pending > 0 {
		list.ScrollTo(state.pending, s.Start)
		state.pending = 0
	}
	ui.OnCleanup(func() {
		if state.current == list {
			state.pending = firstRow(*state)
			state.current = nil
		}
	})
}

// firstRow is the row a virtual list showed at its top, 0 for one that has
// not laid its rows out yet: what state.json keeps of the place, as a list
// saved for the run keeps it exactly.
func firstRow(list panelList) int {
	if list.current == nil {
		return list.pending
	}
	first, last := list.current.Visible()
	if last < first {
		return 0
	}
	return first
}

// restoreRow puts a virtual list back at the row it showed, for a project
// whose place the run does not have: the request waits for the next
// layout, which clamps it to the rows the list has then.
func restoreRow(list *panelList, row int) {
	if row <= 0 {
		return
	}
	list.pending = row
}

func (a *App) snapshotProjectView() *projectViewState {
	selectedThread := ""
	if a.current != nil {
		selectedThread = a.current.Info.ID
	}
	return &projectViewState{SelectedThread: selectedThread,
		SidebarSearch: a.search, SidebarSearching: a.searching,
		Draft: a.draft, DraftCode: slices.Clone(a.composition.codeFor(a.draft)),
		Attachments: a.draftAttachments(), References: slices.Clone(a.dollars.chosen),
		Panel: panelName(a.panel), LastPanel: panelName(a.lastPanel), PanelWidth: a.panelW, SidebarWidth: a.sideW,
		SidebarOpen: !a.collapsed, TerminalOpen: a.termOpen, TerminalHeight: a.termHeight,
		TreeOpen: a.treeOpen, ShowHidden: a.showHidden, SelectedPath: a.selPath,
		FindQuery: a.findQuery, FindReplace: a.findReplace, FindOptions: a.findOpts,
		FindFiltersOpen: a.findFiltersOpen, FindReplaceOpen: a.findReplaceOpen, FindFolded: maps.Clone(a.findFolded),
		CommitDraft: a.commitDraft, GitHistoryOpen: a.gitHistoryOpen, GitFolded: maps.Clone(a.gitFolded),
		TreeScroll: scrollPositionOf(a.treeScroll),
		TabScroll:  scrollPositionOf(a.tabScroll), HistoryScroll: scrollPositionOf(a.gitHistoryScroll),
		FindRow: firstRow(a.findList), GitRow: firstRow(a.gitList),
	}
}

func (a *App) applyProjectView(view *projectViewState) {
	a.dismissPrediction()
	if view == nil {
		view = &projectViewState{Panel: "none", LastPanel: "explorer", PanelWidth: 306, SidebarWidth: defaultSidebarWidth,
			SidebarOpen: true, TerminalHeight: termDefaultHeight, TreeOpen: true, ShowHidden: true, GitHistoryOpen: false}
	}
	a.draft, a.attachments = view.Draft, slices.Clone(view.Attachments)
	a.composition = composerBuffer{synced: view.Draft, code: slices.Clone(view.DraftCode)}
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
	a.treeScroll = view.TreeScroll.state()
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
		gitLog: a.gitLog, branches: a.branches, branchTips: a.branchTips, remotes: a.remotes, history: a.hist, historyIndex: a.hi,
		treeEdit: edit, gitQuick: a.gitQuick, pickerOpen: a.pickerOpen, pickerIndex: a.pickerIndex, pickerList: a.pickerList,
		findList: panelList{scroll: a.findList.scroll}, gitList: panelList{scroll: a.gitList.scroll},
		dollar: a.dollars, hookReview: a.hookReview, hookEditor: a.hookEditor, hookPanelOpen: a.hookPanelOpen, extensions: a.extensionSettings,
	}
}

func (a *App) prepareProjectView(path string) {
	a.cancelCommitGeneration()
	a.cancelFind()
	a.findBusy = false
	a.gitEpoch++
	a.gitBusy, a.gitPending, a.gitPendingFull = false, false, false
	jobs := a.gitJobsFor(path)
	a.gitBusy = jobs.commit
	a.gitCheckoutBusy, a.gitRemoteBusy = jobs.checkout, jobs.remote
	a.focusCode, a.focusComposer = "", false
	a.taskProjectOpen = false
	a.agentPickerOpen = false
	a.taskProjectQuery = ""
	a.mentionIndex.invalidate()
	a.mentionRoot, a.mentionQuery, a.mentionFiles = "", "", nil
	a.mentionBusy = false
	generation := a.dollars.generation + 1
	a.dollars = dollarPicker{generation: generation, root: path}
	a.applyProjectView(a.projectTabs[projectKey(path)].View)
	a.pickerOpen, a.pickerIndex = false, 0
	a.pickerList = nil
	a.hist, a.hi = nil, -1
	a.git, a.gitWorkdir = workspace.Status{Root: path}, ""
	a.branchTips = nil
	a.gitLog, a.branches, a.remotes = nil, nil, nil
	a.findRes = workspace.Result{}
	// Another project's results are other rows: the lists start afresh
	// rather than keep a place among rows that are no longer there. A
	// project this run has not shown before still has the row its view
	// saved; one it has is given its list back after this.
	a.findList, a.gitList = panelList{}, panelList{}
	if view := a.projectTabs[projectKey(path)].View; view != nil {
		restoreRow(&a.findList, view.FindRow)
		restoreRow(&a.gitList, view.GitRow)
	}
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
	a.refreshWorkspaceFiles()
	a.findRes = saved.findResult
	// The place the panels showed comes back with them: the rows are the
	// same rows, so the list's own state puts them where they were.
	a.findList, a.gitList = saved.findList, saved.gitList
	a.git, a.gitWorkdir = saved.git, saved.gitWorkdir
	a.branchTips = saved.branchTips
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
