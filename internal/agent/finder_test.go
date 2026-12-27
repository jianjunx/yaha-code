package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"my-codex/internal/workspace"
)

func TestSearchFollowsUnsavedEdits(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(flushState)
	const original = "needle one\nneedle two\n"
	a, tab := fileTab(t, "notes.txt", original)
	a.themeMode, a.autoSave = "light", "off"
	a.panel, a.findQuery, a.tabIndex = PanelSearch, "needle", -1
	a.findRes = workspace.Search(context.Background(), a.cwd, a.findQuery, a.findOpts, findLimit)
	tt := ui.NewTester(a.view, 1320, 700)
	pick(t, tt, "notes.txt:1")
	if !tab.Ed.Focused() {
		t.Fatal("search hit did not focus the editor")
	}
	replace := func(text string) {
		tt.Key(primaryModifier(), ui.KeyA)
		tt.Type(text)
		tt.Advance(250 * time.Millisecond)
	}
	check := func(summary string) {
		t.Helper()
		for range 100 {
			tt.Frame()
			if tt.HasExactText(summary) {
				if !tab.Ed.Focused() {
					t.Fatal("results took keyboard focus from editor")
				}
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("missing %s, editor=%q, results=%+v", summary, tab.Ed.Buffer.String(), a.findRows)
	}
	replace("done\nextra line\nneedle two")
	check("1 个结果 · 1 个文件")
	if len(a.findRows) != 2 || a.findRows[1].hit.Line != 3 || a.findRows[1].hit.Text != "needle two" {
		t.Fatalf("wrong remaining hit: %+v", a.findRows)
	}
	replace("done")
	check("0 个结果 · 0 个文件")
	if !tt.HasExactText("没有匹配的内容") {
		t.Fatal("missing no results message")
	}
	tt.Key(primaryModifier(), ui.KeyA)
	tt.Type(original)
	// A fast save can mark the buffer clean before the debounce expires.
	// The original disk search is still correct, so it won't publish again.
	tt.Frame()
	tab.saved = tab.Ed.Buffer.Version()
	tt.Advance(250 * time.Millisecond)
	check("2 个结果 · 1 个文件")
	replace("needle one")
	check("1 个结果 · 1 个文件")
	if data, err := os.ReadFile(tab.Path); err != nil || string(data) != original || !tab.dirty() {
		t.Fatalf("live search changed the file: %q, %v", data, err)
	}
}

func TestSearchKeepsEditsAcrossTabsAndDropsStaleScans(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(flushState)
	a, _ := fileTab(t, "one.txt", "needle")
	a.themeMode, a.autoSave = "light", "off"
	a.panel, a.findQuery = PanelSearch, "needle"
	path := filepath.Join(a.cwd, "two.txt")
	if err := os.WriteFile(path, []byte("needle"), 0600); err != nil {
		t.Fatal(err)
	}
	ed := a.codeState(path, 0, false, "needle")
	a.tabs = append(a.tabs, Tab{Kind: TabFile, Path: path, Ed: ed, saved: ed.Buffer.Version()})
	a.findRes = workspace.Search(context.Background(), a.cwd, a.findQuery, a.findOpts, findLimit)
	a.tabIndex = -1
	tt := ui.NewTester(a.view, 1320, 700)
	pick(t, tt, "one.txt:1")
	tt.Key(primaryModifier(), ui.KeyA)
	tt.Type("done")
	if a.tabs[0].Ed.Buffer.String() != "done" {
		t.Fatalf("first editor did not take input: %q", a.tabs[0].Ed.Buffer.String())
	}
	// Switch files before the first editor's timer fires.
	pick(t, tt, "two.txt:1")
	tt.Key(primaryModifier(), ui.KeyA)
	tt.Type("second needle")
	tt.Advance(250 * time.Millisecond)
	for range 100 {
		tt.Frame()
		if len(a.findRows) == 2 && a.findRows[1].hit.Text == "second needle" {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if len(a.findRows) != 2 || a.findRows[1].hit.Text != "second needle" || a.findRows[1].hit.Path != "two.txt" {
		t.Fatalf("wrong result across tabs: %+v", a.findRows)
	}
	tt.Type(" changed")
	pick(t, tt, "清空")
	tt.Advance(time.Second)
	if len(a.findRows) != 0 || a.findQuery != "" || tt.HasExactText("two.txt:1") {
		t.Fatal("late edit restored cleared search")
	}
}
