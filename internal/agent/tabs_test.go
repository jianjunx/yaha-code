package agent

import (
	"path/filepath"
	"testing"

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
