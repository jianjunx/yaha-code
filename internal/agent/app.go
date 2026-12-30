package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// Page is what the main pane shows.
type Page int

const (
	PageHome Page = iota
	PageChat
)

// Conn is the app-server connection state.
type Conn int

const (
	ConnConnecting Conn = iota
	ConnReady
	ConnFailed
)

// Session is one Codex thread, open in the window.
type Session struct {
	Info          codex.SessionInfo
	sessionModels []codex.Model
	sessionChoice engineChoice
	Items         []*codex.Item
	index         map[string]*codex.Item
	Active        bool
	TurnID        string
	Usage         codex.TokenUsage
	Plan          []codex.TurnPlanStep
	planOpen      bool
	Err           string
	Loading       bool
	WriterBusy    bool

	finishedTurns map[string]finishedTurn
	answeredForms map[string]bool

	started  time.Time
	thinking map[string]bool
	output   map[string]bool
	list     chatList
	chatDock ui.Element
	// groups and visible are the transcript's rows and the items behind
	// them, kept from frame to frame: chatGroups rebuilds them in place, so
	// a frame of a long conversation does not allocate them anew.
	groups  []chatGroup
	visible []*codex.Item
	md      markdown.Options
	// mdDark is the mode md was built for; a switch rebuilds the theme.
	mdDark bool
}

// Attachment is a picture or file the next message carries.
type Attachment struct {
	Path    string
	Name    string
	Image   bool
	Inline  bool       `json:"inline,omitempty"`
	Preview *ui.Bitmap `json:"-"`
}

// Approval is a server request waiting for the user.
type Approval struct {
	ReqID         int64
	Kind          string // command | fileChange | permissions | userInput
	Title         string
	Detail        string
	Reason        string
	CWD           string
	Decisions     []string // what the server accepts for a command or file change
	Questions     []InputQuestion
	QuestionIndex int
	Minimized     bool
	ThreadID      string
	AsyncItem     string
	Form          *elicitationForm
	Busy          bool
	Raw           json.RawMessage
	// cli is the engine that asked, so the answer goes back to it.
	cli agentapi.Backend
}

// App is the window's state.
type App struct {
	images               map[imageKey]*imageLoad
	revision             *ui.Signal[uint64]
	live                 liveViews
	sidebarAnimation     *ui.Animated
	panelOpen, panelSwap *ui.Animated
	sidebarScroll        *ui.ScrollState
	scrollOwner          scrollPane
	win                  *mygo.Window
	// cli is the engine the composer talks to: the one the new-task picker
	// selected, or the one the open conversation belongs to. backends holds
	// every engine that started, so a thread from either opens in its own.
	cli             agentapi.Backend
	backends        map[agentapi.Kind]agentapi.Backend
	engineUpdates   map[agentapi.Kind]*engineUpdate
	agentPickerOpen bool
	agent           agentapi.Kind
	conn            Conn

	page Page
	cwd  string

	sessions map[string]*Session
	order    []string // recent thread ids, in sidebar order
	current  *Session
	// catalogs is what each conversation's engine announced it carries, by
	// thread id, for the extension page and the $ picker.
	catalogs map[string]engineCatalog

	archived  []codex.SessionInfo
	recentBuf []codex.SessionInfo
	models    []codex.Model
	account   codex.Account
	signedIn  bool
	usage     codex.RateLimits
	usageOpen bool
	usageBusy bool
	usageErr  string

	model      string
	effort     string
	codexSpeed string // project override: "", "fast" or "default"
	// themeMode is the appearance: "system", "light" or "dark", and
	// systemDark the desktop's own answer while following it, read once per
	// change rather than once per frame.
	themeMode       string
	systemDark      bool
	systemDarkKnown bool

	// approvalPolicy and sandbox are the Codex permission modes the composer's
	// chips show: whether a command asks first, and what it may touch.
	approvalPolicy   string
	approvalReviewer string
	sandbox          string
	// claudeMode is Claude Code's own permission mode: its enum (default,
	// acceptEdits, plan, bypassPermissions) is not the pair above.
	claudeMode    string
	dshMode       string
	dshTeam       string
	dshConfirming bool
	// engineChoices remembers the model and effort each engine was left on,
	// so switching back does not reset the composer.
	engineChoices map[agentapi.Kind]engineChoice
	engineInfos   map[agentapi.Kind]engineInfo

	// settingsOpen is the settings sheet over the window, settingsTab the
	// page of it on screen.
	settingsOpen    bool
	settingsView    settingsViewState
	inputs          map[*string]*inputBinding
	settingsTab     int
	settingsSection int
	preferences     map[agentapi.Kind]agentapi.Preferences
	settingsForm    *settingsForm
	providers       providerSettings
	dshPlugins      harnessPlugins
	settingsQuery   string
	localSkills     localSkillList
	// autoSave is how a file's text gets back to disk — "off", "focus" or
	// "delay" — and autoSaveDelay the wait the delay is, in milliseconds.
	autoSave      string
	autoSaveDelay int
	// autoSaveSeen is the buffer version the last frame saw, autoSaveAt
	// when it last changed, and autoSaveFocus whether the editor held the
	// keyboard then: together they say when a save is due, in O(1) a
	// frame, without an edit callback the editor does not have.
	autoSaveCancel func()
	autoSaveEditor *editor.State
	autoSaveSeen   uint64
	autoSaveAt     time.Time
	autoSaveFocus  bool

	// The composer keeps inline references in the draft and pasted images separately.
	composition     composerBuffer
	prediction      *promptPrediction
	linkPreviews    map[string]*sitePreview
	previewRequests int
	attachments     []Attachment
	imagePreview    *imagePreview

	draft             string
	pickerOpen        bool
	pickerReveal      bool
	pickerIndex       int
	mentionBusy       bool
	mentionQuery      string
	dollars           dollarPicker
	mentionRoot       string
	mentionFiles      []string
	mentionIndex      mentionIndex
	pickerList        *ui.ScrollState
	hookReview        *hookReview
	hookPanelOpen     bool
	extensionSettings extensionSettings
	hookEditor        hookEditorState
	search            string
	searching         bool
	collapsed         bool
	// folded are the project groups collapsed in the sidebar, and
	// groupExpanded the ones whose tail past groupLimit is listed.
	folded        map[string]bool
	groupExpanded map[string]bool
	// renaming is the thread whose row became a text field.
	renaming    string
	renameDraft string

	// hist is where back and forward walk: "" is the home screen.
	hist []string
	hi   int

	approvals []*Approval
	notice    string
	noticeAt  time.Time

	errText       string
	engineMissing bool

	// tabs are the open conversations and files, sharing one strip above
	// the page; tabIndex is the one on screen, or -1 for a page.
	tabs     []Tab
	tabIndex int
	// focusCode is the key of the file tab whose editor should take the
	// keyboard on its next frame. It waits through the load, then is
	// consumed once, so clicking elsewhere afterwards keeps the focus.
	focusCode string
	// projectTabs are the strips of the projects that are not on screen,
	// so each folder keeps its own tabs.
	projectTabs      map[string]projectTabs
	projectDefaults  projectOptions
	projectTerminals map[string]projectTerminal
	projectRuntime   map[string]projectRuntime
	projectGitJobs   map[string]*projectGitJobs
	gitEpoch         uint64
	treeScroll       *ui.ScrollState
	// findList and findRows are the search results' list and the rows it
	// shows, reused frame to frame: a search can bring hundreds of hits.
	findList panelList
	findRows []findRow
	// gitList and gitRows are the changes panel's list and its rows, for
	// the same reason: a refactor can touch hundreds of files.
	gitList panelList
	gitRows []gitEntry
	// pinned threads and projects rise to the top of their list; a removed
	// project stays out of the sidebar. All three survive a launch.
	pinned         map[string]bool
	pinnedProjects []string
	removed        map[string]bool
	// recentOpen unfolds 最近; recentArchived shows its archive too.
	recentOpen     bool
	recentArchived bool
	// sideW and panelW are the widths the two dividers were left at.
	sideW  float32
	panelW float32

	// drop is a tab drag let go, applied before the next frame builds the
	// strip: moving a tab while the loop that draws it runs would draw one
	// twice and leave another out.
	drop *tabDrop
	// treeDrop is a row of the file tree dropped on another, and fsDrop a
	// file dragged in from another app. Both wait for the next frame for
	// the reason the tab drop does.
	treeDrop *treeDrop
	fsDrop   *fsDrop
	// tabScroll keeps the tab strip's place, so the hairline above it can
	// show where the strip is, and tabReveal the tab the strip last
	// scrolled to. tabHover shows that hairline while the pointer is on the
	// bar, tabGrabbing keeps it while its thumb is dragged out of the bar.
	tabScroll   *ui.ScrollState
	tabReveal   string
	tabHover    bool
	tabGrabbing bool
	// fileScroll keeps each Markdown preview's place as it is scrolled and
	// reopened; source and diffs keep their own, in the editor's state.
	fileScroll map[string]*ui.ScrollState
	// docMD is the Markdown theme for file previews.
	docMD     markdown.Options
	docMDDark bool
	// codeColors colors the code editor and the diffs, rebuilt when the
	// appearance changes.
	codeColors     *editor.Theme
	codeColorsDark bool

	// panel is the tool shown beside the rail, and the state each one keeps.
	// lastPanel is the one to bring back when the strip is unfolded.
	panel            Panel
	lastPanel        Panel
	treeRoot         string
	tree             map[string][]workspace.Entry
	treeErr          map[string]string
	treeBusy         map[string]bool
	treePending      map[string]bool
	treeEpoch        uint64
	watchRoot        string
	watchCancel      context.CancelFunc
	watchContext     context.Context
	fetchScheduled   bool
	expanded         map[string]bool
	findQuery        string
	findOpts         workspace.SearchOptions
	findRes          workspace.Result
	findBusy         bool
	findSeq          int
	findCancel       context.CancelFunc
	findRefresh      *time.Timer
	findFolded       map[string]bool
	findFiltersOpen  bool
	findReplace      string
	findReplaceOpen  bool
	git              workspace.Status
	gitWorkdir       string
	gitCheckoutBusy  bool
	taskProjectOpen  bool
	taskProjectQuery string
	gitBusy          bool
	gitPending       bool
	gitPendingFull   bool
	gitRemoteBusy    bool
	gitMarks         map[string]workspace.Change
	gitDirs          map[string]bool
	gitLog           []workspace.CommitEntry
	gitHistoryOpen   bool
	gitHistoryScroll *ui.ScrollState
	gitFolded        map[gitGroup]bool
	gitQuick         *gitQuick
	gitQuickOpen     bool
	branchAnchor     ui.Element
	branches         []string
	branchTips       map[string]workspace.CommitEntry
	// remotes is what the picker adds under the local branches: the
	// remote-tracking refs, "origin/main" and the like, which switching to
	// brings down as a local branch.
	remotes     []string
	commitDraft string
	commitGen   *commitGeneration
	// findFocus asks the replacement field to take the keyboard once, in
	// the frame the chevron unfolds it.
	findFocus bool
	// selPath is the tree row the pointer last chose, and treeEdit the row
	// being named in place.
	treeFocus  ui.Element
	treeReveal bool
	selPath    string
	treeEdit   *treeEdit
	showHidden bool
	// treeOpen folds the whole tree from its root row; fileClip is the
	// tree's own cut/copy buffer.
	treeOpen bool
	fileClip *fileClip

	// term is the drawer under the conversation: its shells, the one on
	// screen, and the height the divider last left it at.
	termOpen     bool
	terms        []*termTab
	termIndex    int
	termHeight   float32
	termDragging bool

	// clickGuard marks a click a small button inside a row already took, so
	// the row does not also act on it.
	clickGuard time.Time

	// focusComposer asks the composer for the keyboard on the next build.
	focusComposer bool
	// cwdChosen says the user picked the folder, so the server's own
	// default must not replace it.
	cwdChosen bool

	mu     sync.Mutex
	closed bool
	dbg    bool
	reqSeq int

	startupPrompt string
	startupFile   string
	lastThread    string
}

// New creates the app state.
func New() *App {
	cwd, _ := os.Getwd()

	app := &App{
		sessions:       map[string]*Session{},
		catalogs:       map[string]engineCatalog{},
		backends:       map[agentapi.Kind]agentapi.Backend{},
		agent:          agentapi.KindCodex,
		cwd:            cwd,
		model:          "gpt-6.1-terra",
		effort:         "medium",
		page:           PageHome,
		approvalPolicy: "on-request",
		sandbox:        "workspace-write",
		folded:         map[string]bool{},
		groupExpanded:  map[string]bool{},
		tree:           map[string][]workspace.Entry{},
		treeErr:        map[string]string{},
		treeBusy:       map[string]bool{},
		treePending:    map[string]bool{},
		expanded:       map[string]bool{},
		gitMarks:       map[string]workspace.Change{},
		fileScroll:     map[string]*ui.ScrollState{},
		gitHistoryOpen: false,
		treeOpen:       true,
		showHidden:     true,
		findFolded:     map[string]bool{},
		tabIndex:       -1,
		termHeight:     termDefaultHeight,
		projectTabs:    map[string]projectTabs{},
		pinned:         map[string]bool{},
		removed:        map[string]bool{},
		claudeMode:     "default",
		dshMode:        dshPermissions[0].value,
		engineChoices:  map[agentapi.Kind]engineChoice{},
		engineInfos:    map[agentapi.Kind]engineInfo{},
		sideW:          defaultSidebarWidth,
		panelW:         306,
	}
	app.defaultApprovalReviewer()
	app.projectDefaults = *app.currentProjectOptions()
	st := loadState()
	app.preferences = st.AgentPreferences
	if app.preferences == nil {
		app.preferences = map[agentapi.Kind]agentapi.Preferences{}
	}
	if st.Workspace != "" {
		// A folder that went away since the last launch falls back to the
		// one the app was started in.
		if info, err := os.Stat(st.Workspace); err == nil && info.IsDir() {
			app.cwd = st.Workspace
			app.cwdChosen = true
		}
	}
	app.lastThread = st.LastThread
	app.collapsed = !st.SidebarOpen
	app.themeMode = normalizeTheme(st.Theme)
	app.autoSave = normalizeAutoSave(st.AutoSave)
	app.autoSaveDelay = normalizeAutoSaveDelay(st.AutoSaveDelay)
	app.projectTabs = st.Projects
	if app.projectTabs == nil {
		app.projectTabs = map[string]projectTabs{}
	}
	for _, path := range st.FoldedProjects {
		app.folded[projectKey(path)] = true
	}
	for _, path := range st.ExpandedProjectGroups {
		app.groupExpanded[projectKey(path)] = true
	}
	for _, id := range st.PinnedThreads {
		app.pinned[id] = true
	}
	app.pinnedProjects = st.PinnedProjects
	for _, p := range st.RemovedProjects {
		app.removed[p] = true
	}
	app.recentOpen = st.RecentOpen
	app.recentArchived = st.RecentArchived
	// The window's furniture comes back too: the tool beside the rail, the
	// drawer under the conversation, and how much of the tree was open.
	app.panel = panelFrom(st.Panel)
	app.lastPanel = panelFrom(st.LastPanel)
	if app.lastPanel == PanelNone && app.panel != PanelNone {
		app.lastPanel = app.panel
	}
	app.termOpen = st.TermOpen
	if st.TermHeight >= termMinHeight && st.TermHeight <= termMaxHeight {
		app.termHeight = st.TermHeight
	}
	app.showHidden = st.ShowHidden
	app.treeOpen = st.TreeOpen
	app.gitHistoryOpen = st.GitHistoryOpen
	if st.SidebarWidth >= 190 && st.SidebarWidth <= 420 {
		app.sideW = st.SidebarWidth
	}
	if st.PanelWidth >= 240 && st.PanelWidth <= 560 {
		app.panelW = st.PanelWidth
	}
	if v := os.Getenv("MYCODEX_THEME"); v != "" {
		app.themeMode = normalizeTheme(v)
	}
	if v := os.Getenv("MYCODEX_CWD"); v != "" {
		// The screenshot harness pins the folder instead of reopening the
		// last thread, whose folder may be somewhere else.
		app.cwd = v
		app.cwdChosen = true
		app.lastThread = ""
	}
	saved := app.projectTabs[projectKey(app.cwd)]
	if view := saved.View; view != nil {
		app.applyProjectView(view)
	}
	switch {
	case saved.Options != nil:
		app.restoreProjectOptions(app.cwd)
	case st.Workspace != "" && projectKey(st.Workspace) == projectKey(app.cwd):
		// Older state files only recorded options for the last active project.
		if st.Model != "" {
			app.model = st.Model
		}
		if st.Effort != "" {
			app.effort = st.Effort
		}
		if st.Approval != "" {
			app.approvalPolicy = st.Approval
		}
		app.approvalReviewer = st.ApprovalReviewer
		if st.ClaudeMode != "" {
			app.claudeMode = st.ClaudeMode
		}
		if st.Sandbox != "" {
			app.sandbox = st.Sandbox
		}
		app.defaultApprovalReviewer()
	}
	if id := os.Getenv("MYCODEX_OPEN"); id != "" {
		app.lastThread = id
	}
	// The screenshot harness opens a view of the right strip and the
	// terminal the way a click would.
	switch os.Getenv("MYCODEX_PANEL") {
	case "files":
		app.panel = PanelExplorer
	case "search":
		app.panel = PanelSearch
	case "git":
		app.panel = PanelGit
	}
	app.findQuery = os.Getenv("MYCODEX_FIND")
	app.startupFile = os.Getenv("MYCODEX_FILE")
	if os.Getenv("MYCODEX_TERM") != "" {
		app.termOpen = true
	}
	if m := os.Getenv("MYCODEX_MENTION"); m != "" {
		if !filepath.IsAbs(m) {
			m = filepath.Join(app.workdir(), m)
		}
		app.draft = fileChipText(m)
		app.focusComposer = true
	}
	// `my-codex "fix the tests"` starts a session right away, like codex's own
	// prompt argument.
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		app.startupPrompt = strings.Join(os.Args[1:], " ")
		break
	}
	return app
}

// Run opens the window and connects to the Codex app-server.
func Run() error {
	a := New()
	// The appearance goes to the app before its first window, so the title
	// bar and menus open in the mode the page draws.
	mygo.Theme.SetSource(themeSource(a.themeMode))
	// Our own menu, without the default File menu: its Close item answers
	// ⌘W with performClose:, which would close the window — and with it
	// the whole app — instead of closing the tab the strip shows. The Edit
	// menu stays, for the standard commands of a text field.
	a.installMenu()
	// Ending the window ends the server too: it has no other client.
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		// The snapshot is taken while the page still exists, and written
		// before the process goes: an async save would not get a turn.
		a.dismissPrediction()
		a.cancelCommitGeneration()
		a.cancelFind()
		a.saveState()
		if a.watchCancel != nil {
			a.watchCancel()
		}
		if a.mentionIndex.cancel != nil {
			a.mentionIndex.cancel()
		}
		flushState()
		for _, term := range a.terms {
			if term.Term != nil {
				term.Term.Close()
			}
		}
		for _, project := range a.projectTerminals {
			for _, term := range project.terms {
				if term.Term != nil {
					term.Term.Close()
				}
			}
		}
		a.mu.Lock()
		a.closed = true
		backends := make([]agentapi.Backend, 0, len(a.backends))
		for _, b := range a.backends {
			backends = append(backends, b)
		}
		if a.cli != nil {
			backends = append(backends, a.cli)
		}
		a.mu.Unlock()
		// Every engine has a process of its own to stop, not just the one
		// the composer happened to show.
		seen := map[agentapi.Backend]bool{}
		for _, b := range backends {
			if b == nil || seen[b] {
				continue
			}
			seen[b] = true
			_ = b.Close()
		}
	})
	// Quitting with unsaved files asks first, the way an editor does:
	// save them all, drop them, or keep the window open. The quit is held
	// once and repeated behind the answer.
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) { a.quitWithUnsaved(e) })
	mygo.App.WhenReady(func() {
		material := mygo.VibrancyNone
		if runtime.GOOS == "darwin" {
			material = mygo.VibrancyGlass
		}
		a.mu.Lock()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:           "Yaha Code",
			Width:           1180,
			Height:          820,
			MinWidth:        960,
			MinHeight:       560,
			BackgroundColor: design.WindowBackground(a.darkAppearance()),
			Vibrancy:        material,
			StateKey:        "main",
			TitleBarStyle:   mygo.TitleBarHidden,
			// Center the 14 DIP macOS controls on the tab row, below its scroll lane.
			TrafficLightPosition: &mygo.Point{X: 10, Y: 14},
			Content:              ui.View(a.view),
		})
		win := a.win
		a.mu.Unlock()
		// The window's own close button asks about unsaved files too:
		// closing the last window is how the app usually ends, and the
		// question belongs to the window the user is looking at.
		win.OnClose(func(e *mygo.CloseEvent) {
			if len(a.dirtyFileKeys()) == 0 {
				return
			}
			e.PreventDefault()
			a.askSaveMany(a.dirtyFileKeys(), func() { win.Close() })
		})
		win.OnFocus(func() {
			if a.panel == PanelGit {
				a.refreshGit()
			}
		})
		a.connect()
		go capture(win)
		// Following the system means following it while the app runs too.
		mygo.Theme.OnUpdated(func() {
			a.update(func() {
				a.refreshSystemDark()
				if a.themeMode != "system" {
					return
				}
				a.syncChrome()
			})
		})
	})
	return mygo.App.Run()
}

// connect starts every engine this machine has, then loads the threads and
// models of the one the new-task picker selected.
func (a *App) connect() {
	dir, want := a.cwd, a.agent
	go func() {
		type engine struct {
			kind    agentapi.Kind
			backend agentapi.Backend
			err     error
		}
		results := make(chan engine, len(engineKinds))
		for _, kind := range engineKinds {
			go func(k agentapi.Kind) {
				backend, err := a.startEngine(k, dir, enginePath(k))
				results <- engine{kind: k, backend: backend, err: err}
			}(kind)
		}

		ready := map[agentapi.Kind]agentapi.Backend{}
		failures := map[agentapi.Kind]error{}
		for range engineKinds {
			r := <-results
			if r.err != nil || r.backend == nil {
				kind := r.kind
				if r.err == nil {
					r.err = errors.New("引擎没有启动")
				}
				failures[kind] = r.err
				continue
			}
			ready[r.kind] = r.backend
		}

		// The engine the composer was left with, else the first available engine.
		active := pickAgent(want, ready)
		if active == agentapi.KindNone {
			errText := "没有可用的 Agent 引擎"
			for _, kind := range engineKinds {
				if err := failures[kind]; err != nil {
					errText = agentLabel(kind) + "：" + err.Error()
					break
				}
			}
			a.update(func() {
				a.conn = ConnFailed
				a.errText = errText
				a.engineMissing = true
				a.rememberChoice()
				a.agent = agentapi.KindNone
				a.cli = nil
			})
			return
		}

		type listing struct {
			live, archived []codex.SessionInfo
			engineInfo
		}
		listings := map[agentapi.Kind]listing{}
		var wg sync.WaitGroup
		var mu sync.Mutex
		for kind, cli := range ready {
			wg.Add(1)
			go func(kind agentapi.Kind, cli agentapi.Backend) {
				defer wg.Done()
				// Each engine gets its own deadline: Claude's side scans
				// transcripts on disk, and a slow scan must not spend the
				// time Codex's calls have.
				ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
				defer cancel()
				var l listing
				live, err := cli.ListThreads(ctx, false, 80)
				if err != nil {
					fmt.Fprintln(os.Stderr, "list threads:", err)
				}
				for i := range live {
					live[i].Agent = string(kind)
				}
				l.live = live
				archived, _ := cli.ListThreads(ctx, true, 40)
				for i := range archived {
					archived[i].Agent = string(kind)
				}
				l.archived = archived
				l.models, _ = cli.ListModels(ctx)
				l.account, l.signedIn, _ = cli.ReadAccount(ctx)
				l.cfg, _ = cli.ReadConfig(ctx)
				mu.Lock()
				listings[kind] = l
				mu.Unlock()
			}(kind, cli)
		}
		wg.Wait()

		a.update(func() {
			a.backends = ready
			a.conn = ConnReady
			a.hookReview = nil
			if active != a.agent {
				a.rememberChoice()
				choice := a.choiceFor(active)
				a.model, a.effort = choice.Model, choice.Effort
			}
			a.agent = active
			a.cli = ready[active]

			// Threads from every engine share the sidebar; each one remembers
			// which engine can open it.
			a.archived = nil
			a.engineInfos = make(map[agentapi.Kind]engineInfo, len(listings))
			for _, kind := range engineKinds {
				l, ok := listings[kind]
				if !ok {
					continue
				}
				a.engineInfos[kind] = l.engineInfo
				a.applyPreferences(kind)
				for _, s := range l.live {
					a.ensureSession(s)
					if !slices.Contains(a.order, s.ID) {
						a.order = append(a.order, s.ID)
					}
				}
				a.archived = append(a.archived, l.archived...)
			}
			// Each engine lists newest first, so merged they would sit in
			// two blocks; the sidebar wants one list in time order.
			updatedAt := func(id string) time.Time {
				if s := a.sessions[id]; s != nil {
					return s.Info.UpdatedAt
				}
				return time.Time{}
			}
			sort.SliceStable(a.order, func(i, j int) bool {
				return updatedAt(a.order[i]).After(updatedAt(a.order[j]))
			})

			l := listings[active]
			if active == dshKind {
				a.loadProviders()
			}
			a.applyEngineInfo(active, l.models, l.account, l.signedIn, l.cfg)

			// A conversation the listings did not mention — a tab restored
			// from disk and older than what each engine returns — has no
			// owner to learn, so the composer engine is the best guess.
			for _, s := range a.sessions {
				if s.Info.Agent == "" {
					s.Info.Agent = string(active)
				}
			}

			// The project comes back with the strip it was left with; only a
			// project that never had one falls back to the last conversation.
			last := a.lastThread
			_, hadTabs := a.projectTabs[projectKey(a.cwd)]
			a.restoreTabs(projectKey(a.cwd))
			a.restoreProjectSelection(a.cwd)
			if view := a.projectTabs[projectKey(a.cwd)].View; view != nil {
				a.selPath = view.SelectedPath
			}
			if a.startupPrompt == "" && !hadTabs && last != "" {
				if _, ok := a.sessions[last]; ok {
					a.openThread(last)
				}
			}
			if a.startupFile != "" {
				path := a.startupFile
				a.startupFile = ""
				a.openFileTab(a.absPath(path), 0)
			}
			if a.page == PageHome && !a.cwdChosen && a.startupPrompt == "" && a.draft == "" {
				a.changeProject(a.defaultTaskProject(), a.refreshTaskGit)
			}
			a.syncPanel()
			a.refreshTaskGit()
			if a.termOpen && len(a.terms) == 0 {
				a.ensureTerm()
			}
			if a.termOpen && a.draft == "" && a.startupPrompt == "" {
				a.focusTerm()
			}
			if a.startupPrompt != "" {
				a.draft = a.startupPrompt
				a.startupPrompt = ""
				a.send()
			}
		})
	}()
}

// update is for structural changes. Background jobs that publish to a
// region directly use post to keep the rest of the window mounted.
func (a *App) update(fn func()) {
	a.post(func() { fn(); a.refresh() })
}

// post runs fn on the UI thread if the window is still alive.
func (a *App) post(fn func()) {
	a.mu.Lock()
	win, closed := a.win, a.closed
	a.mu.Unlock()
	if closed || win == nil {
		return
	}
	defer func() { _ = recover() }() // a window closing mid-update
	win.Update(fn)
}

func (a *App) ensureSession(info codex.SessionInfo) *Session {
	if s, ok := a.sessions[info.ID]; ok {
		if info.Name != "" {
			s.Info.Name = info.Name
		}
		if info.Preview != "" {
			s.Info.Preview = info.Preview
		}
		if info.UpdatedAt.After(s.Info.UpdatedAt) {
			s.Info.UpdatedAt = info.UpdatedAt
		}
		// The engine that listed the thread owns it, and a conversation
		// started before the owner was known learns it here.
		if info.Agent != "" {
			s.Info.Agent = info.Agent
		}
		return s
	}
	s := &Session{
		Info:     info,
		index:    map[string]*codex.Item{},
		thinking: map[string]bool{},
		output:   map[string]bool{},
	}
	s.list.FollowEnd = true
	if info.ID != "" {
		a.sessions[info.ID] = s
	}
	return s
}

func (a *App) session(id string) *Session { return a.sessions[id] }

// newThread resets the main pane to an empty conversation.
func (a *App) newThread() {
	a.changeProject(a.defaultTaskProject(), a.resetThread)
}

func (a *App) resetThread() {
	a.dismissPrediction()
	a.composition = composerBuffer{}
	a.taskProjectOpen = false
	a.agentPickerOpen = false
	a.current = nil
	a.lastThread = ""
	a.tabIndex = -1
	a.page = PageHome
	a.dollars.chosen = nil
	a.dollars.open = false
	a.pickerOpen = false
	a.draft = ""
	a.clearAttachments()
	a.pushHist("")
	a.syncWorkspace()
	a.refreshTaskGit()
	a.saveState()
}

// showPage leaves the tabs where they are and shows a page instead.
func (a *App) showPage(p Page) {
	a.page = p
	a.tabIndex = -1
}

// pushHist records a step for the top bar's back and forward buttons.
func (a *App) pushHist(id string) {
	if len(a.hist) > 0 && a.hi < len(a.hist)-1 {
		a.hist = a.hist[:a.hi+1]
	}
	if len(a.hist) > 0 && a.hist[a.hi] == id {
		return
	}
	a.hist = append(a.hist, id)
	if len(a.hist) > 40 {
		a.hist = a.hist[len(a.hist)-40:]
	}
	a.hi = len(a.hist) - 1
}

func (a *App) canBack() bool    { return a.hi > 0 }
func (a *App) canForward() bool { return a.hi < len(a.hist)-1 }

func (a *App) back() {
	if !a.canBack() {
		return
	}
	a.hi--
	a.visit(a.hist[a.hi])
}

func (a *App) forward() {
	if !a.canForward() {
		return
	}
	a.hi++
	a.visit(a.hist[a.hi])
}

// visit shows a history entry without recording it again.
func (a *App) visit(id string) {
	if id == "" {
		a.current = nil
		a.lastThread = ""
		a.tabIndex = -1
		a.page = PageHome
		a.saveState()
		return
	}
	if s := a.sessions[id]; s != nil {
		if cwd := s.Info.CWD; cwd != "" && projectKey(cwd) != projectKey(a.cwd) {
			a.openProject(cwd)
		}
		a.current = s
		a.lastThread = id
		a.page = PageChat
		a.threadTab(s)
	}
}

// openThread resumes a stored thread and shows its history.
func (a *App) openThread(id string) {
	if a.cli == nil {
		return
	}
	s := a.sessions[id]
	if s == nil {
		for _, info := range a.archived {
			if info.ID == id {
				s = a.ensureSession(info)
			}
		}
	}
	if s == nil {
		return
	}
	// A conversation belongs to a project: opening one from another folder
	// takes the window there, strip and panels and all.
	if cwd := s.Info.CWD; cwd != "" && projectKey(cwd) != projectKey(a.cwd) {
		a.openProject(cwd)
	}
	// The conversation's engine takes the composer with it, so the chips
	// show the model and permissions it will actually be sent.
	if cli := a.backendForSession(s); cli != nil && cli.Kind() != a.agent {
		a.switchEngine(cli.Kind())
	}
	a.current = s
	a.lastThread = id
	a.saveState()
	a.page = PageChat
	a.pushHist(id)
	a.threadTab(s)
}

// loadThread fetches a thread's turns and fills the transcript.
func (a *App) loadThread(s *Session) {
	cli := a.backendForSession(s)
	if s.Loading || cli == nil {
		return
	}
	s.Loading = true
	id := s.Info.ID
	if cli == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		info, turns, writerBusy, err := cli.OpenThread(ctx, id)
		a.update(func() {
			s.Loading = false
			if err != nil {
				s.Err = err.Error()
				return
			}
			s.Err = ""
			s.WriterBusy = writerBusy
			if writerBusy {
				s.Active = false
				s.TurnID = ""
			}
			if info.ID != "" {
				// Opening a conversation never hands it to another engine:
				// the row keeps the owner it was opened with.
				if info.Agent == "" {
					info.Agent = s.Info.Agent
				}
				if info.Agent == "" {
					info.Agent = string(cli.Kind())
				}
				s.Info = info
			}
			for _, t := range turns {
				for _, it := range t.Items {
					a.upsert(s, it)
				}
				if t.Status == "inProgress" && !writerBusy {
					s.Active = true
					s.TurnID = t.ID
					if s.started.IsZero() {
						s.started = t.StartedAt
					}
				} else {
					s.finishTurn(t.ID, t.Status, t.Duration)
				}
			}
			start := len(s.Items)
			for start > 0 && s.Items[start-1].Kind != codex.KindUserMessage {
				start--
			}
			if !writerBusy {
				for _, item := range s.Items[start:] {
					a.queueAsyncForm(s, item)
				}
			}
			s.list.ScrollToEnd()
		})
	}()
}

// pickFolder asks the system for a folder and moves the whole page to it.
func (a *App) pickFolder() { a.pickProjectFolder(a.switchWorkspace) }

func (a *App) pickProjectFolder(selectProject func(string)) {
	cwd := a.cwd
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:             "选择工作目录",
			ButtonLabel:       "使用这个文件夹",
			DefaultPath:       cwd,
			Directory:         true,
			CreateDirectories: true,
		})
		if err != nil {
			a.update(func() { a.setNotice("打开目录对话框失败：" + err.Error()) })
			return
		}
		if len(paths) == 0 {
			return
		}
		a.update(func() { selectProject(paths[0]) })
	}()
}

// switchWorkspace moves the window to another project: the tree, Git,
// search, the terminal and the strip all follow, and the project left
// behind keeps its tabs for when it comes back.
func (a *App) switchWorkspace(path string) {
	if path == "" {
		return
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		a.setNotice("这个目录打不开：" + path)
		return
	}
	path = filepath.Clean(path)
	if projectKey(path) == projectKey(a.cwd) {
		a.resetThread()
		return
	}
	a.openProject(path)
	a.setNotice("项目：" + filepath.Base(path))
}

// syncWorkspace drops what belonged to the last folder when the page moves
// to another one, and loads what the open panel needs.
func (a *App) syncWorkspace() {
	root := a.workdir()
	a.ensureWorkspaceWatch(root)
	if root == a.treeRoot {
		return
	}
	a.treeRoot = root
	a.treeEpoch++
	a.treePending = map[string]bool{}
	a.selPath = ""
	a.tree = map[string][]workspace.Entry{}
	a.treeErr = map[string]string{}
	a.treeBusy = map[string]bool{}
	// Only the new project's unfolded folders stay: the rest belong to the
	// project that was on screen before.
	expanded := map[string]bool{}
	for p, open := range a.expanded {
		if open && (p == root || strings.HasPrefix(p, root+"/")) {
			expanded[p] = true
		}
	}
	a.expanded = expanded
	a.gitMarks = map[string]workspace.Change{}
	a.gitDirs = nil
	a.closeDiffTabs()
	switch a.panel {
	case PanelExplorer:
		a.ensureTree(root)
		a.ensureExpanded()
	}
	a.refreshGit()

}

// recentDirs lists the folders this window has worked in, newest first.
func (a *App) recentDirs() []string {
	seen := map[string]bool{}
	var out []string
	add := func(dir string) {
		if dir == "" || seen[dir] {
			return
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return
		}
		seen[dir] = true
		out = append(out, dir)
	}
	add(a.cwd)
	for _, id := range a.order {
		if s := a.sessions[id]; s != nil {
			add(s.Info.CWD)
		}
	}
	if len(out) > 7 {
		out = out[:7]
	}
	return out
}

// send sends the composer's text: it starts a thread the first time.
func (a *App) send() {
	a.restoreComposerSkills()
	text := a.draft
	code := slices.Clone(a.composition.codeFor(text))
	if len(code) == 0 {
		text = strings.TrimSpace(text)
	}
	s := a.current
	cli := a.backendForSession(s)
	if s != nil && s.Active && cli != nil && cli.Kind() == agentapi.KindDeepSeek {
		a.setNotice("DeepSeek 正在执行，草稿已保留。完成后可继续发送。")
		return
	}
	if cli == nil || a.gitCheckoutBusy || text == "" && !hasDetachedAttachments(a.attachments) ||
		s != nil && (s.Loading || s.WriterBusy || s.Active && s.TurnID == "") {
		return
	}
	a.dismissPrediction()
	opts := a.turnOptions(a.attachmentImages())
	prompt, references := composerPrompt(text, code...)
	opts.References = references
	a.dollars.open = false
	// File references carry their path in the text the agent sees.
	prompt += a.attachmentNotes()
	attachments := a.draftAttachments()
	a.draft = ""
	a.clearAttachments()
	if s == nil {
		s = a.ensureSession(codex.SessionInfo{CWD: a.cwd, UpdatedAt: time.Now()})
		a.current = s
	}
	if s.Info.ID == "" {
		s.Loading, s.Err = true, ""
		a.threadTab(s)
		project := a.workdir()
		go a.startAndSend(cli, s, s.Info.CWD, prompt, text, opts, func() {
			if project != a.workdir() {
				saved := a.projectTabs[projectKey(project)]
				if saved.View != nil && saved.View.Draft == "" && !hasDetachedAttachments(saved.View.Attachments) {
					view := *saved.View
					view.Draft, view.DraftCode, view.Attachments, view.References = text, code, attachments, nil
					saved.View = &view
					a.projectTabs[projectKey(project)] = saved
					a.saveState()
				}
				return
			}
			if a.current == s && a.draft == "" && !hasDetachedAttachments(a.attachments) {
				a.draft, a.attachments = text, attachments
				a.composition = composerBuffer{synced: text, code: code}
			}
		})
		return
	}
	a.appendLocalUser(s, prompt, text, opts.Images)
	a.sendToSession(cli, s, prompt, opts, nil)
}

func (a *App) turnOptions(images []string) codex.TurnOptions {
	permission := a.claudeMode
	model, effort := a.model, a.selectedEffort()
	if a.agent == dshKind {
		permission = dshPermission(a.dshMode).value
		if permission == "inherit" {
			permission = ""
		}
		choice := a.choiceFor(dshKind).dshDefault(a.visibleModels(dshKind, a.models))
		model, effort = choice.Model, choice.Effort
	}
	_, tier := a.codexTiers()
	return codex.TurnOptions{
		ServiceTierForTurn: tier,
		Model:              model, Effort: effort, Approval: a.approvalPolicy,
		Reviewer: a.approvalReviewer, Sandbox: a.sandbox, Permission: permission, DSHTeam: a.dshTeam,
		Images: images,
	}
}

func (a *App) sendToSession(cli agentapi.Backend, s *Session, text string, opts codex.TurnOptions, done func(error)) {
	if !s.Active {
		a.startTurn(cli, s, text, opts, done)
		return
	}
	threadID, turnID := s.Info.ID, s.TurnID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := cli.SteerTurn(ctx, threadID, turnID, text, opts)
		a.post(func() {
			if err != nil {
				s.Err = err.Error()
			}
			if done != nil {
				done(err)
			}
			if s == a.current && (err != nil || done != nil) {
				a.live.refreshTurn()
			}
		})
	}()
}

func (a *App) startAndSend(cli agentapi.Backend, s *Session, cwd, text, draft string, opts codex.TurnOptions, restoreDraft func()) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	info, err := cli.StartThread(ctx, codex.ThreadOptions{
		CWD: cwd, Model: opts.Model, Effort: opts.Effort,
		Sandbox: opts.Sandbox, Approval: opts.Approval, Reviewer: opts.Reviewer,
		Permission: opts.Permission, DSHTeam: opts.DSHTeam,
	})
	a.post(func() {
		s.Loading = false
		if err != nil {
			s.Err = err.Error()
			restoreDraft()
			a.refresh()
			return
		}
		old := s.Info
		info.Preview = text
		if old.Name != "" && info.Name == "" {
			info.Name = old.Name
		}
		s.Info = info
		if s.Info.Agent == "" {
			s.Info.Agent = string(cli.Kind())
		}
		a.sessions[info.ID] = s
		a.touch(info.ID)
		if a.current == s {
			a.lastThread = info.ID
			a.saveState()
		}
		a.appendLocalUser(s, text, draft, opts.Images)
		a.startTurn(cli, s, text, opts, nil)
		a.live.refreshThreads()
		if s == a.current {
			a.ensureDollarCatalog()
			a.live.refreshTurn()
		}
	})
}

func (a *App) startTurn(cli agentapi.Backend, s *Session, text string, opts codex.TurnOptions, done func(error)) {
	threadID := s.Info.ID
	s.Plan, s.planOpen = nil, false
	s.Active = true
	s.Err = ""
	s.started = time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		id, err := cli.StartTurn(ctx, threadID, text, opts)
		a.debugf("turn start id=%s err=%v", id, err)
		a.post(func() {
			if done != nil {
				done(err)
			}
			if err != nil {
				s.Active = false
				s.Err = err.Error()
				a.live.refreshThreads()
			} else if s.Active && s.TurnID == "" {
				s.TurnID = id
			}
			if s == a.current {
				a.live.refreshTurn()
			}
		})
	}()
}

func (a *App) appendLocalUser(s *Session, text, draft string, images []string) {
	a.reqSeq++
	it := &codex.Item{
		ID:        fmt.Sprintf("local-%d", a.reqSeq),
		Kind:      codex.KindUserMessage,
		Text:      text,
		StartedAt: time.Now(),
	}
	if len(composerChips(draft)) > 0 {
		it.ComposerText = draft
	}
	for _, path := range images {
		it.Inputs = append(it.Inputs, codex.UserPart{Type: "localImage", Path: path})
	}
	a.upsert(s, it)
	s.list.ScrollToEnd()
}

func (a *App) upsert(s *Session, it *codex.Item) {
	if it == nil || it.ID == "" {
		return
	}
	if old, ok := s.index[it.ID]; ok {
		if it.TurnID == "" {
			it.TurnID = old.TurnID
		}
		if len(it.AsyncQuestions) == 0 {
			it.AsyncQuestions = old.AsyncQuestions
		}
		if it.Output == "" {
			it.Output = old.Output
		}
		if old.Text == it.Text {
			it.ComposerText = old.ComposerText
		}
		*old = *it
		// The snapshot's text replaces what the deltas grew: let the old
		// buffer go, so a long reply is not kept twice, and the next delta
		// starts over from the snapshot's text.
		old.ResetStream()
		return
	}
	// The server's own copy of a message replaces the optimistic one.
	if it.Kind == codex.KindUserMessage && len(it.Replies) == 0 && !strings.HasPrefix(it.ID, "local-") {
		for i, existing := range s.Items {
			if strings.HasPrefix(existing.ID, "local-") {
				if existing.Text == it.Text {
					it.ComposerText = existing.ComposerText
				}
				s.Items = append(s.Items[:i], s.Items[i+1:]...)
				delete(s.index, existing.ID)
				break
			}
		}
	}
	s.index[it.ID] = it
	s.Items = append(s.Items, it)
}

func (a *App) interrupt() { a.interruptTurn(a.current) }

// interruptTurn stops the turn a conversation has in flight.
func (a *App) interruptTurn(s *Session) {
	cli := a.backendForSession(s)
	if s == nil || s.WriterBusy || !s.Active || s.Info.ID == "" || cli == nil {
		return
	}
	id, tid := s.Info.ID, s.TurnID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := cli.InterruptTurn(ctx, id, tid); err != nil {
			a.update(func() { a.setNotice("停止失败：" + err.Error()) })
		}
	}()
}

// archiveThread moves a thread to the Done group, or back out of it.
func (a *App) archiveThread(id string, archived bool) {
	s := a.sessions[id]
	cli := a.backendForSession(s)
	if s == nil || cli == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := cli.ArchiveThread(ctx, id, archived)
		a.update(func() {
			if err != nil {
				a.setNotice("归档失败：" + err.Error())
				return
			}
			if archived {
				a.markArchived(id)
				a.setNotice("已归档")
				return
			}
			a.markUnarchived(id)
			a.setNotice("已从归档移回")
		})
	}()
}

// markArchived puts a thread away, where 最近 keeps it.
func (a *App) markArchived(id string) {
	s := a.sessions[id]
	if s == nil {
		return
	}
	a.dropFromOrder(id)
	a.closeThreadTab(s)
	s.Info.Archived = true
	for _, info := range a.archived {
		if info.ID == id {
			return
		}
	}
	a.archived = append([]codex.SessionInfo{s.Info}, a.archived...)
	if a.current == s {
		a.newThread()
	}
}

// markUnarchived brings a thread back to the live list.
func (a *App) markUnarchived(id string) {
	s := a.sessions[id]
	if s == nil {
		return
	}
	s.Info.Archived = false
	for i, info := range a.archived {
		if info.ID == id {
			a.archived = append(a.archived[:i], a.archived[i+1:]...)
			break
		}
	}
	for _, v := range a.order {
		if v == id {
			return
		}
	}
	a.order = append([]string{id}, a.order...)
}

// renameThread names a thread, as the server's own automatic title does.
func (a *App) renameThread(id, name string) {
	s := a.sessions[id]
	cli := a.backendForSession(s)
	if s == nil || cli == nil || strings.TrimSpace(name) == "" {
		return
	}
	name = strings.TrimSpace(name)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := cli.SetThreadName(ctx, id, name)
		a.post(func() {
			if err != nil {
				a.setNotice("重命名失败：" + err.Error())
				return
			}
			s.Info.Name = name
			a.live.refreshThreads()
			a.setNotice("已重命名为 " + name)
		})
	}()
}

func (a *App) dropFromOrder(id string) {
	out := a.order[:0]
	for _, v := range a.order {
		if v != id {
			out = append(out, v)
		}
	}
	a.order = out
}

// debugLog is MYCODEX_DEBUG, read once: a streamed turn brings a
// notification per delta, and looking the variable up each time is a lock
// and a map trip in its way.
var debugLog = os.Getenv("MYCODEX_DEBUG") != ""

func (a *App) debugf(format string, args ...any) {
	if debugLog {
		fmt.Fprintf(os.Stderr, "[app] "+format+"\n", args...)
	}
}

func (a *App) onNotify(method string, params json.RawMessage) {
	if method == "thread/prediction/updated" {
		a.predictionUpdated(params)
		return
	}
	if debugLog {
		a.debugf("notify %s %s", method, truncateJSON(params))
	}
	var base struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
	}
	_ = json.Unmarshal(params, &base)
	s := a.session(base.ThreadID)
	turnID := base.TurnID
	if s != nil && turnID == "" {
		turnID = s.TurnID
	}
	// Most item events only change the transcript. Publish controls after
	// applying the entire event, and only for the visible conversation.
	turnChanged := false
	switch method {
	case "account/rateLimits/updated":
		var p struct {
			RateLimits codex.RateLimits `json:"rateLimits"`
		}
		if json.Unmarshal(params, &p) == nil {
			if p.RateLimits.Primary != nil {
				a.usage.Primary = p.RateLimits.Primary
			}
			if p.RateLimits.Secondary != nil {
				a.usage.Secondary = p.RateLimits.Secondary
			}
			a.usageErr = ""
			a.live.usage.refresh()
		}
		return
	case "turn/started":
		var p struct {
			Turn struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		_ = json.Unmarshal(params, &p)
		if s == nil {
			return
		}
		if a.current == s {
			a.dismissPrediction()
		}
		wasActive := s.Active
		s.Active = true
		s.Err = ""
		if p.Turn.ID != "" {
			if s.TurnID != p.Turn.ID {
				s.Plan, s.planOpen = nil, false
			}
			s.TurnID = p.Turn.ID
		}
		s.started = time.Now()
		if !wasActive {
			a.live.refreshThreads()
		}
		turnChanged = true
	case "turn/diff/updated":
		var p struct{ Diff *string }
		if s != nil && turnID != "" && json.Unmarshal(params, &p) == nil && p.Diff != nil {
			s.setTurnDiff(turnID, *p.Diff)
		}
	case "turn/completed":
		if s == nil {
			return
		}
		var p struct {
			Turn json.RawMessage `json:"turn"`
		}
		_ = json.Unmarshal(params, &p)
		turn, err := codex.ParseTurn(p.Turn)
		if err != nil || turn.ID == "" {
			return
		}
		wasCurrent := s.Active && s.TurnID == turn.ID
		if s.TurnID == "" || s.TurnID == turn.ID {
			if turn.Duration == 0 && !s.started.IsZero() {
				turn.Duration = time.Since(s.started)
			}
			s.Active = false
			s.TurnID = ""
			s.started = time.Time{}
			if turn.Error != "" {
				s.Err = turn.Error
			}
		}
		for _, item := range turn.Items {
			a.queueAsyncForm(s, item)
			if current := s.index[item.ID]; current == nil || !current.Complete {
				a.upsert(s, item)
			} else {
				if current.Phase == "" {
					current.Phase = item.Phase
				}
				if item.Kind == codex.KindFileChange && len(item.Changes) > 0 {
					current.Changes = item.Changes
					if item.Status != "" {
						current.Status = item.Status
					}
				}
				if len(item.AsyncQuestions) != 0 {
					current.AsyncQuestions = item.AsyncQuestions
				}
			}
		}
		s.finishTurn(turn.ID, turn.Status, turn.Duration)
		if wasCurrent && turn.Status == "completed" && turn.Error == "" {
			a.predictNext(s, turn.ID)
		}
		if root := a.workdir(); filepath.IsAbs(root) && inside(root, s.Info.CWD) {
			a.refreshWorkspaceFiles()
			a.refreshGit()
		}
		s.Info.UpdatedAt = time.Now()
		a.touch(s.Info.ID)
		a.live.refreshThreads()
		turnChanged = true
	case "agent/models":
		if s == nil || s.Info.Agent != string(agentapi.KindDeepSeek) {
			return
		}
		var p struct {
			Models        []codex.Model
			Model, Effort string
		}
		if json.Unmarshal(params, &p) == nil {
			s.sessionModels, s.sessionChoice = p.Models, engineChoice{Model: p.Model, Effort: p.Effort}
			if a.current == s && a.agent == agentapi.KindDeepSeek {
				a.models, a.model, a.effort = p.Models, p.Model, p.Effort
				a.live.turn.refresh()
			}
		}
		return
	case "agent/catalog":
		var p struct {
			ThreadID string        `json:"threadId"`
			Catalog  engineCatalog `json:"catalog"`
		}
		if json.Unmarshal(params, &p) == nil && p.ThreadID != "" {
			if a.catalogs == nil {
				a.catalogs = map[string]engineCatalog{}
			}
			a.catalogs[p.ThreadID] = p.Catalog
			a.live.suggestions.refresh()
			if a.settingsOpen {
				a.refresh()
			}
		}
		return
	case "item/started", "item/completed":
		var p struct {
			Item     json.RawMessage `json:"item"`
			ThreadID string          `json:"threadId"`
		}
		_ = json.Unmarshal(params, &p)
		if s == nil {
			s = a.session(p.ThreadID)
		}
		if s == nil {
			return
		}
		it := codex.ParseItem(p.Item)
		if it != nil {
			it.TurnID = turnID
			it.Complete = method == "item/completed"
		}
		a.upsert(s, it)
		if it != nil && it.Complete {
			if it.Kind == codex.KindCommand || it.Kind == codex.KindFileChange {
				a.refreshAgentChanges(s.Info.CWD, it)
			}
			a.queueAsyncForm(s, it)
			if len(it.AsyncQuestions) > 0 || it.Kind == codex.KindUserMessage {
				turnChanged = true
			}
			if it.Kind == codex.KindUserMessage {
				a.resolveAsyncReply(s, it.Text)
			}
		}
	case "item/agentMessage/delta":
		a.appendDelta(s, params, turnID, codex.KindAgentMessage, "agent")
		return
	case "item/plan/delta":
		a.appendDelta(s, params, turnID, codex.KindPlan, "plan")
		return
	case "item/commandExecution/outputDelta":
		a.appendDelta(s, params, turnID, codex.KindCommand, "output")
		return
	case "item/mcpToolCall/progress":
		var p struct {
			ItemID  string `json:"itemId"`
			Message string `json:"message"`
		}
		if s != nil && json.Unmarshal(params, &p) == nil && p.ItemID != "" {
			it, changed := a.itemFor(s, p.ItemID, turnID, codex.KindMCPTool)
			if !changed && it.Output == p.Message {
				return
			}
			it.Output = p.Message
		}
	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		var p struct {
			ItemID       string `json:"itemId"`
			Delta        string `json:"delta"`
			SummaryIndex int    `json:"summaryIndex"`
			ContentIndex int    `json:"contentIndex"`
		}
		if s == nil || json.Unmarshal(params, &p) != nil || p.ItemID == "" || p.SummaryIndex < 0 || p.ContentIndex < 0 {
			return
		}
		it, changed := a.itemFor(s, p.ItemID, turnID, codex.KindReasoning)
		if method == "item/reasoning/textDelta" {
			it.AppendDelta("reasoningText", p.Delta, p.ContentIndex)
		} else {
			it.AppendDelta("reasoning", p.Delta, p.SummaryIndex)
		}
		// Only the first event can change the waiting label. The trace
		// itself stays hidden until the activity or turn completes.
		if !changed && it.Kind == codex.KindReasoning && runningActivity(s, it) {
			return
		}
	case "item/reasoning/summaryPartAdded":
		// A new summary part begins; the next delta indexes it.
		return
	case "turn/plan/updated":
		var p struct {
			TurnID string               `json:"turnId"`
			Plan   []codex.TurnPlanStep `json:"plan"`
		}
		_ = json.Unmarshal(params, &p)
		if s == nil {
			return
		}
		s.Plan = p.Plan
		turnChanged = true
	case "thread/tokenUsage/updated":
		var p struct {
			TokenUsage struct {
				Total struct {
					InputTokens       int64 `json:"inputTokens"`
					CachedInputTokens int64 `json:"cachedInputTokens"`
					OutputTokens      int64 `json:"outputTokens"`
				} `json:"total"`
				ModelContextWindow int64 `json:"modelContextWindow"`
			} `json:"tokenUsage"`
		}
		_ = json.Unmarshal(params, &p)
		if s == nil {
			return
		}
		s.Usage = codex.TokenUsage{
			InputTokens:   p.TokenUsage.Total.InputTokens,
			CachedTokens:  p.TokenUsage.Total.CachedInputTokens,
			OutputTokens:  p.TokenUsage.Total.OutputTokens,
			ContextWindow: p.TokenUsage.ModelContextWindow,
		}
		return
	case "thread/name/updated":
		var p struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(params, &p)
		if s != nil && p.Name != "" && s.Info.Name != p.Name {
			s.Info.Name = p.Name
			a.live.refreshThreads()
		}
		return
	case "thread/archived":
		a.markArchived(base.ThreadID)
		a.refresh()
		return
	case "thread/unarchived":
		a.markUnarchived(base.ThreadID)
		a.live.refreshThreads()
		return
	case "error":
		var p struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			WillRetry bool `json:"willRetry"`
		}
		_ = json.Unmarshal(params, &p)
		if s != nil && p.Error.Message != "" && !p.WillRetry {
			s.Err = p.Error.Message
			s.Active = false
			a.live.refreshThreads()
			turnChanged = true
		}
	case "serverRequest/resolved":
		var p struct {
			RequestID json.Number `json:"requestId"`
		}
		_ = json.Unmarshal(params, &p)
		if id, err := p.RequestID.Int64(); err == nil {
			a.removeApproval(id)
			a.live.refreshTurn()
		}
		return
	default:
		return
	}
	if s != nil && s == a.current {
		if turnChanged {
			a.live.turn.refresh()
		}
		a.live.transcript.refresh()
	}
}

func (a *App) appendDelta(s *Session, params json.RawMessage, turnID string, kind codex.ItemKind, deltaType string) {
	if s == nil {
		return
	}
	var p struct {
		ItemID string `json:"itemId"`
		Delta  string `json:"delta"`
	}
	_ = json.Unmarshal(params, &p)
	it, changed := a.itemFor(s, p.ItemID, turnID, kind)
	// Once a reply is visible, feed its existing Markdown stream. The first
	// nonempty fragment still needs a row and may replace the waiting label.
	reply := (kind == codex.KindAgentMessage || kind == codex.KindPlan) && it.Kind == kind && !it.Complete
	streaming := reply && !changed && strings.TrimSpace(it.Text) != ""
	hasDetails := it.Command != "" || it.Output != ""
	it.AppendDelta(deltaType, p.Delta, 0)
	if s != a.current {
		return
	}
	// The first output may add a row or make a command expandable. After
	// that only an open details panel displays the incoming bytes.
	if kind == codex.KindCommand && it.Kind == kind && !changed && hasDetails {
		if s.output[it.ID] {
			a.live.commandOutput.refresh()
		}
		return
	}
	if streaming {
		a.live.reply.refresh()
	} else {
		// Don't queue an entrance for a reply arriving off screen.
		if reply && s.list.ListElement != nil && s.list.Valid() && s.list.shouldFollowEnd() {
			s.list.newReply = it
		}
		a.live.transcript.refresh()
	}
}

// itemFor also reports whether the item was added or assigned to a turn,
// either of which can change the transcript's row grouping.
func (a *App) itemFor(s *Session, id, turnID string, kind codex.ItemKind) (*codex.Item, bool) {
	if id == "" {
		id = "pending"
	}
	if it, ok := s.index[id]; ok {
		if it.TurnID == "" && turnID != "" {
			it.TurnID = turnID
			return it, true
		}
		return it, false
	}
	it := &codex.Item{ID: id, TurnID: turnID, Kind: kind, StartedAt: time.Now()}
	a.upsert(s, it)
	return it, true
}

// touch moves a thread to the top of the sidebar.
func truncateJSON(b []byte) string {
	s := string(b)
	if len(s) > 220 {
		return s[:220] + "…"
	}
	return s
}

func (a *App) touch(id string) {
	out := []string{id}
	for _, v := range a.order {
		if v != id {
			out = append(out, v)
		}
	}
	a.order = out
}

func (a *App) onRequestFrom(kind agentapi.Kind, req codex.ServerRequest) {
	backend := a.backends[kind]
	ap := &Approval{ReqID: req.ID, Raw: req.Params, cli: backend}
	var identity struct {
		ThreadID string `json:"threadId"`
	}
	_ = json.Unmarshal(req.Params, &identity)
	ap.ThreadID = identity.ThreadID
	switch req.Method {
	case "item/commandExecution/requestApproval":
		var p struct {
			Command            string          `json:"command"`
			CWD                string          `json:"cwd"`
			Reason             string          `json:"reason"`
			AvailableDecisions []string        `json:"availableDecisions"`
			ProposedExecpolicy json.RawMessage `json:"proposedExecpolicyAmendment"`
		}
		_ = json.Unmarshal(req.Params, &p)
		ap.Kind = "command"
		ap.Title = "运行命令"
		ap.Detail = p.Command
		ap.CWD = p.CWD
		ap.Reason = p.Reason
		// The server lists what it will accept: accept, acceptForSession,
		// decline, cancel, and the exec-policy variants we do not offer.
		for _, d := range p.AvailableDecisions {
			switch d {
			case "accept", "acceptForSession", "decline", "cancel":
				ap.Decisions = append(ap.Decisions, d)
			}
		}
		if len(ap.Decisions) == 0 {
			ap.Decisions = []string{"accept", "cancel"}
		}
	case "item/fileChange/requestApproval":
		var p struct {
			Reason             string   `json:"reason"`
			GrantRoot          string   `json:"grantRoot"`
			AvailableDecisions []string `json:"availableDecisions"`
		}
		_ = json.Unmarshal(req.Params, &p)
		ap.Kind = "fileChange"
		ap.Title = "修改文件"
		ap.Reason = p.Reason
		ap.Detail = p.GrantRoot
		if len(p.AvailableDecisions) > 0 {
			for _, d := range p.AvailableDecisions {
				switch d {
				case "accept", "acceptForSession", "decline", "cancel":
					ap.Decisions = append(ap.Decisions, d)
				}
			}
		}
		if len(ap.Decisions) == 0 {
			ap.Decisions = []string{"accept", "cancel"}
		}
	case "item/permissions/requestApproval":
		var p struct {
			Reason string `json:"reason"`
			CWD    string `json:"cwd"`
		}
		_ = json.Unmarshal(req.Params, &p)
		ap.Kind = "permissions"
		ap.Title = "请求额外权限"
		if kind == agentapi.KindDeepSeek {
			ap.Detail = p.Reason
		} else {
			ap.Reason = p.Reason
		}
		ap.CWD = p.CWD
		ap.Decisions = []string{"accept", "decline"}
	case "item/tool/requestUserInput":
		var p struct {
			Questions []InputQuestion `json:"questions"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || len(p.Questions) == 0 {
			if backend != nil {
				_ = backend.RespondError(req.ID, -32602, "missing questions")
			}
			return
		}
		ap.Kind = "userInput"
		ap.Title = "需要你的回答"
		ap.Questions = p.Questions
	case "mcpServer/elicitation/request":
		form, err := parseElicitation(req.Params)
		if err != nil {
			if backend != nil {
				_ = backend.RespondError(req.ID, -32602, err.Error())
			}
			return
		}
		ap.Kind, ap.Title, ap.Form = "elicitation", form.ServerName, form
	default:
		if backend != nil {
			if err := backend.RespondError(req.ID, -32601, "unsupported: "+req.Method); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
		}
		return
	}
	a.approvals = append(a.approvals, ap)
	a.live.refreshTurn()
}

func (a *App) removeApproval(id int64) {
	for i, ap := range a.approvals {
		if ap.ReqID == id {
			a.approvals = append(a.approvals[:i], a.approvals[i+1:]...)
			return
		}
	}
}

func (a *App) approvalFor(threadID string) *Approval {
	var async *Approval
	for _, ap := range a.approvals {
		if ap.ThreadID != "" && ap.ThreadID != threadID {
			continue
		}
		if ap.AsyncItem == "" {
			return ap
		}
		if async == nil {
			async = ap
		}
	}
	return async
}

func (a *App) answer(ap *Approval, value string) {
	if ap.AsyncItem != "" {
		a.answerAsyncForm(ap, value)
		return
	}
	cli := ap.cli
	if ap.Busy || cli == nil {
		return
	}
	var result any
	var replies []codex.UserReply
	var formAnswers map[string]map[string][]string
	switch ap.Kind {
	case "command", "fileChange":
		result = map[string]any{"decision": value}
	case "permissions":
		var p struct {
			Permissions json.RawMessage `json:"permissions"`
		}
		_ = json.Unmarshal(ap.Raw, &p)
		perms := json.RawMessage("{}")
		if value == "accept" && len(p.Permissions) != 0 {
			perms = p.Permissions
		}
		result = map[string]any{"permissions": perms, "scope": "turn"}
	case "userInput":
		formAnswers = questionAnswers(ap.Questions, value == "submit")
		result = map[string]any{"answers": formAnswers}
		for _, q := range ap.Questions {
			if answer, ok := formAnswers[q.ID]; ok {
				displayed := answer["answers"][0]
				if q.IsSecret {
					displayed = "••••••"
				}
				replies = append(replies, codex.UserReply{Question: formQuestionTitle(q.Question), Answer: displayed})
			}
		}
	case "elicitation":
		reply := map[string]any{"action": value}
		if value == "accept" {
			content, err := ap.Form.content()
			if err != nil {
				ap.Form.Error = err.Error()
				return
			}
			reply["content"] = content
			for _, field := range ap.Form.Fields {
				if answer, ok := content[field.ID]; ok {
					replies = append(replies, codex.UserReply{Question: field.Title, Answer: formReplyValue(answer)})
				}
			}
		}
		result = reply
	}
	if cli.Kind() == agentapi.KindClaude || cli.Kind() == agentapi.KindDeepSeek {
		// An approval goes across as a decision word: the Codex-shaped
		// payloads for permissions carry none, and a payload the engine
		// cannot read is a refusal. A question is different — its tool is
		// waiting for the answers — so those go back as themselves, and a
		// form left unanswered is a refusal.
		if ap.Kind == "userInput" && len(formAnswers) > 0 {
			result = map[string]any{"answers": formAnswers}
		} else {
			result = map[string]any{"decision": value}
			replies = nil
		}
	}
	s := a.session(ap.ThreadID)
	if ap.ThreadID == "" {
		s = a.current
	}
	turnID := ""
	if s != nil {
		turnID = s.TurnID
	}
	ap.Busy = true
	go func() {
		err := cli.Respond(ap.ReqID, result)
		a.post(func() {
			if err == nil {
				a.removeApproval(ap.ReqID)
				a.addFormReply(s, turnID, ap.ReqID, replies)
			} else {
				ap.Busy = false
				a.setNotice("提交失败：" + err.Error())
			}
			a.live.refreshTurn()
		})
	}()
}

func (a *App) setNotice(msg string) {
	a.notice = msg
	a.noticeAt = time.Now()
	a.live.notice.refresh()
	go func() {
		time.Sleep(3200 * time.Millisecond)
		a.post(func() {
			if time.Since(a.noticeAt) >= 3200*time.Millisecond {
				a.notice = ""
				a.live.notice.refresh()
			}
		})
	}()
}

func (a *App) initials() string {
	name := a.account.Email
	if i := strings.IndexByte(name, '@'); i > 0 {
		name = name[:i]
	}
	if name == "" {
		if u := os.Getenv("USER"); u != "" {
			name = u
		}
	}
	if name == "" {
		return "You"
	}
	return name
}

func (a *App) branch() string {
	if a.current != nil {
		return a.current.Info.Branch
	}
	for _, id := range a.order {
		if s := a.sessions[id]; s != nil && s.Info.CWD == a.cwd && s.Info.Branch != "" {
			return s.Info.Branch
		}
	}
	return ""
}

func (a *App) windowContent() {
	if p := a.prediction; p != nil && !a.canPredict(p.session) {
		a.dismissPrediction()
	}
	// The tokens are swapped in place before the frame builds, so every
	// component reads the palette of this mode without knowing about it.
	c := ui.Current()
	dark := a.darkAppearance()
	design.SetMode(dark)
	c.SetTheme(design.Theme())
	a.applyDrop()
	a.applyTreeDrop()
	if t := a.activeTab(); t != nil && t.Temp && t.dirty() {
		a.pinTab(a.tabIndex)
	}
	a.autoSaveTick()
	// The settings sheet owns the keyboard while it is up: Escape leaves
	// it, ⌘, opens it from anywhere and closes it again. Everything else
	// stands down, so a stray ⌘N does not start a task behind the sheet.
	// The branch card is the same, one Escape smaller.
	if a.imagePreview == nil {

		a.shortcut(0, ui.KeyEscape, func() {
			if a.gitQuick != nil {
				a.closeGitQuick()
				return
			}
			if a.settingsOpen {
				if a.settingsForm != nil {
					a.settingsForm = nil
					return
				}
				a.closeSettings()
				return
			}
			if a.treeEdit != nil {
				a.treeEdit = nil
				a.treeFocus.Focus()
			}
		})
		a.shortcut(primaryModifier(), ui.KeyComma, a.toggleSettings)
	}
	if a.imagePreview == nil && !a.settingsOpen && a.gitQuick == nil {
		a.shortcut(primaryModifier(), ui.KeyN, a.newThread)
		a.shortcut(primaryModifier(), ui.KeyB, func() { a.togglePanel(PanelExplorer) })
		a.shortcut(primaryModifier()|ui.Shift, ui.KeyF, func() { a.togglePanel(PanelSearch) })
		ui.Shortcut(ui.Ctrl, ui.KeyBackquote, a.toggleTerminal)
		ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyBackquote, a.toggleTerminal)
		a.shortcut(primaryModifier(), ui.KeyW, func() { a.closeTab(a.tabIndex) })
		// ⌘S writes the file of the tab on screen. The editor has no save
		// binding, so the key is the window's wherever a file is open, and
		// does nothing anywhere else.
		ui.Shortcut(primaryModifier(), ui.KeyS, a.saveActiveFile)
		// VSCode owns these two while the source editor has the keyboard:
		// ⌘K opens a chord (⌘K ⌘0 folds all), ⌘⇧L selects every match. A
		// window shortcut would claim the key before the editor saw it.
		// Everywhere else they stay the app's search and appearance toggle.
		if !a.codeEditorFocused() {
			ui.Shortcut(primaryModifier(), ui.KeyK, a.openSidebarSearch)
			a.shortcut(primaryModifier()|ui.Shift, ui.KeyL, a.toggleAppearance)
		}
		// The explorer's file shortcuts are the window's while its panel is
		// up and nothing else wants the key: a panel opened with ⌘B answers
		// ⌘C, ⌘X, ⌘V, ⌘⌫ and F2 without a click on a row first, as VSCode's
		// explorer does. The same handlers also sit on the tree itself, so a
		// row that has the keyboard takes them through the focus chain.
		if a.explorerKeysLive() {
			a.treeKeys(ui.Shortcut)
		}
		// The bar has no arrows any more; the two brackets still walk history.
		a.shortcut(primaryModifier(), ui.KeyBracketLeft, a.back)
		a.shortcut(primaryModifier(), ui.KeyBracketRight, a.forward)
	}

	// The sidebars share one backdrop. The rounded main surface below
	// masks the glass behind the editor, tabs and tool panels.
	backdrop := design.Page
	if c.Vibrancy().Peek() {
		// Let only a hint of the system material show through the sidebar color.
		backdrop = design.Page.Alpha(sidebarOpacity)
	}
	c.Root().Style(style.Background(backdrop))

	bar := c.TitleBar().Peek()
	if debugLog {
		a.mu.Lock()
		if !a.dbg {
			a.dbg = true

			size := c.Size().Peek()
			fmt.Fprintf(os.Stderr, "titlebar=%+v size=%vx%v zoom=%v\n", bar, size.Width, size.Height, ui.Untrack(c.Zoom))
		}
		a.mu.Unlock()
	}
	visible := a.sidebarWidth()
	// Resize the existing panes during a drag. Replacing the handle would
	// release the pointer before the final mouse event.
	sidebarWidth := ui.NewSignal(a.sideW)
	panelWidth := ui.NewSignal(a.panelW)
	windowWidth := c.Size().Peek().Width
	fold := a.sidebarFold()
	sidebarVisible := func() float32 { return sidebarWidth.Get() * (1 - fold) }
	panelVisible := func() float32 { return panelWidthFor(panelWidth.Get(), windowWidth-sidebarVisible()) }
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		// Keep the contents at their full width while sliding them out of
		// view. Reflowing the project list would wrap text on every frame.

		if visible > 0 {

			ui.Column().Key("sidebar").Style(style.Width(sidebarVisible), style.NoShrink(true), style.Height(style.Fill), style.Overflow(style.Clip)).Children(func() {
				a.sidebar(bar, sidebarWidth)
			})
		}
		// Both sidebars sit on the page background. Clip the tabs, editor,
		// terminal and tool panel together inside the shared rounded surface.
		leftRadius, leftBorder := float32(0), float32(0)
		if visible > 0 {
			leftRadius, leftBorder = design.RadiusWindow*(1-fold), 1
		}
		main := ui.Column().Key("main").Style(style.Width(0), style.Grow(1), style.Background(design.Surface),
			style.Radius(leftRadius, design.RadiusWindow, design.RadiusWindow, leftRadius),
			style.BorderWidth(0, 1, 0, leftBorder), style.BorderColor(design.Line), style.Overflow(style.Clip))
		main.Children(func() {
			a.live.tabs.show(func() { a.tabBar(bar) })
			ui.Row().Style(style.Grow(1), style.Align(style.Stretch)).Children(func() {
				content := ui.Column().Style(style.Width(0), style.Grow(1), style.Background(design.Surface))
				content.OnScroll(func(ev ui.ScrollEvent) bool { return a.blockCrossPaneScroll(scrollContent, ev) })
				content.Children(func() {
					ui.Column().Style(style.Grow(1)).Children(func() {
						if a.tabIndex >= 0 {
							a.tabContent()
							return
						}
						switch a.page {
						case PageChat:
							a.chat()
						default:
							a.home()
						}
					})
					// The terminal belongs to the window, not to one tab, so it
					// stays put while files and conversations change above it.
					a.live.terminal.show(func() {
						if a.termOpen {
							a.terminalDrawer()
						}
					})
				})
				a.sidePanel(panelVisible)
			})
		})
		a.railCard(bar)
		// The two dividers sit over the seams, last so they take the
		// pointer the panes would.
		a.dividers(bar, sidebarWidth, panelWidth, panelVisible)
		a.sidebarToggle(bar, sidebarWidth)
	})
	a.overlays()
}

// dividers are the handles that size the sidebar and the tool panel. They
// take no room: a 6 DIP band over the seam, and a 1 DIP accent line only
// under the pointer, so the flat column keeps its flat look.
func (a *App) dividers(bar ui.TitleBar, sidebar, panel *ui.Signal[float32], panelVisible func() float32) {

	if !a.collapsed && a.sidebarFold() == 0 {

		h := ui.Box().Style(style.Position(style.Absolute), style.Top(barHeight(bar)), style.Bottom(0), style.Left(func() float32 { return sidebar.Get() - 3 }), style.Width(6), style.Cursor(style.CursorResizeEW))
		a.dragWidth(h, sidebar, &a.sideW, 1, 190, 420)
	}

	if a.panel != PanelNone {

		h := ui.Box().Style(style.Position(style.Absolute), style.Top(barHeight(bar)), style.Bottom(0), style.Right(func() float32 { return railWidth + panelVisible()*a.panelOpen.Get() - 3 }), style.Width(6), style.Cursor(style.CursorResizeEW))
		// The panel grows as the pointer goes left.
		a.dragWidth(h, panel, &a.panelW, -1, 240, 560)
	}
}

// Keep the handle mounted until release so it keeps pointer capture.
func (a *App) dragWidth(h ui.Element, width *ui.Signal[float32], value *float32, sign, lo, hi float32) {
	var start, original float32
	var active bool
	h.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			active = true
			start, original = ev.Window.X, *value
		case ui.PointerMove:
			if active {
				width.Set(clampf(original+sign*(ev.Window.X-start), lo, hi))
			}
		case ui.PointerRelease, ui.PointerCancel:
			if active {
				active = false
				*value = width.Peek()
				if *value != original {
					a.saveState()
					a.refresh()
				}
			}
		}
	})
	h.Children(func() {
		ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Margin(10, 0), style.Background(design.Accent))
	})
	h.Style(style.Align(style.Center), style.Opacity(0), style.Hover(style.Opacity(1)), style.Pressed(style.Opacity(1)))
}

// clampf keeps v between lo and hi.
func clampf(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
