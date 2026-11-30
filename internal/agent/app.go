package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo"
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
	Info    codex.SessionInfo
	Items   []*codex.Item
	index   map[string]*codex.Item
	Active  bool
	TurnID  string
	Usage   codex.TokenUsage
	Plan    []codex.TurnPlanStep
	Err     string
	Loading bool

	started  time.Time
	thinking map[string]bool
	output   map[string]bool
	list     ui.ListState
	md       markdown.Options
	// mdDark is the mode md was built for; a switch rebuilds the theme.
	mdDark bool
}

// Attachment is a picture or file the next message carries.
type Attachment struct {
	Path  string
	Name  string
	Image bool
}

// Approval is a server request waiting for the user.
type Approval struct {
	ReqID     int64
	Kind      string // command | fileChange | permissions | userInput
	Title     string
	Detail    string
	Reason    string
	CWD       string
	Decisions []string // what the server accepts for a command or file change
	Choices   []string // the options of a question
	Questions []string // the ids of the questions, parallel to Choices
	Raw       json.RawMessage
}

// App is the window's state.
type App struct {
	win  *mygo.Window
	cli  *codex.Client
	conn Conn

	page Page
	cwd  string

	sessions map[string]*Session
	order    []string // recent thread ids, in sidebar order
	current  *Session

	archived []codex.SessionInfo
	models   []codex.Model
	account  codex.Account
	signedIn bool

	model  string
	effort string
	// themeMode is the appearance: "system", "light" or "dark".
	themeMode string

	// approvalPolicy and sandbox are the Codex permission modes the composer's
	// chips show: whether a command asks first, and what it may touch.
	approvalPolicy string
	sandbox        string

	// settingsOpen is the settings sheet over the window, settingsTab the
	// page of it on screen.
	settingsOpen bool
	settingsTab  int
	// autoSave is how a file's text gets back to disk — "off", "focus" or
	// "delay" — and autoSaveDelay the wait the delay is, in milliseconds.
	autoSave      string
	autoSaveDelay int
	// autoSaveSeen is the buffer version the last frame saw, autoSaveAt
	// when it last changed, and autoSaveFocus whether the editor held the
	// keyboard then: together they say when a save is due, in O(1) a
	// frame, without an edit callback the editor does not have.
	autoSaveSeen  uint64
	autoSaveAt    time.Time
	autoSaveFocus bool

	// attachments are the pictures and files waiting to go with the draft.
	attachments []Attachment

	draft     string
	search    string
	searching bool
	collapsed bool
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

	approval *Approval
	notice   string
	noticeAt time.Time

	errText string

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
	projectTabs map[string]projectTabs
	// pinned threads and projects rise to the top of their list; a removed
	// project stays out of the sidebar. All three survive a launch.
	pinned         map[string]bool
	pinnedProjects []string
	removed        map[string]bool
	// recentOpen unfolds 最近; recentArchived shows its archive too.
	recentOpen     bool
	recentArchived bool
	// sideW and panelW are the widths the two dividers were left at.
	sideW      float32
	panelW     float32
	resizing   bool
	widthDirty bool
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
	tabScroll   ui.ScrollState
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
	panel           Panel
	lastPanel       Panel
	treeRoot        string
	tree            map[string][]workspace.Entry
	treeErr         map[string]string
	treeBusy        map[string]bool
	expanded        map[string]bool
	findQuery       string
	findOpts        workspace.SearchOptions
	findRes         workspace.Result
	findBusy        bool
	findSeq         int
	findFolded      map[string]bool
	findFiltersOpen bool
	findReplace     string
	findReplaceOpen bool
	git             workspace.Status
	gitBusy         bool
	gitPending      bool
	gitRemoteBusy   bool
	gitMarks        map[string]workspace.Change
	gitLog          []workspace.CommitEntry
	gitHistoryOpen  bool
	gitFolded       map[gitGroup]bool
	gitQuick        *gitQuick
	gitQuickOpen    bool
	// branchAnchor is the branch row the picker drops down from; the row
	// is rebuilt every frame, so this is this frame's.
	branchAnchor ui.Element
	branches     []string
	// remotes is what the picker adds under the local branches: the
	// remote-tracking refs, "origin/main" and the like, which switching to
	// brings down as a local branch.
	remotes     []string
	commitDraft string
	// findFocus asks the replacement field to take the keyboard once, in
	// the frame the chevron unfolds it.
	findFocus bool
	// selPath is the tree row the pointer last chose, and treeEdit the row
	// being named in place.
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
		expanded:       map[string]bool{},
		gitMarks:       map[string]workspace.Change{},
		fileScroll:     map[string]*ui.ScrollState{},
		gitHistoryOpen: true,
		treeOpen:       true,
		showHidden:     true,
		findFolded:     map[string]bool{},
		tabIndex:       -1,
		termHeight:     termDefaultHeight,
		projectTabs:    map[string]projectTabs{},
		pinned:         map[string]bool{},
		removed:        map[string]bool{},
		sideW:          244,
		panelW:         306,
	}
	st := loadState()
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
	if st.Model != "" {
		app.model = st.Model
	}
	if st.Effort != "" {
		app.effort = st.Effort
	}
	if st.Approval != "" {
		app.approvalPolicy = st.Approval
	}
	if st.Sandbox != "" {
		app.sandbox = st.Sandbox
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
		app.draft = "@" + m + " "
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
		a.saveState()
		flushState()
		a.mu.Lock()
		a.closed = true
		cli := a.cli
		a.mu.Unlock()
		if cli != nil {
			_ = cli.Close()
		}
	})
	// Quitting with unsaved files asks first, the way an editor does:
	// save them all, drop them, or keep the window open. The quit is held
	// once and repeated behind the answer.
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) { a.quitWithUnsaved(e) })
	mygo.App.WhenReady(func() {
		a.mu.Lock()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:           "Yaha Code",
			Width:           1180,
			Height:          820,
			MinWidth:        960,
			MinHeight:       560,
			BackgroundColor: design.WindowBackground(a.darkAppearance()),
			StateKey:        "main",
			TitleBarStyle:   mygo.TitleBarHidden,
			Content:         ui.View(a.view),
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
		a.connect()
		go capture(win)
		// Following the system means following it while the app runs too.
		mygo.Theme.OnUpdated(func() {
			if a.themeMode != "system" {
				return
			}
			a.update(func() { a.syncChrome() })
		})
	})
	return mygo.App.Run()
}

// connect starts the app-server, loads the account's threads and models, and
// publishes everything to the window on the UI thread.
func (a *App) connect() {
	go func() {
		cli, err := codex.Start(codex.Options{Dir: a.cwd})
		if err != nil {
			a.update(func() {
				a.conn = ConnFailed
				a.errText = err.Error()
			})
			return
		}
		a.mu.Lock()
		a.cli = cli
		a.mu.Unlock()
		cli.Log = func(s string) { fmt.Fprintln(os.Stderr, s) }
		cli.Notify = func(method string, params json.RawMessage) {
			a.update(func() { a.onNotify(method, params) })
		}
		cli.Request = func(req codex.ServerRequest) {
			a.update(func() { a.onRequest(req) })
		}

		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		if _, err := cli.Initialize(ctx, codex.ClientInfo{Name: "yaha_code", Title: "Yaha Code"}); err != nil {
			a.update(func() {
				a.conn = ConnFailed
				a.errText = err.Error()
			})
			return
		}
		live, err := cli.ListThreads(ctx, false, 80)
		if err != nil {
			fmt.Fprintln(os.Stderr, "list threads:", err)
		}
		archived, _ := cli.ListThreads(ctx, true, 40)
		models, _ := cli.ListModels(ctx)
		account, signedIn, _ := cli.ReadAccount(ctx)
		cfg, _ := cli.ReadConfig(ctx)

		a.update(func() {
			a.conn = ConnReady
			a.models = models
			a.account, a.signedIn = account, signedIn
			if cfg.Model != "" {
				a.model = cfg.Model
			} else {
				for _, m := range models {
					if m.IsDefault {
						a.model = m.Model
					}
				}
			}
			if cfg.ReasoningEffort != "" {
				a.effort = cfg.ReasoningEffort
			}
			if cfg.CWD != "" && !a.cwdChosen {
				a.cwd = cfg.CWD
			}
			for _, s := range live {
				a.ensureSession(s)
				a.order = append(a.order, s.ID)
			}
			a.archived = archived
			// The project comes back with the strip it was left with; only a
			// project that never had one falls back to the last conversation.
			// restoreTabs clears lastThread, so keep it for the fallback.
			last := a.lastThread
			_, hadTabs := a.projectTabs[projectKey(a.cwd)]
			a.restoreTabs(projectKey(a.cwd))
			if a.startupPrompt == "" && !hadTabs && last != "" {
				if _, ok := a.sessions[last]; ok {
					a.openThread(last)
				}
			}
			if a.findQuery != "" {
				a.runFind()
			}
			if a.startupFile != "" {
				path := a.startupFile
				a.startupFile = ""
				a.openFileTab(a.absPath(path), 0)
			}
			// A panel restored from the last session loads its contents.
			a.syncPanel()
			// So does the drawer: a terminal left open comes back with a
			// shell in it, not an empty frame, and takes the keyboard
			// unless something else was asked for.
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

// update runs fn on the UI thread if the window is still alive.
func (a *App) update(fn func()) {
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
		return s
	}
	s := &Session{
		Info:     info,
		index:    map[string]*codex.Item{},
		thinking: map[string]bool{},
		output:   map[string]bool{},
	}
	s.list.FollowEnd = true
	s.list.FollowAnimation = &ui.Smooth
	s.list.Key = func(i int) any { return s.Items[i].ID }
	a.sessions[info.ID] = s
	return s
}

func (a *App) session(id string) *Session { return a.sessions[id] }

// newThread resets the main pane to an empty conversation.
func (a *App) newThread() {
	a.current = nil
	a.lastThread = ""
	a.tabIndex = -1
	a.saveState()
	a.page = PageHome
	a.draft = ""
	a.approval = nil
	a.pushHist("")
	a.syncWorkspace()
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
		a.approval = nil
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
		a.approval = nil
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
	a.current = s
	a.lastThread = id
	a.saveState()
	a.page = PageChat
	a.approval = nil
	a.pushHist(id)
	a.threadTab(s)
}

// loadThread fetches a thread's turns and fills the transcript.
func (a *App) loadThread(s *Session) {
	if s.Loading || a.cli == nil {
		return
	}
	s.Loading = true
	id := s.Info.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		info, turns, err := a.cli.ResumeThread(ctx, id, codex.ResumeOptions{})
		a.update(func() {
			s.Loading = false
			if err != nil {
				s.Err = err.Error()
				return
			}
			if info.ID != "" {
				s.Info = info
			}
			for _, t := range turns {
				for _, it := range t.Items {
					a.upsert(s, it)
				}
				if t.Status == "inProgress" {
					s.Active = true
					s.TurnID = t.ID
				}
			}
			s.list.ScrollToEnd()
		})
	}()
}

// pickFolder asks the system for a folder and moves the whole page to it.
func (a *App) pickFolder() {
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
		a.update(func() { a.switchWorkspace(paths[0]) })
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
		a.newThread()
		return
	}
	a.openProject(path)
	a.setNotice("项目：" + filepath.Base(path))
}

// syncWorkspace drops what belonged to the last folder when the page moves
// to another one, and loads what the open panel needs.
func (a *App) syncWorkspace() {
	root := a.workdir()
	if root == a.treeRoot {
		return
	}
	a.treeRoot = root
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
	a.closeDiffTabs()
	switch a.panel {
	case PanelExplorer:
		a.ensureTree(root)
		a.ensureExpanded()
		a.refreshGit()
	case PanelGit:
		a.refreshGit()
	}
	// The shells belong to the project too: entering another folder restarts
	// them there rather than leaving them in the one just left.
	for _, t := range a.terms {
		if t.Dir == root {
			continue
		}
		t.Lines = nil
		if a.termOpen {
			a.startTerm(t, root)
		} else if t.Term != nil {
			t.Term.Close()
			t.Term = nil
		}
	}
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

// workspaceMenu is the folder menu the breadcrumb and the composer share.
func (a *App) workspaceMenu(e ui.Element) {
	e.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("选择文件夹…").Chosen() {
			a.pickFolder()
		}
		m.Separator()
		for _, dir := range a.recentDirs() {
			d := dir
			item := m.Item(filepath.Base(d)).Radio(d == a.workdir())
			item.Subtitle(shortPath(filepath.Dir(d)))
			if item.Chosen() {
				a.switchWorkspace(d)
			}
		}
		m.Separator()
		if m.Item("在 Finder 中打开").Chosen() {
			a.revealInFinder(a.workdir())
		}
	})
}

// send sends the composer's text: it starts a thread the first time.
func (a *App) send() {
	text := strings.TrimSpace(a.draft)
	images := a.attachmentImages()
	if text == "" && len(images) == 0 || a.cli == nil {
		return
	}
	// Files that are not pictures travel as mentions, which the agent reads
	// as paths to open.
	text += a.attachmentNotes()
	a.draft = ""
	a.clearAttachments()
	s := a.current
	if s == nil {
		s = a.ensureSession(codex.SessionInfo{CWD: a.cwd, UpdatedAt: time.Now()})
		s.Info.ID = ""
		a.current = s
		a.page = PageChat
		a.threadTab(s)
		go a.startAndSend(s, text, images)
		return
	}
	if s.Active {
		// Steer the turn in flight instead of queueing a new one.
		a.appendLocalUser(s, text)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			err := a.cli.SteerTurn(ctx, s.Info.ID, s.TurnID, text)
			if err != nil {
				a.update(func() { s.Err = err.Error() })
			}
		}()
		return
	}
	a.appendLocalUser(s, text)
	go a.startTurn(s, text, images)
}

func (a *App) startAndSend(s *Session, text string, images []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	info, err := a.cli.StartThread(ctx, codex.ThreadOptions{
		CWD:      a.cwd,
		Model:    a.model,
		Effort:   a.effort,
		Sandbox:  a.sandbox,
		Approval: a.approvalPolicy,
	})
	if err != nil {
		a.update(func() { s.Err = err.Error(); s.Loading = false })
		return
	}
	a.debugf("thread started id=%s cwd=%s", info.ID, info.CWD)
	a.update(func() {
		old := s.Info
		info.Preview = text
		if old.Name != "" && info.Name == "" {
			info.Name = old.Name
		}
		s.Info = info
		s.Loading = false
		a.sessions[info.ID] = s
		a.order = append([]string{info.ID}, a.order...)
		a.appendLocalUser(s, text)
	})
	a.startTurn(s, text, images)
}

func (a *App) startTurn(s *Session, text string, images []string) {
	if s.Info.ID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	s.Active = true
	s.Err = ""
	s.started = time.Now()
	id, err := a.cli.StartTurn(ctx, s.Info.ID, text, codex.TurnOptions{
		Model:    a.model,
		Effort:   a.effort,
		Approval: a.approvalPolicy,
		Images:   images,
	})
	a.debugf("turn start id=%s err=%v", id, err)
	a.update(func() {
		if err != nil {
			s.Active = false
			s.Err = err.Error()
			return
		}
		s.TurnID = id
	})
}

func (a *App) appendLocalUser(s *Session, text string) {
	a.reqSeq++
	it := &codex.Item{
		ID:        fmt.Sprintf("local-%d", a.reqSeq),
		Kind:      codex.KindUserMessage,
		Text:      text,
		StartedAt: time.Now(),
	}
	a.upsert(s, it)
	s.list.ScrollToEnd()
}

func (a *App) upsert(s *Session, it *codex.Item) {
	if it == nil || it.ID == "" {
		return
	}
	if old, ok := s.index[it.ID]; ok {
		*old = *it
		return
	}
	// The server's own copy of a message replaces the optimistic one.
	if it.Kind == codex.KindUserMessage {
		for i, existing := range s.Items {
			if strings.HasPrefix(existing.ID, "local-") {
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
	if s == nil || !s.Active || s.Info.ID == "" || a.cli == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = a.cli.InterruptTurn(ctx, s.Info.ID, s.TurnID)
	}()
}

// archiveThread moves a thread to the Done group, or back out of it.
func (a *App) archiveThread(id string, archived bool) {
	s := a.sessions[id]
	if s == nil || a.cli == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := a.cli.ArchiveThread(ctx, id, archived)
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
	if s == nil || a.cli == nil || strings.TrimSpace(name) == "" {
		return
	}
	name = strings.TrimSpace(name)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := a.cli.SetThreadName(ctx, id, name)
		a.update(func() {
			if err != nil {
				a.setNotice("重命名失败：" + err.Error())
				return
			}
			s.Info.Name = name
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

func (a *App) debugf(format string, args ...any) {
	if os.Getenv("MYCODEX_DEBUG") != "" {
		fmt.Fprintf(os.Stderr, "[app] "+format+"\n", args...)
	}
}

func (a *App) onNotify(method string, params json.RawMessage) {
	a.debugf("notify %s %s", method, truncateJSON(params))
	var base struct {
		ThreadID string `json:"threadId"`
	}
	_ = json.Unmarshal(params, &base)
	s := a.session(base.ThreadID)
	switch method {
	case "thread/started":
		var p struct {
			Thread struct {
				ID      string  `json:"id"`
				Preview string  `json:"preview"`
				Name    *string `json:"name"`
			} `json:"thread"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Thread.ID != "" {
			if a.current != nil && a.current.Info.ID == "" {
				a.current.Info.ID = p.Thread.ID
			}
		}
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
		s.Active = true
		s.Err = ""
		if p.Turn.ID != "" {
			s.TurnID = p.Turn.ID
		}
		s.started = time.Now()
	case "turn/completed":
		var p struct {
			Turn struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"turn"`
		}
		_ = json.Unmarshal(params, &p)
		if s == nil {
			return
		}
		s.Active = false
		s.TurnID = ""
		if p.Turn.Error != nil && p.Turn.Error.Message != "" {
			s.Err = p.Turn.Error.Message
		}
		s.Info.UpdatedAt = time.Now()
		a.touch(s.Info.ID)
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
		if it != nil && method == "item/started" {
			it.Complete = false
		}
		a.upsert(s, it)
		if s == a.current {
			s.list.ScrollToEnd()
		}
	case "item/agentMessage/delta":
		a.appendDelta(s, params, "agent")
	case "item/plan/delta":
		a.appendDelta(s, params, "plan")
	case "item/commandExecution/outputDelta":
		a.appendDelta(s, params, "output")
	case "item/reasoning/summaryTextDelta":
		var p struct {
			ItemID       string `json:"itemId"`
			Delta        string `json:"delta"`
			SummaryIndex int    `json:"summaryIndex"`
		}
		_ = json.Unmarshal(params, &p)
		if s == nil {
			return
		}
		it := a.itemFor(s, p.ItemID, codex.KindReasoning)
		it.AppendDelta("reasoning", p.Delta, p.SummaryIndex)
	case "item/reasoning/summaryPartAdded":
		// A new summary part begins; the next delta indexes it.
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
		if len(p.Plan) > 0 {
			it := a.itemFor(s, "plan:"+p.TurnID, codex.KindPlan)
			it.Plan = p.Plan
		}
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
	case "thread/name/updated":
		var p struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(params, &p)
		if s != nil && p.Name != "" {
			s.Info.Name = p.Name
		}
	case "thread/archived":
		a.markArchived(base.ThreadID)
	case "thread/unarchived":
		a.markUnarchived(base.ThreadID)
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
		}
	case "serverRequest/resolved":
		var p struct {
			RequestID json.Number `json:"requestId"`
		}
		_ = json.Unmarshal(params, &p)
		if a.approval != nil {
			if id, err := p.RequestID.Int64(); err == nil && id == a.approval.ReqID {
				a.approval = nil
			}
		}
	}
}

func (a *App) appendDelta(s *Session, params json.RawMessage, kind string) {
	if s == nil {
		return
	}
	var p struct {
		ItemID string `json:"itemId"`
		Delta  string `json:"delta"`
	}
	_ = json.Unmarshal(params, &p)
	it := a.itemFor(s, p.ItemID, codex.KindAgentMessage)
	it.AppendDelta(kind, p.Delta, 0)
}

func (a *App) itemFor(s *Session, id string, kind codex.ItemKind) *codex.Item {
	if id == "" {
		id = "pending"
	}
	if it, ok := s.index[id]; ok {
		return it
	}
	it := &codex.Item{ID: id, Kind: kind, StartedAt: time.Now()}
	a.upsert(s, it)
	return it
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

func (a *App) onRequest(req codex.ServerRequest) {
	ap := &Approval{ReqID: req.ID, Raw: req.Params}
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
		ap.Reason = p.Reason
		ap.CWD = p.CWD
		ap.Decisions = []string{"accept", "decline"}
	case "item/tool/requestUserInput":
		var p struct {
			Questions []struct {
				ID       string `json:"id"`
				Header   string `json:"header"`
				Question string `json:"question"`
				Options  []struct {
					Label       string `json:"label"`
					Description string `json:"description"`
				} `json:"options"`
			} `json:"questions"`
		}
		_ = json.Unmarshal(req.Params, &p)
		ap.Kind = "userInput"
		ap.Title = "需要你的选择"
		if len(p.Questions) > 0 {
			q := p.Questions[0]
			if q.Header != "" {
				ap.Title = q.Header
			}
			ap.Detail = q.Question
			id := q.ID
			if id == "" {
				id = fmt.Sprint(0)
			}
			for _, o := range q.Options {
				ap.Choices = append(ap.Choices, o.Label)
				ap.Questions = append(ap.Questions, id)
			}
			if len(ap.Choices) == 0 {
				ap.Choices = []string{"继续"}
				ap.Questions = []string{id}
			}
		}
	default:
		if err := a.cli.RespondError(req.ID, -32601, "unsupported: "+req.Method); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		return
	}
	a.approval = ap
}

// answer replies to the request on screen. Command and file change approvals
// take an object with a decision; a question takes the answers by question id.
func (a *App) answer(value string) {
	ap := a.approval
	if ap == nil || a.cli == nil {
		return
	}
	a.approval = nil
	question := ""
	if ap.Kind == "userInput" {
		for i, choice := range ap.Choices {
			if choice == value && i < len(ap.Questions) {
				question = ap.Questions[i]
				break
			}
		}
		if question == "" {
			if len(ap.Questions) > 0 {
				question = ap.Questions[0]
			} else {
				question = "0"
			}
		}
	}
	go func() {
		var err error
		switch ap.Kind {
		case "command", "fileChange":
			err = a.cli.Respond(ap.ReqID, map[string]any{"decision": value})
		case "permissions":
			var p struct {
				Permissions json.RawMessage `json:"permissions"`
			}
			_ = json.Unmarshal(ap.Raw, &p)
			if value == "accept" {
				err = a.cli.Respond(ap.ReqID, map[string]any{
					"permissions": p.Permissions,
					"scope":       "turn",
				})
			} else {
				err = a.cli.Respond(ap.ReqID, map[string]any{"permissions": nil, "scope": "turn"})
			}
		case "userInput":
			err = a.cli.Respond(ap.ReqID, map[string]any{
				"answers": map[string]any{
					question: map[string]any{"answers": []string{value}},
				},
			})
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "respond:", err)
			a.update(func() { a.setNotice("回应审批失败：" + err.Error()) })
		}
	}()
}

func (a *App) setNotice(msg string) {
	a.notice = msg
	a.noticeAt = time.Now()
	go func() {
		time.Sleep(3200 * time.Millisecond)
		a.update(func() {
			if time.Since(a.noticeAt) >= 3200*time.Millisecond {
				a.notice = ""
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

// greetingName is the short name in "Let's cook, JJ".
func (a *App) greetingName() string {
	name := os.Getenv("USER")
	if len(name) == 0 || len(name) > 4 {
		name = a.account.Email
		if i := strings.IndexByte(name, '@'); i > 0 {
			name = name[:i]
		}
	}
	if name == "" {
		return "there"
	}
	if len(name) <= 3 {
		return strings.ToUpper(name)
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func (a *App) projectName() string {
	if a.current != nil && a.current.Info.CWD != "" {
		return filepath.Base(a.current.Info.CWD)
	}
	if a.cwd != "" {
		return filepath.Base(a.cwd)
	}
	return "No folder"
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

func (a *App) view(c *ui.Context) {
	// The tokens are swapped in place before the frame builds, so every
	// component reads the palette of this mode without knowing about it.
	dark := a.darkAppearance()
	design.SetMode(dark)
	c.SetTheme(design.Theme())
	a.applyDrop()
	a.applyTreeDrop()
	a.autoSaveTick()
	// The settings sheet owns the keyboard while it is up: Escape leaves
	// it, ⌘, opens it from anywhere and closes it again. Everything else
	// stands down, so a stray ⌘N does not start a task behind the sheet.
	// The branch card is the same, one Escape smaller.
	c.OnShortcut(0, ui.KeyEscape, func() {
		if a.gitQuick != nil {
			a.closeGitQuick()
			return
		}
		if a.settingsOpen {
			a.closeSettings()
		}
	})
	c.OnShortcut(ui.Cmd, ui.KeyComma, a.toggleSettings)
	if !a.settingsOpen && a.gitQuick == nil {
		c.OnShortcut(ui.Cmd, ui.KeyN, a.newThread)
		c.OnShortcut(ui.Cmd, ui.KeyB, func() { a.togglePanel(PanelExplorer) })
		c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyF, func() { a.togglePanel(PanelSearch) })
		c.OnShortcut(ui.Cmd, ui.KeyJ, a.toggleTerminal)
		c.OnShortcut(ui.Cmd, ui.KeyW, func() { a.closeTab(a.tabIndex) })
		// ⌘S writes the file of the tab on screen. The editor has no save
		// binding, so the key is the window's wherever a file is open, and
		// does nothing anywhere else.
		c.OnShortcut(ui.Cmd, ui.KeyS, a.saveActiveFile)
		// VSCode owns these two while the source editor has the keyboard:
		// ⌘K opens a chord (⌘K ⌘0 folds all), ⌘⇧L selects every match. A
		// window shortcut would claim the key before the editor saw it.
		// Everywhere else they stay the app's search and appearance toggle.
		if !a.codeEditorFocused() {
			c.OnShortcut(ui.Cmd, ui.KeyK, func() { a.searching = true })
			c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyL, a.toggleAppearance)
		}
		// The explorer's file shortcuts are the window's while its panel is
		// up and nothing else wants the key: a panel opened with ⌘B answers
		// ⌘C, ⌘X, ⌘V, ⌘⌫ and F2 without a click on a row first, as VSCode's
		// explorer does. The same handlers also sit on the tree itself, so a
		// row that has the keyboard takes them through the focus chain.
		if a.explorerKeysLive(c) {
			a.treeKeys(func(mods ui.Modifiers, key ui.Key, fn func()) {
				c.OnShortcut(mods, key, fn)
			})
		}
		// The bar has no arrows any more; the two brackets still walk history.
		c.OnShortcut(ui.Cmd, ui.KeyBracketLeft, a.back)
		c.OnShortcut(ui.Cmd, ui.KeyBracketRight, a.forward)
	}
	if c.Vibrancy() {
		c.Root().Background(design.Surface)
	}
	bar := c.TitleBar()
	if os.Getenv("MYCODEX_DEBUG") != "" {
		a.mu.Lock()
		if !a.dbg {
			a.dbg = true
			w, h := c.Size()
			fmt.Fprintf(os.Stderr, "titlebar=%+v size=%vx%v zoom=%v\n", bar, w, h, c.Zoom())
		}
		a.mu.Unlock()
	}
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(design.Surface).Children(func() {
		if !a.collapsed {
			a.sidebar(c, bar)
		}
		// The tab strip is the window's bar: it runs from the sidebar to
		// the window's right edge, over the tool panel, so tabs have the
		// whole width and the panel starts under them.
		ui.Column(c).Grow(1).Children(func() {
			a.tabBar(c, bar)
			ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
				content := ui.Column(c).Grow(1)
				// Beautiful UI's striped page ground shows through wherever a
				// surface is not painted: the home screen and the panel gutters.
				kit.Striped(content)
				content.Children(func() {
					ui.Column(c).Grow(1).Children(func() {
						if a.tabIndex >= 0 {
							a.tabContent(c)
							return
						}
						switch a.page {
						case PageChat:
							a.chat(c)
						default:
							a.home(c)
						}
					})
					// The terminal belongs to the window, not to one tab, so it
					// stays put while files and conversations change above it.
					if a.termOpen {
						a.terminalDrawer(c)
					}
				})
				a.sidePanels(c)
			})
		})
		// The two dividers sit over the seams, last so they take the
		// pointer the panes would.
		a.dividers(c, bar)
	})
	a.overlays(c)
}

// dividers are the handles that size the sidebar and the tool panel. They
// take no room: a 6 DIP band over the seam, and a 1 DIP accent line only
// under the pointer, so the flat column keeps its flat look.
func (a *App) dividers(c *ui.Context, bar ui.TitleBar) {
	held := false
	if !a.collapsed {
		h := ui.Box(c).Absolute().Top(barHeight(bar)).Bottom(0).
			Left(a.sideW - 3).Width(6).Cursor(ui.CursorResizeEW)
		if a.dragWidth(h, &a.sideW, 1, 190, 420) {
			held = true
		}
	}
	if a.panel != PanelNone {
		h := ui.Box(c).Absolute().Top(barHeight(bar)).Bottom(0).
			Right(a.sideWidth(c) - 3).Width(6).Cursor(ui.CursorResizeEW)
		// The panel grows as the pointer goes left.
		if a.dragWidth(h, &a.panelW, -1, 240, 560) {
			held = true
		}
	}
	// Both handles feed the one flag: the panes skip their size transition
	// while either is held, and the width is written once on release.
	a.resizing = held
	if !held && a.widthDirty {
		a.widthDirty = false
		a.saveState()
	}
}

// dragWidth lets a handle move one width, sign saying which way grows it,
// and reports whether that handle is the one being dragged.
func (a *App) dragWidth(h ui.Element, value *float32, sign, lo, hi float32) bool {
	dx, _, held := h.Dragged()
	if held {
		*value = clampf(*value+sign*dx, lo, hi)
		a.widthDirty = true
	}
	h.Draw(func(p *ui.Painter, r ui.Rect) {
		if held || h.Hovered() {
			p.Fill(ui.Rect{X: r.X + r.W/2 - 0.5, Y: r.Y + 10, W: 1, H: maxf(r.H-20, 0)},
				design.Accent, 0)
		}
	})
	return held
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
