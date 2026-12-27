package agent

import (
	"bytes"
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-codex/internal/codex"

	"github.com/egoist/mygo/ui"
)

func TestTabsOpenAndClose(t *testing.T) {
	a := New()
	a.tabs = []Tab{
		{Kind: TabThread, S: &Session{}},
		{Kind: TabFile, Path: "/tmp/a.go"},
		{Kind: TabFile, Path: "/tmp/b.go"},
	}
	a.tabIndex = 1

	// Opening the same file focuses its tab instead of duplicating it.
	a.openFileTab("/tmp/b.go", 0)
	if len(a.tabs) != 3 || a.tabIndex != 2 {
		t.Fatalf("open: tabs=%d index=%d", len(a.tabs), a.tabIndex)
	}

	// Closing the active tab picks the one before it.
	a.closeTab(2)
	if len(a.tabs) != 2 || a.tabIndex != 1 || a.tabs[1].Path != "/tmp/a.go" {
		t.Fatalf("close active: tabs=%d index=%d", len(a.tabs), a.tabIndex)
	}

	// Closing a tab before the active one keeps the same tab open.
	a.activateTab(1)
	a.openFileTab("/tmp/c.go", 0)
	a.activateTab(2)
	a.closeTab(0)
	if a.tabs[a.tabIndex].Path != "/tmp/c.go" || a.tabIndex != 1 {
		t.Fatalf("close before: index=%d %+v", a.tabIndex, a.tabs)
	}

	// Closing everything shows the home page.
	a.closeAllTabs()
	if a.tabIndex != -1 || len(a.tabs) != 0 || a.page != PageHome {
		t.Fatalf("close all: %d %d %v", a.tabIndex, len(a.tabs), a.page)
	}
}

func TestTabKeys(t *testing.T) {
	d := Tab{Kind: TabDiff, Path: "a.go", Staged: true}
	if d.key() == (Tab{Kind: TabDiff, Path: "a.go"}).key() {
		t.Fatal("staged and unstaged diffs are different tabs")
	}
	if (Tab{Kind: TabCommit, SHA: "abc"}).tabTitle() != "abc" {
		t.Fatal("commit title falls back to the hash")
	}
}

func TestCloseTabForgetsScroll(t *testing.T) {
	a := New()
	a.tabs = []Tab{
		{Kind: TabFile, Path: "/tmp/a.md"},
		{Kind: TabThread, S: &Session{}},
	}
	a.tabIndex = 1
	a.fileScroll["/tmp/a.md"] = &ui.ScrollState{}
	a.closeTab(0)
	if _, ok := a.fileScroll["/tmp/a.md"]; ok {
		t.Fatal("a closed file keeps its preview scroll")
	}
}

func TestInside(t *testing.T) {
	base := "/work/app"
	if !inside(base, "/work/app/main.go") {
		t.Error("a file in the folder is inside it")
	}
	if !inside(base, base) {
		t.Error("the folder is inside itself")
	}
	// A sibling whose name starts the same way is not inside: this is the
	// case a plain prefix test got wrong.
	if inside(base, "/work/appx/main.go") {
		t.Error("/work/appx/main.go is not inside /work/app")
	}
	if inside(base, "/work") {
		t.Error("the parent folder is not inside")
	}
}

func TestPreviewTabIsReplaced(t *testing.T) {
	a := New()
	a.previewFileTab("/tmp/a.go", 0)
	a.previewFileTab("/tmp/b.go", 0)
	if len(a.tabs) != 1 || a.tabs[0].Path != "/tmp/b.go" || !a.tabs[0].Temp {
		t.Fatalf("a second preview replaces the first: %+v", a.tabs)
	}

	// A kept tab is not temporary, and the preview still replaces itself.
	a.openFileTab("/tmp/c.go", 0)
	if len(a.tabs) != 2 || a.tabs[1].Temp {
		t.Fatalf("an explicit open keeps its tab: %+v", a.tabs)
	}
	a.previewFileTab("/tmp/d.go", 0)
	if len(a.tabs) != 2 || a.tabs[0].Path != "/tmp/d.go" || !a.tabs[0].Temp {
		t.Fatalf("a preview replaces the preview, not the kept tab: %+v", a.tabs)
	}

	// Clicking a kept file again focuses it without making it temporary.
	a.previewFileTab("/tmp/c.go", 0)
	if len(a.tabs) != 2 || a.tabs[1].Temp || a.tabs[1].Path != "/tmp/c.go" || a.tabIndex != 1 {
		t.Fatalf("a kept tab stays kept: %+v", a.tabs)
	}

	// Pinning the temporary tab keeps it, so the next preview adds another.
	a.pinTab(0)
	if a.tabs[0].Temp {
		t.Fatal("pin keeps the tab")
	}
	a.previewFileTab("/tmp/e.go", 0)
	if len(a.tabs) != 3 || a.tabs[2].Path != "/tmp/e.go" || !a.tabs[2].Temp {
		t.Fatalf("a preview after a kept tab adds one: %+v", a.tabs)
	}
}

func TestMoveTab(t *testing.T) {
	a := New()
	a.tabs = []Tab{
		{Kind: TabFile, Path: "/tmp/a"},
		{Kind: TabFile, Path: "/tmp/b"},
		{Kind: TabFile, Path: "/tmp/c"},
		{Kind: TabFile, Path: "/tmp/d"},
	}
	a.tabIndex = 0
	order := func() string {
		var s string
		for _, tab := range a.tabs {
			s += filepath.Base(tab.Path)
		}
		return s
	}

	// A tab takes the slot of the one it was let go on.
	a.moveTab("file:/tmp/a", 2)
	if order() != "bcad" || a.tabIndex != 2 {
		t.Fatalf("right: %s index=%d", order(), a.tabIndex)
	}
	a.moveTab("file:/tmp/d", 0)
	if order() != "dbca" || a.tabIndex != 3 {
		t.Fatalf("left: %s index=%d", order(), a.tabIndex)
	}
	// Letting go past the last tab moves it to the end.
	a.moveTab("file:/tmp/d", len(a.tabs))
	if order() != "bcad" || a.tabIndex != 2 {
		t.Fatalf("end: %s index=%d", order(), a.tabIndex)
	}
	// A tab dropped on itself stays put.
	a.moveTab("file:/tmp/b", 0)
	if order() != "bcad" {
		t.Fatalf("same slot: %s", order())
	}
}

// stripApp is a window whose strip holds more tabs than fit, with the tester
// that drives its pointer.
func stripApp(t *testing.T, w int) (*App, *ui.Tester) {
	t.Helper()
	a := New()
	a.cwd = "/Users/jj/Documents/projects/my-codex"
	a.conn = ConnReady
	a.themeMode = "light"
	a.panel = PanelNone
	a.collapsed = false
	s := a.ensureSession(codex.SessionInfo{
		ID: "thr_strip", CWD: a.cwd, Branch: "main",
		Preview: "给标签带补上滚轮与指示条", Name: "给标签带补上滚轮与指示条",
		UpdatedAt: time.Now(),
	})
	a.tabs = []Tab{{Kind: TabThread, S: s}}
	for _, n := range strings.Split("design-language.md,explorer.go,projects.go,fileview.go,blocks.go,app.go,terminal.go,panel.go,finder.go", ",") {
		a.tabs = append(a.tabs, Tab{Kind: TabFile, Path: a.cwd + "/internal/agent/" + n})
	}
	a.tabIndex = 0
	tt := ui.NewTester(a.view, float32(w), 820)
	tt.Frame()
	return a, tt
}

// samePixels reports whether two frames agree over r.
func samePixels(t *testing.T, x, y *image.RGBA, r image.Rectangle) bool {
	t.Helper()
	for py := r.Min.Y; py < r.Max.Y; py++ {
		for px := r.Min.X; px < r.Max.X; px++ {
			i := y.PixOffset(px, py)
			j := x.PixOffset(px, py)
			if !bytes.Equal(x.Pix[j:j+4], y.Pix[i:i+4]) {
				return false
			}
		}
	}
	return true
}

// TestHoverKeepsTheStripStill pins what the pointer must not do: turning a
// tab's mark into the close button must not widen the tab and shove every
// tab after it along.
func TestHoverKeepsTheStripStill(t *testing.T) {
	a, tt := stripApp(t, 1180)
	before := tt.Image()
	// Onto the first tab's name, away from its mark.
	tt.MoveTo(ui.Point{X: a.sideW + tabInset + 80, Y: tabLane + 16})
	tt.Frame()
	tt.Frame()
	after := tt.Image()

	// The tabs past the first one stand exactly where they stood. A wider
	// mark would have moved all of them by the DIPs it gained.
	r := image.Rect(600, tabLane, 1000, tabLane+32)
	if !samePixels(t, before, after, r) {
		t.Fatal("hovering the first tab moved the tabs after it")
	}
}

// TestStripWheelScrolls checks that the wheel over the tabs scrolls them
// sideways, which a horizontal container does not do on its own.
func TestStripWheelScrolls(t *testing.T) {
	a, tt := stripApp(t, 1180)
	x, y := float32(a.sideW+tabInset+40), float32(tabLane+16)
	if a.tabScroll.MaxX() <= 0 {
		t.Fatalf("the fixture must overflow: MaxX=%v", a.tabScroll.MaxX())
	}
	start := a.tabScroll.X()
	tt.SendScroll(ui.Point{X: a.sideW / 2, Y: 230}, ui.ScrollEvent{Precise: true, Phase: ui.ScrollBegan, DY: 60})
	tt.SendScroll(ui.Point{X: x, Y: y}, ui.ScrollEvent{Precise: true, Momentum: true, DY: 40})
	if a.tabScroll.X() != start {
		t.Fatal("sidebar momentum moved the tab strip")
	}
	tt.Scroll(ui.Point{X: x, Y: y}, 0, 120)
	tt.Frame()
	if a.tabScroll.X() <= start {
		t.Fatalf("wheel down: X=%v, was %v", a.tabScroll.X(), start)
	}
	tt.Scroll(ui.Point{X: x, Y: y}, 0, -120)
	tt.Frame()
	if a.tabScroll.X() >= start+120 {
		t.Fatalf("wheel up did not come back: X=%v", a.tabScroll.X())
	}
}

// TestStripLaneDrags checks the lane above the tabs: pressing it and
// dragging scrolls the strip.
func TestStripLaneDrags(t *testing.T) {
	a, tt := stripApp(t, 1180)
	a.tabIndex = len(a.tabs) - 1
	a.refresh()
	tt.Frame()
	tt.MoveTo(ui.Point{X: a.sideW + tabInset + 400, Y: 3})
	tt.Frame()
	if !a.tabHover {
		t.Fatal("the lane does not show its indicator under the pointer")
	}
	// The reveal lines the tab up a couple of DIPs short of the end.
	if a.tabScroll.X() < a.tabScroll.MaxX()-3 {
		t.Fatalf("the strip should be at its end: X=%v MaxX=%v", a.tabScroll.X(), a.tabScroll.MaxX())
	}
	tt.Press(ui.Point{X: a.sideW + tabInset + 400, Y: 3}, 0)
	tt.Frame()
	tt.MoveTo(ui.Point{X: a.sideW + tabInset + 300, Y: 3})
	tt.Frame()
	tt.Release(ui.Point{X: a.sideW + tabInset + 300, Y: 3})
	tt.Frame()
	if a.tabScroll.X() > a.tabScroll.MaxX()-3 {
		t.Fatalf("dragging left did not scroll back: X=%v", a.tabScroll.X())
	}
	if a.tabGrabbing {
		t.Fatal("the lane still grabs after the pointer let go")
	}
}

// TestPanelGivesWayToTheRail pins what a narrow window must not do: push
// the rail off the edge because the panel kept the width it was left at.
func TestPanelGivesWayToTheRail(t *testing.T) {
	const win, side = 960, 244
	avail := float32(win - side)
	if got := panelWidthFor(500, avail); got != avail-railWidth-chatMin {
		t.Fatalf("panel %v, want %v", got, avail-railWidth-chatMin)
	}
	// The four columns add up to the window, so nothing spills past its
	// right edge.
	got := panelWidthFor(500, avail)
	if total := side + chatMin + got + railWidth; total != win {
		t.Fatalf("columns add up to %v, want %v", total, win)
	}
	// A window with room keeps the panel at the width it was left at.
	if got := panelWidthFor(306, float32(1180-244)); got != 306 {
		t.Fatalf("wide window: panel %v, want 306", got)
	}
	// Even a page with no room leaves the panel its minimum, so the rail
	// keeps its place.
	if got := panelWidthFor(500, 100); got != panelMin {
		t.Fatalf("cramped page: panel %v, want %v", got, panelMin)
	}
}

func TestSidebarSelectionSurvivesFileTab(t *testing.T) {
	a := New()
	s := a.ensureSession(codex.SessionInfo{ID: "thread", Name: "Conversation"})
	a.tabs = []Tab{{Kind: TabThread, S: s}, {Kind: TabFile, Path: "file.go"}}
	renderRow := func() *image.RGBA {
		return ui.Render(func() {
			a.sessionRow(s.Info.ID, 12)
		}, 240, 32, 1)
	}
	a.activateTab(0)
	selected := renderRow()
	a.activateTab(1)
	if !bytes.Equal(selected.Pix, renderRow().Pix) {
		t.Fatal("switching to a file changed the sidebar selection")
	}
	a.closeOtherTabsNow()
	if bytes.Equal(selected.Pix, renderRow().Pix) {
		t.Fatal("closing the conversation tab kept the sidebar selection")
	}
}
