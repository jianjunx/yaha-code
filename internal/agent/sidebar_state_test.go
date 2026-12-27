package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"math"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/workspace"
)

func TestSidebarProjectFoldsSurviveRestart(t *testing.T) {
	t.Setenv("MYCODEX_STATE", filepath.Join(t.TempDir(), "state.json"))
	root := filepath.Join(t.TempDir(), "fold-project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(flushState)
	a := New()
	a.cwd = root
	for index := 0; index < 7; index++ {
		id := fmt.Sprintf("chat-%d", index)
		a.ensureSession(codex.SessionInfo{ID: id, CWD: root, Name: id})
		a.order = append(a.order, id)
	}
	tt := ui.NewTester(a.mount(a.sessionList), 360, 500)
	if err := tt.Click("更多 2 个"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("fold-project"); err != nil {
		t.Fatal(err)
	}
	flushState()
	b := New()
	if !b.folded[root] || !b.groupExpanded[root] {
		t.Fatal("sidebar fold and show-more states did not survive restart")
	}
	b.sessions, b.order = a.sessions, a.order
	tt = ui.NewTester(b.mount(b.sessionList), 360, 500)
	if err := tt.Click("fold-project"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("收起"); err != nil {
		t.Fatal(err)
	}
	flushState()
	c := New()
	if c.folded[root] || c.groupExpanded[root] {
		t.Fatal("reopening the project or collapsing show-more was not saved")
	}
}

func TestGitHistoryCollapsedDefaultMigratesOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("MYCODEX_STATE", path)
	root := t.TempDir()
	t.Cleanup(flushState)
	old := state{Workspace: root, GitHistoryOpen: true, Projects: map[string]projectTabs{
		root: {View: &projectViewState{GitHistoryOpen: true}},
	}}
	data, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	a := New()
	if a.gitHistoryOpen {
		t.Fatal("old expanded default was not migrated")
	}
	a.gitHistoryOpen = true
	a.saveState()
	flushState()
	if !New().gitHistoryOpen {
		t.Fatal("an explicit choice after migration was discarded")
	}
}

func TestSidebarHeaderToggle(t *testing.T) {
	a := New()
	a.themeMode = "light"
	a.collapsed = false
	tt := ui.NewTester(a.view, 1180, 820)
	if err := tt.Click("收起侧栏"); err != nil {
		t.Fatal(err)
	}
	if !a.collapsed {
		t.Fatal("sidebar remained expanded")
	}
	if err := tt.Click("展开侧栏"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Yaha！"); a.collapsed || !ok {
		t.Fatal("sidebar brand did not return")
	}
}

// The sidebar logo is the packaged app icon: a black ground with the white
// mark, not a separate blue or terminal mark.
func TestSidebarBrandUsesAppIcon(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		a := New()
		a.themeMode = mode
		a.collapsed = false
		tt := ui.NewTester(a.view, 1180, 820)
		tt.Frame()
		icon, ok := tt.Find("应用图标")
		if !ok {
			t.Fatalf("%s: sidebar app icon missing", mode)
		}
		img := tt.Image()
		black, white, blue := false, false, false
		for y := int(icon.Y); y < int(icon.Y+icon.H); y++ {
			for x := int(icon.X); x < int(icon.X+icon.W); x++ {
				c := img.RGBAAt(x, y)
				if c.B > 180 && int(c.B)-int(c.R) > 60 && c.G > 80 {
					blue = true
				}
				if c.R < 40 && c.G < 40 && c.B < 40 {
					black = true
				}
				if c.R > 220 && c.G > 220 && c.B > 220 {
					white = true
				}
			}
		}
		if !black || !white || blue {
			t.Fatalf("%s: sidebar logo is not the black-and-white app icon", mode)
		}
	}
}

func TestSidebarProjectHoverActions(t *testing.T) {
	t.Setenv("MYCODEX_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(flushState)
	a := New()
	a.cwd = t.TempDir()
	target := filepath.Join(t.TempDir(), "target-project")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	a.pinProject(target)
	a.ensureSession(codex.SessionInfo{ID: "target-chat", CWD: target})
	a.order = []string{"target-chat"}
	tt := ui.NewTester(a.mount(a.sessionList), 360, 500)
	row, ok := tt.Find("target-project")
	if !ok || tt.HasText("新建对话") {
		t.Fatal("project should be visible with actions hidden")
	}
	tt.MoveTo(ui.Point{X: row.X + 20, Y: row.Y + row.H/2})
	if err := tt.Click("项目操作"); err != nil {
		t.Fatal(err)
	}
	item, ok := tt.Find(revealFileLabel())
	if !ok {
		t.Fatal("project menu did not open")
	}
	tt.MoveTo(ui.Point{X: item.X + item.W/2, Y: item.Y + item.H/2})
	tt.Frame()
	if !tt.HasText("移除项目") || a.folded[target] {
		t.Fatal("project menu closed or project folded")
	}
	tt.Key(0, ui.KeyEscape)
	tt.MoveTo(ui.Point{X: row.X + 20, Y: row.Y + row.H/2})
	if err := tt.Click("新建对话"); err != nil {
		t.Fatal(err)
	}
	if a.cwd != target || a.page != PageHome || a.current != nil || a.folded[target] {
		t.Fatalf("unexpected new-task state: project=%q page=%v folded=%v", a.cwd, a.page, a.folded[target])
	}
}

func TestSidebarFoldMotion(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(flushState)
	a, _ := stripApp(t, 1180)
	tt := ui.NewTester(a.view, 1180, 820)
	bar := ui.TitleBar{Height: 42, Bottom: 28, Left: 70}
	tt.SetTitleBar(bar)
	tt.Frame()
	check := func() float32 {
		t.Helper()
		label := "收起侧栏"
		if a.collapsed {
			label = "展开侧栏"
		}
		r, ok := tt.Find(label)
		if !ok || r.Y+r.H/2 != bar.Height/2 || r.X < bar.Left {
			t.Fatalf("misaligned %s: %+v", label, r)
		}
		return r.X
	}
	frame := func(ms int) {
		tt.Advance(time.Duration(ms) * time.Millisecond)
		tt.Frame()
	}
	snap := func(name string) {
		if dir := os.Getenv("MYCODEX_AGENT_RENDER"); dir != "" {
			f, err := os.Create(filepath.Join(dir, "sidebar-"+name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := pngEncode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	start := check()
	snap("open")
	clickSetting(t, tt, "收起侧栏")
	frame(90)
	mid := check()
	snap("moving")
	width := a.sidebarWidth()
	if mid >= start || mid <= bar.Left+8 || width <= 0 || width >= a.sideW {
		t.Fatalf("not animating: start=%v mid=%v width=%v", start, mid, width)
	}
	before := tt.Now()
	if err := tt.Click("展开侧栏"); err != nil {
		t.Fatal(err)
	}
	// Click advances the tester by one frame. The new curve must start at mid.
	dt := float32(tt.Now().Sub(before)) / float32(design.EaseInOut.Duration)
	expected := mid + (start-mid)*design.EaseInOut.Ease(dt)
	if x := check(); math.Abs(float64(x-expected)) > .01 {
		t.Fatalf("reversing the animation jumped: %v -> %v", mid, x)
	}
	frame(250)
	if check() != start {
		t.Fatal("did not return to open position")
	}
	clickSetting(t, tt, "收起侧栏")
	frame(250)
	snap("closed")
	if check() != bar.Left+8 || a.sidebarWidth() != 0 {
		t.Fatal("did not finish collapse")
	}
	clickSetting(t, tt, "展开侧栏")
	frame(100)
	if x := check(); x <= bar.Left+8 || x >= start {
		t.Fatal("expand did not animate")
	}
	frame(250)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	clickSetting(t, tt, "收起侧栏")
	if check() != bar.Left+8 || a.sidebarWidth() != 0 {
		t.Fatal("ignored reduced motion")
	}
}

func TestSidebarSearchKeepsCaretAcrossRefresh(t *testing.T) {
	a := New()
	a.themeMode = "light"
	a.collapsed = false
	a.searching = true
	tt := ui.NewTester(a.view, 1180, 820)
	tt.Type("ab")
	tt.Key(0, ui.KeyLeft)
	a.refresh()
	tt.Frame()
	tt.Type("中")
	if a.search != "a中b" {
		t.Fatalf("sidebar query or caret lost after refresh: %q", a.search)
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Type("xyz")
	if a.search != "a中b" || !a.settingsOpen {
		t.Fatal("sidebar search took focus from settings")
	}
}

func TestSidebarGlassBackdrop(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		a := New()
		a.themeMode = mode
		a.collapsed = false
		a.panel = PanelSearch
		tt := ui.NewTester(a.view, 1180, 820)
		tt.Frame()
		for _, glass := range []bool{true, false} {
			tt.SetVibrancy(glass)
			tt.Frame()
			img := tt.Image()
			for _, x := range []int{10, 1170} {
				alpha := img.RGBAAt(x, 400).A
				if (glass && (alpha < 244 || alpha > 245)) || (!glass && alpha != 255) {
					t.Errorf("%s glass=%t sidebar x=%d alpha=%d", mode, glass, x, alpha)
				}
			}
			for _, x := range []int{550, 1050} {
				if alpha := img.RGBAAt(x, 400).A; alpha != 255 {
					t.Errorf("%s glass=%t main surface x=%d alpha=%d", mode, glass, x, alpha)
				}
			}
		}
	}
}

func TestSidebarHoverDuringStreaming(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	a.conn, a.panel, a.treeOpen, a.themeMode, a.collapsed = ConnReady, PanelExplorer, true, "light", false
	a.current = a.ensureSession(codex.SessionInfo{ID: "stream", Name: "Working", CWD: a.cwd})
	a.ensureSession(codex.SessionInfo{ID: "other", Name: "Earlier chat", CWD: a.cwd})
	a.order, a.page = []string{"stream", "other"}, PageChat
	a.tree[a.cwd] = []workspace.Entry{{Name: "alpha.go", Path: filepath.Join(a.cwd, "alpha.go")}}
	a.onNotify("turn/started", json.RawMessage(`{"threadId":"stream","turn":{"id":"next"}}`))
	tt := ui.NewTester(a.view, 1180, 720)
	for _, label := range []string{"Earlier chat", "任务操作", "alpha.go"} {
		t.Run(label, func(t *testing.T) {
			if label == "任务操作" {
				if err := tt.Hover("Earlier chat"); err != nil {
					t.Fatal(err)
				}
				tt.Advance(300 * time.Millisecond)
			}
			r, ok := tt.Find(label)
			if !ok {
				t.Fatal("missing row")
			}
			x, y := int(r.X+4), int(r.Center().Y)
			rest := tt.Image().RGBAAt(x, y)
			tt.MoveTo(r.Center())
			tt.Advance(300 * time.Millisecond)
			hover := tt.Image().RGBAAt(x, y)
			if rest == hover && label != "任务操作" {
				t.Fatalf("row did not highlight: %+v %v", r, rest)
			}
			for _, burst := range []int{1, 3, 1} {
				for range burst {
					a.onNotify("item/agentMessage/delta", json.RawMessage(`{"threadId":"stream","turnId":"next","itemId":"reply","delta":"more text "}`))
				}
				if label == "alpha.go" && burst == 3 {
					a.git = workspace.Status{Repo: true, Root: a.cwd, Untracked: []workspace.Change{{Path: label}}}
					a.markChanges()
					a.live.git.refresh()
				}
				tt.Frame()
				if label == "alpha.go" && burst == 3 && !tt.HasText("U") {
					t.Error("missing updated Git status")
				}
				if got := tt.Image().RGBAAt(x, y); got != hover {
					t.Errorf("after %d deltas: background %v, want %v (rest %v)", burst, got, hover, rest)
				}
				if _, visible := tt.Find("任务操作"); visible != (label != "alpha.go") {
					t.Error("unexpected visibility of chat actions")
				}
			}
		})
	}
}

func TestSidebarFoldsKeepOtherScrollbarHidden(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(flushState)
	a := New()
	a.cwd, a.conn, a.panel, a.treeOpen, a.collapsed = t.TempDir(), ConnReady, PanelExplorer, true, false
	for i := range 25 {
		id := fmt.Sprintf("chat-%d", i)
		a.ensureSession(codex.SessionInfo{ID: id, CWD: fmt.Sprintf("/project-%d", i), Name: id})
		a.order = append(a.order, id)
		name := fmt.Sprintf("dir-%d", i)
		path := filepath.Join(a.cwd, name)
		a.tree[a.cwd] = append(a.tree[a.cwd], workspace.Entry{Path: path, Name: name, Dir: true})
		a.tree[path] = []workspace.Entry{{Name: "nested.go", Path: filepath.Join(path, "nested.go")}}
	}
	const width = 1180
	tt := ui.NewTesterWith(a.view, width, 540, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	// A remounted scroll view restores its nonzero offset and flashes its thumb.
	a.sidebarScroll.ScrollTo(0, 40)
	a.treeScroll.ScrollTo(0, 40)
	tt.Frame()
	check := func(label string, other *ui.ScrollState, edge int) {
		t.Helper()
		tt.MoveTo(ui.Point{X: width / 2, Y: 250})
		tt.Advance(2 * time.Second)
		before := tt.Image()
		made := tt.Stats().Made
		pick(t, tt, label)
		// Each section here is a header and at most one child. Replacing
		// just the 25 sibling headers would already exceed this budget.
		if n := tt.Stats().Made - made; n > 50 {
			t.Errorf("%s created %d nodes for one fold", label, n)
		}
		if other.Y() != 40 {
			t.Fatalf("%s changed other scroll offset to %v", label, other.Y())
		}
		after := tt.Image()
		for y := 100; y < 500; y++ {
			for x := edge - 8; x < edge; x++ {
				if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
					t.Errorf("%s flashed opposite scrollbar at %d,%d", label, x, y)
					return
				}
			}
		}
	}
	for pass := range 2 {
		check("project-2", a.treeScroll, width-int(railWidth))
		if tt.HasExactText("chat-2") != (pass == 1) {
			t.Fatal("project did not toggle its session rows")
		}
		check("dir-4", a.sidebarScroll, int(a.sideW))
		if tt.HasExactText("nested.go") != (pass == 0) {
			t.Fatal("folder did not toggle its child rows")
		}
	}
}
