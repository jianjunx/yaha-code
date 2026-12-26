package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"my-codex/internal/codex"
)

func TestMentionMatches(t *testing.T) {
	files := []string{"src/home.go", "home.go", "internal/agent/home.go", ".codex/hooks.json", "ignored/config.go", "src/财务报表.go", "home.go.bak"}
	for query, want := range map[string]string{"home.go": "home.go", "HOME": "home.go", "./internal/agent/home.go": "internal/agent/home.go", "i/a/hg": "internal/agent/home.go", ".codex": ".codex/hooks.json", "财务": "src/财务报表.go", "ignored/config": "ignored/config.go"} {
		got := mentionMatches(files, query)
		if len(got) == 0 || got[0] != want {
			t.Errorf("%q = %v, want %s first", query, got, want)
		}
	}
	if got := mentionMatches(files, "no-such-file"); len(got) != 0 {
		t.Fatalf("unexpected match: %v", got)
	}
	many := make([]string, 100)
	for i := range many {
		many[i] = fmt.Sprintf("file%03d.go", i)
	}
	if got := mentionMatches(many, ""); len(got) != 30 {
		t.Fatalf("empty query produced %d suggestions", len(got))
	}
	a := New()
	a.cwd = t.TempDir()
	a.mentionIndex = mentionIndex{root: a.cwd, files: files, loaded: time.Now()}
	a.draft = "@" + filepath.Join(a.cwd, "ignored", "config.go")
	a.searchMention()
	if !slices.Equal(a.mentionFiles, []string{"ignored/config.go"}) {
		t.Fatalf("absolute path did not resolve: %v", a.mentionFiles)
	}
	a.cwd = t.TempDir()
	a.draft = "@home"
	a.searchMention()
	if len(a.mentionFiles) != 0 {
		t.Fatal("previous project's files leaked into suggestions")
	}
}

func TestDollarCatalogCache(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	skill := codex.UserPart{Type: "skill", Name: "review", Path: "/skills/review/SKILL.md"}
	a.dollars = dollarPicker{root: a.cwd, loaded: time.Now(), items: []codex.UserPart{skill}, generation: 7}
	for range 3 {
		a.draft = "$"
		a.updateDollarPicker()
		if a.dollars.generation != 7 || len(a.composerOptions(a.draft)) != 1 || a.dollars.failed {
			t.Fatal("reopening $ discarded the warm catalog")
		}
		a.draft = ""
		a.updateDollarPicker()
	}
	a.current = &Session{Info: codex.SessionInfo{ID: "another-thread"}}
	a.dollars.items = append(a.dollars.items, codex.UserPart{Type: "mention", Name: "Old app", Path: "app://old"})
	a.ensureDollarCatalog()
	if !slices.Equal(a.dollars.items, []codex.UserPart{skill}) || a.dollars.thread != "another-thread" {
		t.Fatal("thread switch lost shared catalogs or kept old thread apps")
	}
}

func TestLargeDollarPickerKeyboardAndCommands(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	a.dollars = dollarPicker{root: a.cwd, loaded: time.Now()}
	for i := range 600 {
		a.dollars.items = append(a.dollars.items, codex.UserPart{Type: "skill", Name: fmt.Sprintf("skill%03d", i), Path: fmt.Sprintf("/skills/%d/SKILL.md", i)})
	}
	tt := ui.NewTester(a.mount(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.End)).Children(func() { a.composer() })
	}), 620, 470)
	if err := tt.Click("描述你要做的事"); err != nil {
		t.Fatal(err)
	}
	tt.Type("$")
	for range 25 {
		tt.Key(0, ui.KeyDown)
	}
	if !tt.HasText("$skill025") {
		t.Fatal("keyboard did not scroll the virtual list to the selected result", a.pickerIndex, tt.Texts())
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "picker-large-catalog.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := pngEncode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(0, ui.KeyTab)
	if prompt, _ := composerPrompt(a.draft); prompt != "$skill025" || a.pickerOpen {
		t.Fatalf("selection failed: %q", a.draft)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("/")
	if !tt.HasText("/new") || !tt.HasText("/copy") {
		t.Fatal("local commands did not appear immediately after the large catalog")
	}
}

func BenchmarkMentionMatches(b *testing.B) {
	files := make([]string, 20000)
	for i := range files {
		files[i] = fmt.Sprintf("src/package%05d/component.go", i)
	}
	for _, query := range []string{"", "component", "p015/cg"} {
		b.Run(query, func(b *testing.B) {
			for b.Loop() {
				mentionMatches(files, query)
			}
		})
	}
}

func TestMentionIndexInvalidation(t *testing.T) {
	cancelled := false
	state := mentionIndex{root: "/project", busy: true, loaded: time.Now(), generation: 3, cancel: func() { cancelled = true }}
	state.invalidate()
	if !cancelled || state.busy || !state.loaded.IsZero() || state.generation != 4 {
		t.Fatalf("invalidated state = %+v", state)
	}
}
