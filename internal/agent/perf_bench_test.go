package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"my-codex/internal/codex"
	"my-codex/internal/workspace"
)

// perfApp is a window state with a conversation long enough that per-frame
// work over the transcript shows up in a profile.
func perfApp(tb testing.TB, turns int) *App {
	tb.Helper()
	a := New()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		tb.Fatal(err)
	}
	a.cwd = root
	a.conn = ConnReady
	a.page = PageChat
	// The headless loop is not the app's main thread, and asking AppKit for
	// the system appearance from it would wait for that thread forever.
	a.themeMode = "light"
	info := codex.SessionInfo{ID: "thr_perf", CWD: a.cwd, Name: "性能基准", UpdatedAt: time.Now()}
	s := a.ensureSession(info)
	a.current = s
	s.finishedTurns = map[string]finishedTurn{}
	a.tabs = []Tab{{Kind: TabThread, S: s}}
	a.tabIndex = 0
	for i := range turns {
		turn := fmt.Sprintf("t%d", i)
		user := &codex.Item{ID: fmt.Sprintf("u%d", i), TurnID: turn, Kind: codex.KindUserMessage, Complete: true,
			Text: "把这一段的双向绑定改成显式赋值，顺手补一个测试。"}
		answer := &codex.Item{ID: fmt.Sprintf("a%d", i), TurnID: turn, Kind: codex.KindAgentMessage, Complete: true,
			Phase: "final_answer",
			Text:  "已经改好了。`render()` 现在只读一次状态：\n\n```go\nfunc render(s State) View {\n\treturn View{Title: s.Title}\n}\n```\n\n- 去掉了一个多余的 `sync.Map`\n- 顺手补上 `TestRenderReadsStateOnce`\n"}
		cmd := &codex.Item{ID: fmt.Sprintf("c%d", i), TurnID: turn, Kind: codex.KindCommand, Complete: true,
			Command: "go test ./...", Status: "completed", Duration: 900 * time.Millisecond,
			Output: "ok  \tmy-codex/internal/agent\t1.204s\nok  \tmy-codex/internal/workspace\t0.421s"}
		a.upsert(s, user)
		a.upsert(s, cmd)
		a.upsert(s, answer)
		s.finishedTurns[turn] = finishedTurn{status: "completed", duration: 12 * time.Second}
	}
	s.list.ScrollTo(0, style.Start)
	return a
}

// TestPerfFrames draws frames of the app and reports what each costs, for
// profiling by hand:
//
//	MYCODEX_PERF=1 go test ./internal/agent -run TestPerfFrames -v \
//	  -cpuprofile /tmp/cpu.out -memprofile /tmp/mem.out
func TestPerfFrames(t *testing.T) {
	if os.Getenv("MYCODEX_PERF") == "" {
		t.Skip("set MYCODEX_PERF=1 to draw frames")
	}
	cases := []struct {
		name  string
		build func(*App)
	}{
		{"chat", func(a *App) {}},
		{"home", func(a *App) {
			a.tabIndex = -1
			a.page = PageHome
			a.current = nil
		}},
		{"search", func(a *App) {
			a.panel = PanelSearch
			a.findQuery = "Panel"
			a.findRes = workspace.Result{Query: "Panel", Files: 40, Hits: make([]workspace.Hit, 0, 400)}
			for i := range 400 {
				a.findRes.Hits = append(a.findRes.Hits, workspace.Hit{
					Path: fmt.Sprintf("internal/agent/file%02d.go", i%40), Line: i + 1,
					Text: "\ta.railView(c, kit.GitBranch, \"源代码管理\", PanelGit)",
				})
			}
		}},
		{"git", func(a *App) {
			a.panel = PanelGit
			a.git = workspace.Status{Repo: true, Root: a.cwd, Branch: "main", Ahead: 1}
			for i := range 120 {
				a.git.Changed = append(a.git.Changed, workspace.Change{
					Path: fmt.Sprintf("internal/agent/file%03d.go", i), XY: " M", Adds: i % 30, Dels: i % 7,
				})
			}
			a.gitLog = make([]workspace.CommitEntry, 0, 40)
			for i := range 40 {
				a.gitLog = append(a.gitLog, workspace.CommitEntry{Short: fmt.Sprintf("%07x", i), Subject: "改一改这一处的对齐", Author: "JJ", When: time.Now()})
			}
		}},
		{"terminal", func(a *App) {
			a.termOpen = true
		}},
		{"explorer", func(a *App) {
			a.panel = PanelExplorer
			if entries, err := workspace.ReadDir(a.cwd); err == nil {
				a.tree[a.cwd] = entries
				for _, e := range entries {
					if e.Dir && (e.Name == "internal" || e.Name == "docs") {
						a.expanded[e.Path] = true
						if sub, serr := workspace.ReadDir(e.Path); serr == nil {
							a.tree[e.Path] = sub
						}
					}
				}
			}
		}},
	}
	turns := 60
	if v := os.Getenv("MYCODEX_PERF_TURNS"); v != "" {
		turns, _ = strconv.Atoi(v)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := perfApp(t, turns)
			a.panel = PanelNone
			tc.build(a)
			// One Tester draws every frame into the same surface; Render
			// would allocate a 2x RGBA of the whole window for each.
			// This measures a forced window rebuild. BenchmarkChatDelta
			// exercises the normal notification path instead.
			tt := ui.NewTester(a.view, 1180, 820)
			tt.SetScale(2)
			tt.Frame()
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			const frames = 60
			for range frames {
				a.refresh()
				tt.Frame()
			}
			per := time.Since(start) / frames
			runtime.ReadMemStats(&after)
			t.Logf("%s: %v/frame, %d B/frame allocated",
				tc.name, per, (after.TotalAlloc-before.TotalAlloc)/frames)
		})
	}
}

func BenchmarkChatGroups(b *testing.B) {
	a := perfApp(b, 300)
	s := a.current
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if got := chatGroups(s); len(got) == 0 {
			b.Fatal("no groups")
		}
	}
}

func BenchmarkSidebarGroups(b *testing.B) {
	a := perfApp(b, 1)
	for i := range 400 {
		id := fmt.Sprintf("thr_%d", i)
		a.sessions[id] = &Session{Info: codex.SessionInfo{ID: id, CWD: "/projects/p" + strings.Repeat("x", i%7), Name: fmt.Sprintf("会话 %d", i), UpdatedAt: time.Now()}}
		a.order = append(a.order, id)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if got := a.groups(); len(got) == 0 {
			b.Fatal("no groups")
		}
	}
}

// BenchmarkChatDelta delivers an event and gives MyGo a frame to process it.
// Both items already exist, so these are steady-state deltas, not new rows.
func BenchmarkChatDelta(b *testing.B) {
	for _, tc := range []struct {
		name, method string
		kind         codex.ItemKind
	}{
		{"hidden-reasoning", "item/reasoning/textDelta", codex.KindReasoning},
		{"folded-command", "item/commandExecution/outputDelta", codex.KindCommand},
	} {
		b.Run(tc.name, func(b *testing.B) {
			a := perfApp(b, 300)
			s := a.current
			s.Active, s.TurnID = true, "live"
			it := &codex.Item{Kind: tc.kind, ID: "stream", TurnID: "live"}
			if tc.kind == codex.KindCommand {
				it.Command = "go test ./..."
			}
			a.upsert(s, it)
			s.list.ScrollToEnd()
			tt := ui.NewTesterWith(a.mount(a.chat), 760, 650, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			data := []byte(`{"threadId":"thr_perf","turnId":"live","itemId":"stream","delta":"fragment "}`)
			a.onNotify(tc.method, data)
			tt.Frame()
			b.ReportAllocs()
			for b.Loop() {
				a.onNotify(tc.method, data)
				tt.Frame()
			}
		})
	}
}

// Include the cost of rebuilding Git's index as well as querying it for
// every visible directory after a workspace update.
func BenchmarkExplorerGitMarks(b *testing.B) {
	a := New()
	a.git = workspace.Status{Root: b.TempDir(), Repo: true}
	dirs := make([]string, 500)
	for i := range dirs {
		dirs[i] = filepath.Join(a.git.Root, fmt.Sprintf("dir%d", i))
	}
	for i := range 1000 {
		a.git.Changed = append(a.git.Changed, workspace.Change{Path: fmt.Sprintf("dir%d/sub/file%d.go", i%100, i)})
	}
	b.ReportAllocs()
	for b.Loop() {
		a.markChanges()
		count := 0
		for _, dir := range dirs {
			if a.dirChanged(dir) {
				count++
			}
		}
		if count != 100 {
			b.Fatal(count)
		}
	}
}
