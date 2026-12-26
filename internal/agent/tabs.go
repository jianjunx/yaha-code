package agent

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"my-codex/internal/agentapi"
	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo/style"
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
	TabTurnDiff
)

// Tab is one open tab.
type Tab struct {
	Kind    TabKind
	TurnKey string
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
	// Temp marks the strip's one temporary tab: a file opened with a single
	// click, which opening another file replaces and an edit or double click keeps.
	Temp bool

	// saved is the buffer version the file on disk holds: the one the tab
	// was loaded with, or the one its last save wrote. An editor past it
	// means the tab is dirty. It is not persisted — a launch reloads every
	// file from disk.
	saved    uint64
	fileRead *fileRead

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
	case TabTurnDiff:
		return fmt.Sprintf("turn:%q:%q", t.TurnKey, t.Path)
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
			return "新建任务"
		}
		name := strings.TrimSpace(t.S.Info.DisplayName())
		if name == "" || name == "Untitled" {
			name = "新建任务"
		}
		return name
	case TabFile:
		return filepath.Base(t.Path)
	case TabTurnDiff:
		return t.Title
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
		// The strip's icon is the engine that answers: a conversation from
		// either engine opens on the tab as itself.
		if t.S != nil {
			if t.S.Info.Agent != "" {
				return engineIcon(agentapi.Kind(t.S.Info.Agent))
			}
		}
		return kit.Chat
	case TabFile:
		return kit.FileText
	case TabDiff, TabTurnDiff:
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

// codeTabActive is whether the tab on screen is a source editor. The
// read-only editor does not "take text" the way an input does, so without
// this the terminal would pull the keyboard back from it every frame.
// The conditions mirror the order of fileView's switch, so a loading file,
// an error, a picture or a Markdown preview is not counted as an editor.
func (a *App) codeTabActive() bool {
	t := a.activeTab()
	return t != nil && t.Kind == TabFile && t.Ed != nil &&
		!t.Loading && t.Err == "" && t.Image == nil &&
		!(t.Preview && isMarkdownPath(t.Path))
}

// codeEditorFocused is whether that editor holds the keyboard right now.
// The editor records its focus as it builds, so this reads one frame behind
// — fine for shortcut registration, which is rebuilt every frame too.
func (a *App) codeEditorFocused() bool {
	t := a.activeTab()
	return t != nil && t.Kind == TabFile && t.Ed != nil && t.Ed.Focused()
}

// dirty reports whether the tab's editor holds text that is not on disk:
// any edit since the file was opened or last saved. It is the buffer's
// version against the saved one, so it answers in constant time however
// large the file is. Undoing back to the saved text keeps the dot — the
// version moved — until the next save, which writes the same bytes back.
func (t *Tab) dirty() bool {
	return t.Kind == TabFile && t.Ed != nil && t.Ed.Buffer != nil &&
		t.Ed.Buffer.Version() != t.saved
}

// unsaved follows edits inside retained toolbar bindings.
func (t Tab) unsaved() bool {
	return t.Kind == TabFile && t.Ed != nil && t.Ed.Buffer != nil && t.Ed.Version() != t.saved
}

// tabByKey is the tab a key names, or nil: the strip is a slice, so a
// background job that kept an index would close the wrong tab by the time
// it ran.
func (a *App) tabByKey(key string) *Tab {
	if i := a.tabAt(key); i >= 0 {
		return &a.tabs[i]
	}
	return nil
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

// openFileTab shows a file in the strip for good, revealing a line when one
// is given.
func (a *App) openFileTab(path string, line int) { a.openFile(path, line, true, false) }

// previewFileTab shows a file in the strip's one temporary tab: opening
// another file in preview replaces it, a double click keeps it.
func (a *App) previewFileTab(path string, line int) { a.openFile(path, line, false, false) }

func (a *App) openFile(path string, line int, pin, markdownPreview bool) {
	if path == "" {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	key := Tab{Kind: TabFile, Path: path}.key()
	if i := a.tabAt(key); i >= 0 {
		if pin {
			a.tabs[i].Temp = false
		}
		if markdownPreview {
			a.tabs[i].Preview = true
		}
		if line > 0 && line != a.tabs[i].Line {
			a.tabs[i].Line = line
			a.revealLine(&a.tabs[i])
		}
		a.activateTab(i)
		return
	}
	if !pin {
		if i := a.previewIndex(); i >= 0 {
			old := a.tabs[i]
			if old.dirty() {
				a.pinTab(i)
			} else {
				delete(a.fileScroll, old.Path)
				a.tabs[i] = Tab{Kind: TabFile, Path: path, Line: line, Loading: true, Wrap: defaultWrap(path), Preview: markdownPreview, Temp: true}
				a.activateTab(i)
				return
			}
		}
	}
	a.tabs = append(a.tabs, Tab{Kind: TabFile, Path: path, Line: line, Loading: true, Wrap: defaultWrap(path), Preview: markdownPreview, Temp: !pin})
	a.activateTab(len(a.tabs) - 1)
}

// defaultWrap folds prose and lets code run: a long line of code goes off
// past the editor's edge into the horizontal scroll, the way an editor
// reads it, while a Markdown file folds at the page's width.
func defaultWrap(path string) bool { return isMarkdownPath(path) }

// previewIndex is the temporary tab, or -1.
func (a *App) previewIndex() int {
	for i := range a.tabs {
		if a.tabs[i].Kind == TabFile && a.tabs[i].Temp {
			return i
		}
	}
	return -1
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
	// Leaving a file tab for another one is the keyboard walking away from
	// its editor for good: the focus mode of auto-save writes it there.
	if a.tabIndex >= 0 && a.tabIndex < len(a.tabs) && a.tabIndex != i {
		a.autoSaveOnLeaving(&a.tabs[a.tabIndex])
	}
	a.tabIndex = i
	t := &a.tabs[i]
	// VSCode opens a file with its editor focused. The request is kept by
	// key, not by tab address: the strip is a slice, and a load finishing
	// or a tab closing would otherwise move the tab out from under it.
	a.focusCode = ""
	if t.Kind == TabFile {
		a.focusCode = t.key()
	}
	switch t.Kind {
	case TabThread:
		a.current = t.S
		a.page = PageChat
		if t.S != nil {
			if cli := a.backendForSession(t.S); cli != nil && cli.Kind() != a.agent {
				a.switchEngine(cli.Kind())
			}
			if t.S.Info.Agent == string(agentapi.KindDeepSeek) && t.S.Info.ID != "" {
				a.models = t.S.sessionModels
				choice := t.S.sessionChoice
				if choice.Model == "" && t.S.Info.Model != "" {
					choice.Model = t.S.Info.Model
				}
				choice = choice.dshDefault(a.visibleModels(dshKind, a.models))
				a.model, a.effort = choice.Model, choice.Effort
			}
			a.lastThread = t.S.Info.ID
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
	case TabTurnDiff:
		a.page = PageChat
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
	// The strip is part of what a project remembers.
	a.saveState()
}

// closeTab closes one tab and picks the neighbour when it was on screen.
// A tab with unsaved edits asks first: save them, drop them, or keep the
// tab open (filesave.go).
func (a *App) closeTab(i int) {
	if i < 0 || i >= len(a.tabs) {
		return
	}
	if a.tabs[i].dirty() {
		key := a.tabs[i].key()
		a.askSaveOne(key, func() {
			if j := a.tabAt(key); j >= 0 {
				a.closeTabNow(j)
			}
		})
		return
	}
	a.closeTabNow(i)
}

// closeTabNow closes one tab without asking: the caller already asked, or
// there is nothing on it to lose.
func (a *App) closeTabNow(i int) {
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
	a.saveState()
}

func (a *App) closeOtherTabs() {
	if a.activeTab() == nil {
		return
	}
	keys := make([]string, 0, len(a.tabs))
	for i := range a.tabs {
		if i != a.tabIndex {
			keys = append(keys, a.tabs[i].key())
		}
	}
	a.askSaveMany(keys, func() { a.closeOtherTabsNow() })
}

func (a *App) closeOtherTabsNow() {
	if a.activeTab() == nil {
		return
	}
	keep := *a.activeTab()
	a.current = keep.S
	a.tabs = []Tab{keep}
	a.tabIndex = 0
	a.activateTab(0)
}

func (a *App) closeAllTabs() {
	keys := make([]string, 0, len(a.tabs))
	for i := range a.tabs {
		keys = append(keys, a.tabs[i].key())
	}
	a.askSaveMany(keys, a.closeAllTabsNow)
}

func (a *App) closeAllTabsNow() {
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
	dropped := 0
	for _, t := range a.tabs {
		if (t.Kind == TabFile || t.Kind == TabDiff) && (t.Path == path || strings.HasPrefix(t.Path, path+"/")) {
			changed = true
			// The file is gone — in the Trash — so its edits cannot be
			// written back anywhere. Say so rather than lose them quietly.
			if t.dirty() {
				dropped++
			}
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
	} else {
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
	if dropped > 0 {
		a.setNotice(fmt.Sprintf("%d 个标签有未保存的修改，随文件一并关闭", dropped))
	}
}

// tabBar is the window's own bar: the open tabs, and the button that folds
// the tool panel. There is no address bar above it; a tab already says where
// you are.
func (a *App) tabBar(bar ui.TitleBar) {
	h := barHeight(bar)
	col := ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Background(design.Surface), style.BorderColor(design.Line), style.BorderWidth(0, 0, 1, 0))
	col.Children(func() {
		lane := a.tabScrollbar()
		row := ui.Row().Style(style.Height(h-tabLane), style.Width(style.Fill), style.Padding(0, 10, 0, 8+a.tabOffset()), style.Align(style.Center))
		row.DragWindow()
		var strip ui.Element
		row.Children(func() {

			strip = ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(a.tabStripWidth()), style.Height(32), style.Gap(4), style.Align(style.Center), style.Padding(1, 2, 1, 2)).Scrollbars(false).
				TrackScroll(scrollState(&a.tabScroll))
			// A wheel over the tabs scrolls them sideways; a horizontal
			// container has nothing to do with a vertical notch of its own.
			strip.OnScroll(a.tabWheel)
			strip.Children(func() {
				for i := range a.tabs {
					a.tabItem(i)
				}
			})
			// A tab let go past the last one goes to the end.
			strip.OnDrop(func(from tabDrag, _ ui.Point) { a.drop = &tabDrop{from: from.key}; a.refresh() })
		})
		// The bar's fixed end: the window's one corner button. It rides over
		// the strip, so a long row of tabs cannot push it off the bar.
		tools := ui.Row().Style(style.Position(style.Absolute), style.Right(tabInset), style.Top(tabButtonTop(bar)), style.Height(tabButton), style.Gap(tabGap), style.Align(style.Center))
		tools.Children(func() {
			a.sideToggle()
		})
		// The indicator shows while the pointer is on the bar, the way a
		// scroll bar of the system does, and stays while it is dragged.
		col.OnHover(func(on bool) { a.tabHover = on; lane.Repaint() })
	})
}

// The bar's fixed end, measured from the window's right edge: the corner
// button. The strip stops short of it, so the two never overlap however many
// tabs are open.
const (
	tabInset  = 10
	tabButton = 26
	tabGap    = 8
	tabEnd    = tabInset + tabButton
	// tabLane is the strip of the indicator above the tabs: just enough for
	// its hairline, so the tabs sit near the window's top edge rather than
	// under a band of empty bar. tabMark is the width the icon, the dot and
	// the close button all take, so hovering a tab does not widen it.
	tabLane = 4
	tabMark = 15
)

func (a *App) tabOffset() float32 {
	c := ui.Current()
	return a.sidebarFold() * (c.TitleBar().Peek().Left + tabButton + 6)
}

func tabButtonTop(bar ui.TitleBar) float32 { return (barHeight(bar) + tabLane - tabButton) / 2 }

// tabStripWidth is the room the tabs get: the bar runs the whole window less
// the sidebar, the bar's own insets and its fixed end. The strip scrolls
// inside that rather than growing to its content and pushing the buttons off
// the bar.
func (a *App) tabStripWidth() float32 {
	c := ui.Current()

	w := c.Size().Peek().Width
	w -= a.sidebarWidth() + a.tabOffset()
	// The bar's left inset, its fixed end, and a little air between them so
	// a clipped tab does not touch the button.
	w -= tabInset + tabEnd + 4
	return maxf(w, 80)
}

// tabScrollbar is the strip's own indicator, a hairline over the tabs rather
// than a bar inside them: the system's bar would take a lane away from the
// names. It shows while the pointer is on the bar, and the whole lane takes
// a drag, so the thumb does not have to be hit on its own few DIPs.
func (a *App) tabScrollbar() ui.Element {
	w := a.tabStripWidth()
	offset := a.tabOffset()
	// The lane is always there, so the strip does not grow a few DIPs the
	// moment the tabs start to overflow, nor when the indicator appears. It
	// covers exactly the strip's box, so the thumb's math and its lane
	// agree.
	lane := ui.Row().Style(style.Height(tabLane), style.Margin(0, 0, 0, offset), style.Width(w+tabInset), style.Padding(0, tabInset, 0, 0), style.Align(style.Center), style.Cursor(style.CursorPointer))
	lane.OnScroll(a.tabWheel)
	// Dragging scrolls as far as the pointer goes: the content moves by the
	// lane's share of what the thumb cannot.

	scroll := scrollState(&a.tabScroll)
	ui.Effect(func() { scroll.X(); scroll.MaxX(); lane.Repaint() })
	var start, offsetX float32
	lane.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			start, offsetX = ev.Window.X, scroll.X()
			a.tabGrabbing = true
		case ui.PointerMove:
			if a.tabGrabbing && scroll.MaxX() > 0 {
				thumb := a.tabThumb(w)
				scroll.ScrollTo(clampf(offsetX+(ev.Window.X-start)*scroll.MaxX()/maxf(w-thumb, 1), 0, scroll.MaxX()), 0)
			}
		case ui.PointerRelease, ui.PointerCancel:
			a.tabGrabbing = false
		}
		lane.Repaint()
	})
	lane.Draw(func(p *ui.Painter, r ui.Rect) {
		if (!a.tabHover && !a.tabGrabbing) || a.tabScroll.MaxX() <= 0 || w <= 0 {
			return
		}
		thumb := a.tabThumb(w)
		at := (w - thumb) * (a.tabScroll.X() / a.tabScroll.MaxX())
		h := float32(3)
		col := design.Ink3
		if a.tabGrabbing || p.Hovered() {
			// The lane is four DIP; the thicker bar fills it instead of
			// spilling over the tabs below.
			h, col = tabLane, design.Ink2
		}
		p.Fill(ui.Rect{X: r.X + at, Y: r.Y + (r.H-h)/2, W: thumb, H: h}, col, h/2)
	})
	return lane
}

// tabThumb is how much of the lane the visible part of the tabs takes, wide
// enough to hold.
func (a *App) tabThumb(w float32) float32 {
	return minf(maxf(28, w*w/(w+a.tabScroll.MaxX())), w)
}

// tabWheel turns the wheel over the bar into a sideways scroll: a strip of
// tabs has nothing to scroll up and down, and the wheel is what a pointer
// over it has.
func (a *App) tabWheel(ev ui.ScrollEvent) bool {
	d := ev.DX
	if d == 0 {
		d = ev.DY
	}
	if d == 0 || a.tabScroll.MaxX() <= 0 {
		return false
	}
	to := clampf(a.tabScroll.X()+d, 0, a.tabScroll.MaxX())
	if to == a.tabScroll.X() {
		return false
	}
	a.tabScroll.ScrollTo(to, 0)
	return true
}

// barHeight is the window bar's own height: the room the window controls
// take, the indicator's lane and the tabs themselves, with a little air
// under them. The tabs ride high in it, the way a title bar's do.
func barHeight(bar ui.TitleBar) float32 { return maxf(bar.Bottom, 34) + 4 }

// tabDrag is what a tab hands a drop target: the key of the tab it moves,
// so a drop lands on a position rather than on a frame's index.
type tabDrag struct{ key string }

// tabDrop is a drag let go, kept until the next frame: reordering the strip
// in the middle of building it would leave the frame with a tab twice and
// another one missing. An empty onto means the end of the strip.
type tabDrop struct{ from, onto string }

// applyDrop puts the dragged tab where it was let go.
func (a *App) applyDrop() {
	d := a.drop
	if d == nil {
		return
	}
	a.drop = nil
	to := len(a.tabs)
	if d.onto != "" {
		to = a.tabAt(d.onto)
	}
	a.moveTab(d.from, to)
}

// moveTab puts a tab where another one sits: the dragged one takes the
// slot, and the tabs between it and its old place slide over.
func (a *App) moveTab(key string, to int) {
	from := a.tabAt(key)
	if from < 0 || to < 0 || from == to {
		return
	}
	active := ""
	if t := a.activeTab(); t != nil {
		active = t.key()
	}
	tab := a.tabs[from]
	a.tabs = append(a.tabs[:from], a.tabs[from+1:]...)
	to = min(to, len(a.tabs))
	a.tabs = append(a.tabs, Tab{})
	copy(a.tabs[to+1:], a.tabs[to:])
	a.tabs[to] = tab
	if i := a.tabAt(active); i >= 0 {
		a.tabIndex = i
	}
	a.saveState()
}

// tabItem is one tab: icon, name, and a close button on the active or
// hovered tab. A tab drags to another slot, and the one temporary tab of a
// file says so in italic.
func (a *App) tabItem(i int) {
	t := a.tabs[i]
	active := i == a.tabIndex
	title := t.tabTitle()
	btn := ui.ButtonBase().Style(style.Height(28), style.Padding(0, 10, 0, 10), style.Gap(6), style.Radius(design.RadiusControl), style.NoShrink(true), style.MaxWidth(210), style.Cursor(style.CursorPointer), style.Align(style.Center))
	if active {
		btn.Style(style.Background(design.AccentTint))
	} else {
		hoverSurface(btn, style.Transparent, design.Hover, design.Hover2)
	}
	btn.Children(func() {
		ink := design.Ink2
		weight := 450
		if active {
			ink, weight = design.AccentInk, 600
		}
		// The mark keeps its lane whatever it shows, so the pointer turning
		// it into the close button does not widen the tab and shove the
		// rest of the strip along.
		mark := ui.Row().Style(style.Width(tabMark), style.Height(tabMark), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center))
		mark.Children(func() {
			hover := ui.NewSignal(false)
			btn.OnHover(hover.Set)
			ui.Show(hover, func() {
				kit.IconButtonSized(kit.X, tabMark, 12, design.Ink3, shortcutLabel("关闭  ⌘W"), a.action(func() {
					a.closeTab(i)
				}))
			}, func() {
				switch {
				case t.Kind == TabFile:
					ui.Image(kit.FileGlyph(filepath.Base(t.Path))).Style(style.Width(14), style.Height(14), style.NoShrink(true))
				default:
					busy := t.Kind == TabThread && t.S != nil && t.S.Active
					// Same ink as the tab's title, accent and breathing while the
					// conversation runs: the icon is the status.
					tint := ink
					if busy {
						tint = design.Info
					}
					kit.StatusMark(t.icon(), 13, tint, busy)
				}
			})
		})
		name := ui.Text(title).Style(style.FontSize(design.SizeMD), style.FontWeight(style.Weight(weight)), style.TextColor(ink), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(150))
		if t.Temp {
			name.Style(style.Italic(true))
		}
		// The dot says the file has edits that are not on disk yet, the
		// way an editor's tab does; saving takes it away.
		if t.Ed != nil {
			ui.Show(t.unsaved, func() { kit.StatusDot(design.Info, false) })
		}
	})
	btn.Label(title).AccessSelected(active)
	btn.Tooltip(a.tabTip(t))
	// A tab chosen from anywhere — the sidebar, a search hit, a new file —
	// comes into the strip's view rather than staying off to the right.
	if active {
		if key := t.key(); a.tabReveal != key {
			a.tabReveal = key
			// At once, not glided: the tab was chosen, so it should be
			// there when the frame lands.
			btn.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	}
	btn.OnClick(a.action(func() {
		if a.clickGuarded() {
			return
		}
		a.activateTab(i)
	}))
	// A double click keeps the temporary tab, as an editor does.
	btn.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 && t.Temp {
			a.activateTab(i)
			a.pinTab(a.tabIndex)
			a.refresh()
		}
	})
	drag := ui.NewSignal(false)
	btn.Drag(tabDrag{key: t.key()}).OnDragging(drag.Set).Style(style.When(drag, style.Opacity(.55)))
	btn.OnDrop(func(from tabDrag, _ ui.Point) { a.drop = &tabDrop{from: from.key, onto: t.key()}; a.refresh() })
	btn.PopoverMenu(func(m *ui.Menu) {
		m.Item("关闭标签").Shortcut(primaryModifier(), ui.KeyW).OnClick(a.action(func() {
			a.closeTab(i)
		}))
		m.Item("关闭其他标签").OnClick(a.action(func() {
			a.activateTab(i)
			a.closeOtherTabs()
		}))
		m.Item("关闭全部标签").OnClick(a.action(func() {
			a.closeAllTabs()
		}))
		if t.Temp {
			m.Item("固定标签").OnClick(a.action(func() {
				a.activateTab(i)
				a.pinTab(i)
			}))
		}
		if t.Kind == TabThread && t.S != nil {
			m.Separator()
			m.Item("重命名任务").OnClick(a.action(func() {
				a.renaming = t.S.Info.ID
				a.renameDraft = t.S.Info.DisplayName()
			}))
			m.Item("复制任务 ID").OnClick(a.action(func() {
				if err := a.clipboard(t.S.Info.ID); err != nil {
					a.setNotice("复制失败：" + err.Error())
				} else {
					a.setNotice("已复制任务 ID")
				}
			}))
			m.Item("复制对话").OnClick(a.action(func() {
				a.copyTranscript()
			}))
		}
		if t.Path != "" && t.Kind != TabThread {
			m.Separator()
			m.Item("复制路径").OnClick(a.action(func() {
				a.copyToClipboard(t.Path, "已复制路径")
			}))
			m.Item(revealFileLabel()).OnClick(a.action(func() {
				a.revealFile(a.absPath(t.Path))
			}))
		}
	})
}

// pinTab keeps a temporary tab for good.
func (a *App) pinTab(i int) {
	if i < 0 || i >= len(a.tabs) {
		return
	}
	a.tabs[i].Temp = false
}

func (a *App) tabTip(t Tab) string {
	switch t.Kind {
	case TabThread:
		if t.S != nil {
			return t.S.Info.DisplayName()
		}
	case TabFile:
		if t.dirty() {
			return a.fileRel(t.Path) + " · 有未保存的修改"
		}
		return a.fileRel(t.Path)
	case TabTurnDiff:
		return t.Path + " · 本轮修改"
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
func (a *App) tabContent() {
	t := a.activeTab()
	if t == nil {
		a.home()
		return
	}
	switch t.Kind {
	case TabThread:
		a.chat()
	case TabFile:
		a.fileView(t)
	case TabDiff, TabTurnDiff:
		a.diffTab(t)
	case TabCommit:
		a.commitTab(t)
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
