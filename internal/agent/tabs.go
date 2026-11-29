package agent

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// TabKind is what a tab holds: a conversation, a file, a working-tree diff,
// or a commit's patch. They share one strip at the top of the page, so a
// file opens beside the conversation instead of replacing it.
type TabKind int

const (
	TabThread TabKind = iota
	TabFile
	TabDiff
	TabCommit
)

// Tab is one open tab.
type Tab struct {
	Kind TabKind
	// S is the conversation of a thread tab; every other kind is keyed by a
	// path or a commit.
	S      *Session
	Path   string // absolute path of a file, or the repository path of a diff
	SHA    string // commit hash
	Title  string // cached title for tabs that do not derive it
	Line   int    // line to reveal in a file
	Staged bool   // a diff of the index rather than the working tree
	// Preview renders a Markdown file instead of its source; Wrap folds long
	// lines in the viewer; Split shows a diff's two sides side by side.
	Preview bool
	Wrap    bool
	Split   bool

	// Ed is a file's source, the code editor's state kept across frames.
	Ed *editor.State
	// Diffs are the diff viewers of a change, or one of a commit's files;
	// Files are the patches they were made of.
	Diffs []*editor.DiffState
	Files []editor.FilePatch

	// Content for the kinds that load text off the UI thread.
	Loading bool
	Body    string
	Err     string
	Image   ui.ImageSource
}

// key identifies a tab, so opening the same thing twice focuses it.
func (t Tab) key() string {
	switch t.Kind {
	case TabThread:
		if t.S != nil && t.S.Info.ID != "" {
			return "thread:" + t.S.Info.ID
		}
		return fmt.Sprintf("thread:%p", t.S)
	case TabFile:
		return "file:" + t.Path
	case TabDiff:
		return fmt.Sprintf("diff:%s:%v", t.Path, t.Staged)
	default:
		return "commit:" + t.SHA
	}
}

// tabTitle is what the strip prints, which for a conversation is its name.
func (t Tab) tabTitle() string {
	switch t.Kind {
	case TabThread:
		if t.S == nil {
			return "新会话"
		}
		name := strings.TrimSpace(t.S.Info.DisplayName())
		if name == "" || name == "Untitled" {
			name = "新会话"
		}
		return name
	case TabFile:
		return filepath.Base(t.Path)
	case TabDiff:
		return filepath.Base(t.Path)
	default:
		if t.Title != "" {
			return t.Title
		}
		return shortSHA(t.SHA)
	}
}

func (t Tab) icon() *ui.SVG {
	switch t.Kind {
	case TabThread:
		return kit.Chat
	case TabFile:
		return kit.FileText
	case TabDiff:
		return kit.GitCompare
	default:
		return kit.GitCommit
	}
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// tabIndex returns where a tab is, or -1.
func (a *App) tabAt(key string) int {
	for i := range a.tabs {
		if a.tabs[i].key() == key {
			return i
		}
	}
	return -1
}

// activeTab is the tab on screen, or nil when the window shows a page.
func (a *App) activeTab() *Tab {
	if a.tabIndex < 0 || a.tabIndex >= len(a.tabs) {
		return nil
	}
	return &a.tabs[a.tabIndex]
}

// threadTab focuses the tab of a conversation, adding it when it is new.
func (a *App) threadTab(s *Session) {
	if s == nil {
		return
	}
	// A session that has no id yet is still the same tab once it gets one,
	// so it is found by its pointer first.
	for i := range a.tabs {
		if a.tabs[i].S == s {
			a.activateTab(i)
			return
		}
	}
	key := Tab{Kind: TabThread, S: s}.key()
	if i := a.tabAt(key); i >= 0 {
		a.tabs[i].S = s
		a.activateTab(i)
		return
	}
	a.tabs = append(a.tabs, Tab{Kind: TabThread, S: s})
	a.activateTab(len(a.tabs) - 1)
}

// openFileTab shows a file in the strip, revealing a line when one is given.
func (a *App) openFileTab(path string, line int) {
	if path == "" {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	key := Tab{Kind: TabFile, Path: path}.key()
	if i := a.tabAt(key); i >= 0 {
		if line > 0 && line != a.tabs[i].Line {
			a.tabs[i].Line = line
			a.revealLine(&a.tabs[i])
		}
		a.activateTab(i)
		return
	}
	a.tabs = append(a.tabs, Tab{Kind: TabFile, Path: path, Line: line, Loading: true, Wrap: true})
	a.activateTab(len(a.tabs) - 1)
}

// openDiffTab shows a changed file's patch beside the tree.
func (a *App) openDiffTab(ch workspace.Change, staged bool) {
	root := a.git.Root
	if root == "" {
		return
	}
	t := Tab{Kind: TabDiff, Path: ch.Path, Staged: staged, Loading: true, Wrap: true}
	key := t.key()
	if i := a.tabAt(key); i >= 0 {
		a.activateTab(i)
		return
	}
	a.tabs = append(a.tabs, t)
	a.activateTab(len(a.tabs) - 1)
}

// openCommitTab shows one commit's patch.
func (a *App) openCommitTab(entry workspace.CommitEntry) {
	t := Tab{Kind: TabCommit, SHA: entry.Hash, Title: entry.Subject, Loading: true,
		Body: entry.Author + " · " + relativeTime(entry.When)}
	key := t.key()
	if i := a.tabAt(key); i >= 0 {
		a.activateTab(i)
		return
	}
	a.tabs = append(a.tabs, t)
	a.activateTab(len(a.tabs) - 1)
}

// activateTab brings a tab on screen and makes sure it has what it shows.
func (a *App) activateTab(i int) {
	if i < 0 || i >= len(a.tabs) {
		return
	}
	a.tabIndex = i
	t := &a.tabs[i]
	switch t.Kind {
	case TabThread:
		a.current = t.S
		a.page = PageChat
		if t.S != nil {
			a.lastThread = t.S.Info.ID
			a.saveState()
			a.syncWorkspace()
			if len(t.S.Items) == 0 && !t.S.Loading {
				a.loadThread(t.S)
			}
		}
	case TabFile:
		a.page = PageChat
		if t.Loading {
			a.loadFile(t)
		}
	case TabDiff:
		a.page = PageChat
		if t.Loading {
			a.loadDiff(t)
		}
	case TabCommit:
		a.page = PageChat
		if t.Loading {
			a.loadCommit(t)
		}
	}
}

// closeTab closes one tab and picks the neighbour when it was on screen.
func (a *App) closeTab(i int) {
	if i < 0 || i >= len(a.tabs) {
		return
	}
	a.guardClick()
	was := i == a.tabIndex
	t := a.tabs[i]
	if t.Kind == TabThread && a.current == t.S {
		a.current = nil
	}
	if t.Kind == TabFile {
		delete(a.fileScroll, t.Path)
	}
	a.tabs = append(a.tabs[:i], a.tabs[i+1:]...)
	switch {
	case len(a.tabs) == 0:
		a.tabIndex = -1
		a.page = PageHome
	case !was:
		if i < a.tabIndex {
			a.tabIndex--
		}
	case i < len(a.tabs):
		a.activateTab(i)
	default:
		a.activateTab(len(a.tabs) - 1)
	}
}

func (a *App) closeOtherTabs() {
	if a.activeTab() == nil {
		return
	}
	keep := *a.activeTab()
	a.tabs = []Tab{keep}
	a.tabIndex = 0
	a.activateTab(0)
}

func (a *App) closeAllTabs() {
	a.tabs = nil
	a.tabIndex = -1
	a.current = nil
	a.page = PageHome
	a.saveState()
}

// closeTabsUnder closes the tabs of files inside a folder that went away.
func (a *App) closeTabsUnder(path string) {
	var kept []Tab
	changed := false
	for _, t := range a.tabs {
		if (t.Kind == TabFile || t.Kind == TabDiff) && (t.Path == path || strings.HasPrefix(t.Path, path+"/")) {
			changed = true
			continue
		}
		kept = append(kept, t)
	}
	if !changed {
		return
	}
	active := a.activeTab()
	a.tabs = kept
	if len(a.tabs) == 0 {
		a.tabIndex = -1
		a.page = PageHome
		return
	}
	if a.tabIndex >= len(a.tabs) {
		a.tabIndex = len(a.tabs) - 1
	}
	if active != nil {
		if i := a.tabAt(active.key()); i >= 0 {
			a.activateTab(i)
		} else {
			a.activateTab(min(a.tabIndex, len(a.tabs)-1))
		}
	}
}

// tabBar is the shared strip: conversations and files, in the order they
// were opened.
// tabBar is the window's top row: the open tabs, and the window's own
// controls at the right. There is no address bar above it; a tab already
// says where you are.
func (a *App) tabBar(c *ui.Context, bar ui.TitleBar) {
	row := ui.Row(c).Height(maxf(bar.Bottom, 34)+9).FillWidth().Background(design.Surface).
		BorderWidth(0, 0, 1, 0).BorderColor(design.Line).
		Padding(0, 10, 0, 8).Gap(6).AlignItems(ui.Center)
	row.DragWindow()
	row.Children(func() {
		if a.collapsed {
			kit.IconButton(c, kit.PanelLeft, "展开侧栏", a.toggleSidebar)
		}
		strip := ui.ScrollHorizontal(c).Grow(1).Height(32).Gap(3).AlignItems(ui.Center)
		strip.Children(func() {
			for i := range a.tabs {
				a.tabItem(c, i)
			}
			kit.IconButtonSized(c, kit.Plus, 26, 13, design.Ink3, "新会话  ⌘N", a.newThread)
		})
		if t := a.activeTab(); t != nil && t.Kind == TabThread && t.S != nil {
			switch {
			case t.S.Active:
				a.runningPill(c)
			case t.S.Usage.Total() > 0:
				ui.Textf(c, "%s tokens", t.S.Usage.String()).Font(design.Mono).
					FontSize(10).TextColor(design.Faint).SingleLine()
			}
		}
		kit.VRule(c, 16)
		appearance := kit.IconButtonSized(c, appearanceIcon(a.darkAppearance()), 26, 14,
			design.Ink3, "外观  ⇧⌘L", nil)
		a.appearanceMenu(appearance)
		grid := kit.IconButtonSized(c, kit.Files, 26, 14, design.Ink3, "资源管理器  ⌘B", func() {
			a.togglePanel(PanelExplorer)
		})
		if a.panel != PanelNone {
			grid.Background(design.Field)
		}
		term := kit.IconButtonSized(c, kit.Terminal, 26, 14, design.Ink3, "终端  ⌘J", a.toggleTerminal)
		if a.termOpen {
			term.Background(design.Field)
		}
		a.tabMenu(c)
	})
}

// runningPill says the open thread is working.
func (a *App) runningPill(c *ui.Context) {
	ui.Row(c).Gap(6).Height(24).PaddingX(9).Radius(design.RadiusPill).
		Background(design.AccentTint).AlignItems(ui.Center).Children(func() {
		kit.StatusDot(c, design.Accent, true)
		ui.Text(c, "运行中").FontSize(11).FontWeight(500).TextColor(design.AccentInk)
	})
}

// tabMenu is the "..." at the row's end: the tab actions, the working
// directory, and the settings page.
func (a *App) tabMenu(c *ui.Context) {
	btn := kit.IconButtonSized(c, kit.More, 26, 14, design.Ink3, "更多", nil)
	btn.PopoverMenu(func(m *ui.Menu) {
		if t := a.activeTab(); t != nil {
			if m.Item("关闭标签").Shortcut(ui.Cmd, ui.KeyW).Chosen() {
				a.closeTab(a.tabIndex)
			}
			if m.Item("关闭其他标签").Chosen() {
				a.closeOtherTabs()
			}
			if m.Item("关闭全部标签").Chosen() {
				a.closeAllTabs()
			}
			if (t.Kind == TabFile || t.Kind == TabDiff) && t.Path != "" {
				m.Separator()
				if m.Item("复制路径").Chosen() {
					a.copyToClipboard(t.Path, "已复制路径")
				}
				if m.Item("在 Finder 中显示").Chosen() {
					a.revealInFinder(a.absPath(t.Path))
				}
			}
			if t.Kind == TabThread {
				m.Separator()
				if m.Item("复制对话").Chosen() {
					a.copyTranscript()
				}
			}
			m.Separator()
		}
		if m.Item("切换工作目录…").Chosen() {
			a.pickFolder()
		}
		if m.Item("设置…").Shortcut(ui.Cmd, ui.KeyComma).Chosen() {
			a.showPage(PageCustomizations)
		}
	})
}

// tabItem is one tab: icon, name, and a close button on the active or
// hovered tab.
func (a *App) tabItem(c *ui.Context, i int) {
	t := a.tabs[i]
	active := i == a.tabIndex
	title := t.tabTitle()
	btn := ui.ButtonBase(c).Height(28).PaddingX(8).Gap(6).Radius(design.RadiusControl).
		Shrink(0).MaxWidth(210).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	if active {
		btn.Background(design.Surface).Border(1, design.Line)
		design.Shadow(btn, 1)
	} else {
		hoverSurface(btn, ui.Transparent, design.Hover, design.Hover2)
	}
	btn.Children(func() {
		color := design.Ink3
		ink := design.Ink2
		weight := 450
		if active {
			color, ink, weight = design.Accent, design.Ink, 600
		}
		switch {
		case t.Kind == TabThread && t.S != nil && t.S.Active:
			kit.StatusDot(c, design.Accent, true)
		case t.Kind == TabFile:
			ui.Image(c, kit.FileGlyph(filepath.Base(t.Path))).Size(14, 14).Shrink(0)
		default:
			ui.Icon(c, t.icon()).FontSize(12.5).TextColor(color)
		}
		ui.Text(c, title).FontSize(12).FontWeight(weight).TextColor(ink).
			SingleLine().Ellipsis("…").MaxWidth(150)
		if active || btn.Hovered() {
			kit.IconButtonSized(c, kit.X, 17, 8.5, design.Ink3, "关闭  ⌘W", func() {
				a.closeTab(i)
			})
		} else {
			ui.Box(c).Width(0).Height(1)
		}
	})
	btn.Label(title)
	btn.Tooltip(a.tabTip(t))
	btn.OnClick(func() {
		if a.clickGuarded() {
			return
		}
		a.activateTab(i)
	})
	if t.Kind == TabThread && t.S != nil {
		btn.PopoverMenu(func(m *ui.Menu) {
			if m.Item("关闭标签").Chosen() {
				a.closeTab(i)
			}
			if m.Item("关闭其他标签").Chosen() {
				a.activateTab(i)
				a.closeOtherTabs()
			}
			m.Separator()
			if m.Item("重命名会话").Chosen() {
				a.renaming = t.S.Info.ID
				a.renameDraft = t.S.Info.DisplayName()
			}
			if m.Item("复制会话 ID").Chosen() {
				if err := a.clipboard(t.S.Info.ID); err != nil {
					a.setNotice("复制失败：" + err.Error())
				} else {
					a.setNotice("已复制会话 ID")
				}
			}
		})
	}
}

func (a *App) tabTip(t Tab) string {
	switch t.Kind {
	case TabThread:
		if t.S != nil {
			return t.S.Info.DisplayName()
		}
	case TabFile:
		return a.fileRel(t.Path)
	case TabDiff:
		if t.Staged {
			return t.Path + " · 已暂存"
		}
		return t.Path + " · 未暂存"
	case TabCommit:
		return t.Title
	}
	return ""
}

// tabContent draws the tab on screen.
func (a *App) tabContent(c *ui.Context) {
	t := a.activeTab()
	if t == nil {
		a.home(c)
		return
	}
	switch t.Kind {
	case TabThread:
		a.chat(c)
	case TabFile:
		a.fileView(c, t)
	case TabDiff:
		a.diffTab(c, t)
	case TabCommit:
		a.commitTab(c, t)
	}
}

// absPath resolves a path against the working folder.
func (a *App) absPath(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(a.workdir(), path)
}

// tabPath is the absolute path a tab stands for: a diff's path is relative
// to the repository root, a file's to the folder it came from.
func (a *App) tabPath(t *Tab) string {
	if t.Kind == TabDiff && a.git.Root != "" {
		return filepath.Join(a.git.Root, t.Path)
	}
	return a.absPath(t.Path)
}

// closeThreadTab closes the tab of a conversation, as when it is archived.
func (a *App) closeThreadTab(s *Session) {
	if s == nil {
		return
	}
	for i := len(a.tabs) - 1; i >= 0; i-- {
		if a.tabs[i].S == s {
			a.closeTab(i)
		}
	}
}

// closeDiffTabs drops every patch tab, as when the index or the branch
// changed under them.
func (a *App) closeDiffTabs() {
	for i := len(a.tabs) - 1; i >= 0; i-- {
		if a.tabs[i].Kind == TabDiff || a.tabs[i].Kind == TabCommit {
			a.closeTab(i)
		}
	}
}

// guardClick records that a nested button took this click, so the row it
// sits in does not also act on it.
func (a *App) guardClick() { a.clickGuard = time.Now() }

// clickGuarded reports whether a nested button took the click of this frame.
func (a *App) clickGuarded() bool {
	return time.Since(a.clickGuard) < 80*time.Millisecond
}
