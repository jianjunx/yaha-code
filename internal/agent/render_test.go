package agent

import (
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/deepseek"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// TestRenderScreens draws the app's states to PNGs for visual review:
//
//	MYCODEX_RENDER=/tmp/shots go test ./internal/agent -run TestRenderScreens
func pngEncode(f *os.File, img *image.RGBA) error { return png.Encode(f, img) }

func TestRenderScreens(t *testing.T) {
	dir := os.Getenv("MYCODEX_RENDER")
	if dir == "" {
		t.Skip("set MYCODEX_RENDER=/some/dir to write PNGs")
	}
	a := New()
	a.collapsed = false
	a.sideW = defaultSidebarWidth
	a.cwd = "/Users/jj/Documents/projects/my-codex"
	a.conn = ConnReady
	a.agent = agentapi.KindCodex
	for _, kind := range engineKinds {
		a.backends[kind] = stubEngine{kind}
	}
	a.cli = a.backends[a.agent]
	a.account = codex.Account{Type: "chatgpt", Email: "liuwei99120@gmail.com", PlanType: "pro"}
	a.models = []codex.Model{
		{Model: "gpt-6.1-terra", DisplayName: "GPT-6.1 Terra", IsDefault: true, Description: "日常默认，速度快"},
		{Model: "gpt-6.1-sol", DisplayName: "GPT-6.1 Sol", Description: "更强的推理"},
	}
	a.model = "gpt-6.1-terra"
	a.effort = "low"
	a.themeMode = "light"

	write := func(name string, w, h int) {
		img := ui.Render(a.view, w, h, 2)
		f, err := os.Create(dir + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := pngEncode(f, img); err != nil {
			t.Fatal(err)
		}
	}

	write("home.png", 1180, 820)

	// The same screen in the dark palette, which every state also gets so
	// both modes are reviewed side by side.
	writeDark := func(name string, w, h int) {
		a.themeMode = "dark"
		write(name, w, h)
		a.themeMode = "light"
	}
	writeDark("home-dark.png", 1180, 820)

	original := a
	a = New()
	a.cwd, a.agent, a.backends, a.cli, a.conn = original.cwd, dshKind, original.backends, original.backends[dshKind], ConnReady
	a.collapsed, a.themeMode = true, "light"
	a.gitWorkdir, a.git.Repo, a.git.Branch = a.cwd, true, "feature/v0.2.0"
	for _, state := range []string{"off", "on"} {
		a.dshTeam = state
		write("team-"+state+".png", 800, 440)
		writeDark("team-"+state+"-dark.png", 800, 440)
	}
	a = original

	// Check the installation and upgrade actions together in a small window.
	delete(a.backends, agentapi.KindDeepSeek)
	u := a.updateFor(agentapi.KindClaude)
	u.current, u.latest = "2.1.0", "2.2.0"
	a.agentPickerOpen = true
	write("picker.png", 960, 560)
	writeDark("picker-dark.png", 960, 560)
	a.agentPickerOpen = false
	a.backends[agentapi.KindDeepSeek] = stubEngine{agentapi.KindDeepSeek}
	delete(a.engineUpdates, agentapi.KindClaude)

	// The composer with attachments and a draft.
	a.draft = "看这张截图，把工具栏的对齐问题改掉"
	a.attachments = []Attachment{
		{Path: "/Users/jj/Desktop/Clipboard_Screenshot.png", Name: "Clipboard_Screenshot.png", Image: true},
		{Path: "/Users/jj/Documents/projects/my-codex/internal/agent/chat.go", Name: "chat.go"},
	}
	write("compose.png", 1180, 820)
	a.draft = ""
	a.attachments = nil

	// A conversation with the pieces the agent produces.
	info := codex.SessionInfo{
		ID: "thr_demo", Agent: string(a.agent), CWD: a.cwd, Branch: "feature/1.1.25",
		Preview: "帮我加一个 /healthz 探针", Name: "加一个 /healthz 探针",
		UpdatedAt: time.Now(),
	}
	s := a.ensureSession(info)
	s.Info.ID = info.ID

	// The sidebar of a working account: a few projects, newest first, plus a
	// running one so its dot shows.
	other := []codex.SessionInfo{
		{ID: "thr_fes", CWD: "/Users/jj/Documents/projects/fes-mcp", Name: "清理 OpenWrt 存储与下载服务", UpdatedAt: time.Now().Add(-25 * time.Minute)},
		{ID: "thr_fes2", CWD: "/Users/jj/Documents/projects/fes-mcp", Name: "修复切回当天桌面失败", UpdatedAt: time.Now().Add(-72 * time.Hour)},
		{ID: "thr_nex", CWD: "/Users/jj/Documents/projects/nex", Name: "统一错误弹窗提示", UpdatedAt: time.Now().Add(-3 * 24 * time.Hour)},
		{ID: "thr_nex2", CWD: "/Users/jj/Documents/projects/nex", Name: "Check Git status", UpdatedAt: time.Now().Add(-4 * 24 * time.Hour)},
	}
	for i, o := range other {
		o.Agent = string(engineKinds[i%len(engineKinds)])
		a.ensureSession(o)
	}
	a.order = []string{"thr_demo", "thr_fes", "thr_fes2", "thr_nex", "thr_nex2"}
	a.sessions["thr_fes"].Active = true
	a.current = s
	a.page = PageChat
	a.tabs = []Tab{{Kind: TabThread, S: s}}
	a.tabIndex = 0
	a.archived = []codex.SessionInfo{
		{ID: "thr_old", CWD: a.cwd, Name: "归档的旧会话", UpdatedAt: time.Now().Add(-72 * time.Hour)},
	}
	s.list.FollowEnd = false
	s.list.ScrollTo(0, style.Start)

	add := func(it *codex.Item) {
		it.Complete = true
		a.upsert(s, it)
	}
	add(&codex.Item{
		ID: "u1", Kind: codex.KindUserMessage, Complete: true,
		Text: "帮我在这套项目里加一个 /healthz 探针，并补上测试。",
	})
	add(&codex.Item{
		ID: "r1", Kind: codex.KindReasoning, Complete: true,
		Summary: []string{"先看 server 的启动方式，找到注册路由的位置。\n然后加一个 handler 和对应的测试，最后跑一遍测试。"},
	})
	add(&codex.Item{
		ID: "c1", Kind: codex.KindCommand, Complete: true,
		Command: "rg -n \"HandleFunc|mux\" internal/ | head -20", Status: "completed",
		Duration: 320 * time.Millisecond,
		Output:   "internal/server/routes.go:14:  mux.HandleFunc(\"/healthz\", health)\ninternal/server/routes.go:22:  mux.HandleFunc(\"/v1/chat\", chat)\ninternal/server/server.go:41:  http.ListenAndServe(addr, mux)",
	})
	s.output["c1"] = true
	add(&codex.Item{
		ID: "c2", Kind: codex.KindCommand, Complete: false,
		Command: "go test ./internal/server -run TestHealth", Status: "inProgress",
	})

	md := "探针已经加好了。路由在一个地方注册，`/healthz` 放在它旁边：\n\n" +
		"```go\nfunc health(w http.ResponseWriter, r *http.Request) {\n\tw.Header().Set(\"Content-Type\", \"application/json\")\n\tio.WriteString(w, `{\"status\":\"ok\"}`)\n}\n```\n\n" +
		"- 只返回 `200` 与一个很小的 JSON，不碰数据库\n- 在 `routes.go` 里注册，避免测试里漏掉\n\n" +
		"| 检查 | 结果 |\n|---|:--:|\n| `go test ./...` | 通过 |\n| 超时设置 | 2s |\n\n" +
		"> 部署时把探针指向 `/healthz`，不要复用业务接口。\n"
	add(&codex.Item{ID: "a1", Kind: codex.KindAgentMessage, Complete: true, Text: md, Phase: "final_answer"})
	add(&codex.Item{
		ID: "f1", Kind: codex.KindFileChange, Complete: true, Status: "completed",
		Changes: []codex.Change{{
			Path: "/Users/jj/Documents/projects/my-codex/internal/server/routes.go",
			Kind: "update",
			Diff: "@@ -10,6 +10,11 @@ func New() *http.ServeMux {\n \tmux := http.NewServeMux()\n+\tmux.HandleFunc(\"/healthz\", health)\n \tmux.HandleFunc(\"/v1/chat\", chat)\n-\tmux.HandleFunc(\"/v1/models\", models)\n+\treturn mux\n }\n",
		}},
	})
	s.output["f1"] = true
	s.Plan = []codex.TurnPlanStep{
		{Step: "找到路由注册的位置", Status: "completed"},
		{Step: "添加 /healthz handler", Status: "completed"},
		{Step: "补测试并跑一遍", Status: "inProgress"},
	}
	s.Active = true
	s.started = time.Now().Add(-8 * time.Second)
	s.Usage = codex.TokenUsage{InputTokens: 17149, OutputTokens: 429, ContextWindow: 475_000}

	// A project with a long tail: the first groupLimit conversations, then
	// 更多 holding the rest — and the same list once it is clicked.
	tail := []codex.SessionInfo{
		{ID: "thr_t1", CWD: a.cwd, Name: "修复结算链路全屏权限错误", UpdatedAt: time.Now().Add(-40 * time.Minute)},
		{ID: "thr_t2", CWD: a.cwd, Name: "更早 FBU 费用分摊报表字段名", UpdatedAt: time.Now().Add(-2 * time.Hour)},
		{ID: "thr_t3", CWD: a.cwd, Name: "查找币种下拉接口地址", UpdatedAt: time.Now().Add(-5 * time.Hour)},
		{ID: "thr_t4", CWD: a.cwd, Name: "FBU 费用分摊报表接口地址", UpdatedAt: time.Now().Add(-26 * time.Hour)},
		{ID: "thr_t5", CWD: a.cwd, Name: "排查导入模板无法下载", UpdatedAt: time.Now().Add(-30 * time.Hour)},
		{ID: "thr_t6", CWD: a.cwd, Name: "排查 IsMerger 参数代理异常", UpdatedAt: time.Now().Add(-45 * time.Hour)},
		{ID: "thr_t7", CWD: a.cwd, Name: "评估 PHP 昨日披露漏洞", UpdatedAt: time.Now().Add(-50 * time.Hour)},
		{ID: "thr_t8", CWD: a.cwd, Name: "提交 Git 暂存更改", UpdatedAt: time.Now().Add(-60 * time.Hour)},
	}
	for i, o := range tail {
		o.Agent = string(engineKinds[(i+1)%len(engineKinds)])
		a.ensureSession(o)
		a.order = append(a.order, o.ID)
	}
	write("group-folded.png", 1180, 820)
	a.groupExpanded[a.cwd] = true
	write("group-open.png", 1180, 820)
	a.groupExpanded = map[string]bool{}

	// The sidebar's search field: its single line has to sit in the middle of
	// the room the field leaves it.
	a.searching = true
	write("search.png", 1180, 820)
	a.searching = false

	// 最近 unfolded, with the archive showing.
	a.recentOpen = true
	a.recentArchived = true
	write("recent.png", 1180, 820)
	a.recentOpen = false
	a.recentArchived = false

	write("chat.png", 1180, 820)
	write("chat-tall.png", 1180, 1500)
	writeDark("chat-dark.png", 1180, 820)
	writeDark("chat-dark-tall.png", 1180, 1500)

	// The right strip: files, search, and the repository.
	a.gitMarks = map[string]workspace.Change{}
	a.git = workspace.Status{
		Repo: true, Root: a.cwd, Branch: "main", Ahead: 1,
		Staged: []workspace.Change{
			{Path: "internal/agent/panel.go", XY: "M ", Adds: 214},
		},
		Changed: []workspace.Change{
			{Path: "internal/agent/app.go", XY: " M", Adds: 8, Dels: 2},
			{Path: "internal/agent/chat.go", XY: " M", Adds: 3, Dels: 1},
			{Path: "internal/kit/icons.go", XY: " M", Adds: 11},
		},
		Untracked: []workspace.Change{
			{Path: "internal/agent/terminal.go", XY: "??"},
			{Path: "internal/workspace/git.go", XY: "??"},
		},
	}
	a.gitLog = []workspace.CommitEntry{
		{Hash: "9f2c1ab4c7d0", Short: "9f2c1ab", Subject: "add /healthz probe and its test", Author: "JJ", When: time.Now().Add(-2 * time.Hour)},
		{Hash: "3a71de9b55f1", Short: "3a71de9", Subject: "trim the activity rail to 42", Author: "JJ", When: time.Now().Add(-26 * time.Hour)},
		{Hash: "c04b8ee21d3a", Short: "c04b8ee", Subject: "dark palette for every surface", Author: "JJ", When: time.Now().Add(-50 * time.Hour)},
	}
	a.markChanges()
	entries, err := workspace.ReadDir(a.cwd)
	if err == nil {
		a.tree[a.cwd] = entries
		for _, e := range entries {
			if !e.Dir || (e.Name != "internal" && e.Name != "cmd") {
				continue
			}
			a.expanded[e.Path] = true
			if sub, serr := workspace.ReadDir(e.Path); serr == nil {
				a.tree[e.Path] = sub
				if e.Name == "internal" {
					for _, sub2 := range sub {
						if sub2.Dir && sub2.Name == "agent" {
							a.expanded[sub2.Path] = true
							if leaf, lerr := workspace.ReadDir(sub2.Path); lerr == nil {
								a.tree[sub2.Path] = leaf
							}
						}
					}
				}
			}
		}
	} else {
		t.Logf("read dir: %v", err)
	}
	a.panel = PanelExplorer
	write("panel-files.png", 1180, 820)
	writeDark("panel-files-dark.png", 1180, 820)

	a.panel = PanelSearch
	a.findQuery = "PanelGit"
	a.findRes = workspace.Result{
		Query: "PanelGit", Files: 3, Took: 43 * time.Millisecond,
		Hits: []workspace.Hit{
			{Path: "internal/agent/panel.go", Line: 8, Text: "\tPanelGit"},
			{Path: "internal/agent/panel.go", Line: 61, Text: "\ta.railView(c, kit.GitBranch, \"源代码管理\", PanelGit)"},
			{Path: "internal/agent/panel.go", Line: 176, Text: "\tcase PanelGit:"},
			{Path: "internal/agent/gitpanel.go", Line: 12, Text: "func (a *App) refreshGit() {"},
			{Path: "internal/agent/app.go", Line: 1015, Text: "\tif a.panel == PanelGit {"},
		},
	}
	write("panel-search.png", 1180, 820)
	writeDark("panel-search-dark.png", 1180, 820)

	// The same search with the replacement unfolded, and with the filters
	// row under the fields.
	a.findReplaceOpen = true
	a.findReplace = "PanelGit"
	write("panel-search-replace.png", 1180, 820)
	writeDark("panel-search-replace-dark.png", 1180, 820)
	a.findReplaceOpen = false
	a.findReplace = ""
	a.findFiltersOpen = true
	write("panel-search-filters.png", 1180, 820)
	writeDark("panel-search-filters-dark.png", 1180, 820)
	a.findFiltersOpen = false

	a.panel = PanelGit
	a.findQuery = ""
	write("panel-git.png", 1180, 820)
	writeDark("panel-git-dark.png", 1180, 820)

	// The same panel with a repository behind it: a branch, one staged
	// file, changed and untracked ones, and a draft message. The root has
	// to exist on this machine, not only in the app's story.
	root, _ := os.Getwd()
	a.git = workspace.Status{
		Repo: true, Root: root, Branch: "feature/v0.0.1",
		Upstream: "origin/feature/v0.0.1", Ahead: 1,
		Staged: []workspace.Change{
			{Path: "internal/agent/finder.go", XY: "M ", Staged: true},
		},
		Changed: []workspace.Change{
			{Path: "internal/agent/gitpanel.go", XY: " M"},
			{Path: "docs/design-language.md", XY: " M"},
			{Path: "internal/agent/render_test.go", XY: " M"},
			{Path: "docs/a-rather-long-documentation-page-name.md", XY: " M"},
		},
		Untracked: []workspace.Change{
			{Path: "docs/new-notes.md", XY: "??", Untracked: true},
		},
	}
	a.gitLog = []workspace.CommitEntry{
		{Hash: "c1a8b22", Short: "c1a8b22", Author: "jj",
			Subject: "feat: 搜索面板改成编辑器形态，选项收进框内", When: time.Now().Add(-40 * time.Minute)},
		{Hash: "746b2fb", Short: "746b2fb", Author: "jj",
			Subject: "feat: 侧栏项目列表默认 5 条", When: time.Now().Add(-3 * time.Hour)},
	}
	a.gitHistoryOpen = true
	a.commitDraft = "feat: 源代码管理面板按编辑器重排"
	a.markChanges()
	write("panel-git-filled.png", 1180, 820)
	writeDark("panel-git-filled-dark.png", 1180, 820)

	// The branch card, as the panel's "…" menu opens it: a field and the
	// branches it filters, with the current one marked.
	a.branches = []string{"feature/v0.0.1", "main", "feat/search-panel", "fix/terminal-focus"}
	a.remotes = []string{"origin/main", "origin/feat/branch-picker", "origin/release/1.0"}
	a.openGitQuick("checkout")
	a.gitQuick.value = "f"
	write("panel-git-branch.png", 1180, 820)
	writeDark("panel-git-branch-dark.png", 1180, 820)
	a.closeGitQuick()
	a.branches = nil
	a.remotes = nil
	a.git = workspace.Status{}
	a.gitLog = nil
	a.commitDraft = ""
	a.gitHistoryOpen = false

	// A changed file, as a tab shows it: the whole file with its changes.
	if body, err := os.ReadFile(a.cwd + "/internal/agent/tabs.go"); err == nil {
		head := strings.Join(strings.Split(string(body), "\n")[:70], "\n")
		// The file as it was before this round: the const had another name,
		// and the comment another wording.
		old := strings.Replace(head, "\tTabDiff\n", "\tTabImage\n", 1)
		old = strings.Replace(old, "They share one strip at the top of the page",
			"They share a strip above the page", 1)
		lang := editor.LanguageFor("tabs.go")
		ob, nb := editor.NewBuffer(old), editor.NewBuffer(head)
		ob.SetLanguage(lang)
		nb.SetLanguage(lang)
		d := &editor.DiffState{
			Old: ob, New: nb, Layout: editor.DiffUnified,
			Font: codeFont(), LineHeight: codeLineHeight, Wrap: true,
			RenderSeparator: diffSeparator, RenderFindBar: styledFindBar,
		}
		a.tabs = append(a.tabs, Tab{
			Kind: TabDiff, Path: "internal/agent/tabs.go", Wrap: true,
			Diffs: []*editor.DiffState{d},
		})
		a.tabIndex = len(a.tabs) - 1
		write("panel-diff.png", 1180, 820)
		writeDark("panel-diff-dark.png", 1180, 820)
	}

	// A file in a tab, with the line a search hit pointed at.
	if body, err := os.ReadFile(a.cwd + "/internal/agent/tabs.go"); err == nil {
		path := a.cwd + "/internal/agent/tabs.go"
		a.tabs = append(a.tabs, Tab{
			Kind: TabFile, Path: path, Line: 40, Wrap: true,
			Ed: a.codeState(path, 40, true, string(body)),
		})
		a.tabIndex = len(a.tabs) - 1
		write("panel-file.png", 1180, 820)
		writeDark("panel-file-dark.png", 1180, 820)
	}
	// The demo tabs above only exist where the repo was read from; on any
	// other machine the strip keeps the conversation it started with.
	if len(a.tabs) > 2 {
		a.tabs = a.tabs[:2]
	}
	a.tabIndex = 0
	a.panel = PanelNone

	// The terminal drawer under the conversation.
	a.termOpen = true
	output := "> git status -sb\r\n## main...origin/main\r\n M internal/agent/app.go\r\n> go test ./...\r\nok internal/agent\r\nok internal/codex\r\n> "
	term := &termTab{Name: "zsh", Term: terminalFixture(t, output), Hold: true}
	a.terms = []*termTab{term}
	a.termIndex = 0
	write("chat-terminal.png", 1180, 900)
	writeDark("chat-terminal-dark.png", 1180, 900)

	// The approval card.
	a.approvals = []*Approval{{
		ReqID: 9, Kind: "command", Title: "运行命令",
		Detail:    "go test ./... -count=1",
		Reason:    "运行全量测试需要写入构建缓存。",
		CWD:       a.cwd,
		Decisions: []string{"accept", "acceptForSession", "cancel"},
	}}
	write("approval.png", 1180, 820)
	writeDark("approval-dark.png", 1180, 820)

	// A question the agent asked mid-turn.
	a.approvals = []*Approval{{
		ReqID: 10, Kind: "userInput", Title: "选择部署方式",
		Questions: []InputQuestion{{
			ID: "q1", Question: "探针要部署到哪里？",
			Options: []InputOption{{Label: "这台机器"}, {Label: "内网 x96"}, {Label: "先不部署"}},
		}},
	}}
	write("question.png", 1180, 820)
	writeDark("question-dark.png", 1180, 820)

	// The welcome screen with the terminal open under the composer.
	a2 := New()
	a2.models = a.models
	a2.cwd = a.cwd
	a2.conn = ConnReady
	a2.agent, a2.backends, a2.cli = a.agent, a.backends, a.cli
	a2.themeMode = "light"
	a2.termOpen = true
	t2 := &termTab{Name: "zsh", Term: terminalFixture(t, output)}
	a2.terms = []*termTab{t2}
	a2.termIndex = 0
	a = a2
	write("home-terminal.png", 1180, 900)
	a2.themeMode = "dark"
	write("home-terminal-dark.png", 1180, 900)
	a2.themeMode = "light"
	a = a2

	// The welcome screen with an error banner.
	a3 := New()
	a3.cwd = a.cwd
	a3.conn = ConnFailed
	a3.themeMode = "light"
	a3.errText = "找不到 codex CLI：请安装 Codex CLI，或在设置里指定路径"
	a = a3
	write("error.png", 1180, 820)
	a3.themeMode = "dark"
	write("error-dark.png", 1180, 820)

	// The settings sheet: the appearances, the editor and the agent's
	// choices, over the window they belong to.
	a3.conn = ConnReady
	a3.agent, a3.backends, a3.cli = a2.agent, a2.backends, a2.cli
	a3.models = a2.models
	a3.engineInfos[agentapi.KindClaude] = engineInfo{models: []codex.Model{
		{DisplayName: "默认", IsDefault: true}, {Model: "sonnet", DisplayName: "Sonnet"},
		{Model: "opus", DisplayName: "Opus"}, {Model: "haiku", DisplayName: "Haiku"},
	}}
	a3.openSettings(settingsAppearance)
	a3.themeMode = "light"
	write("settings.png", 1180, 820)
	writeDark("settings-appearance-dark.png", 960, 560)
	for i, kind := range engineKinds {
		a3.selectSettingsTab(settingsFirstAgent + i)
		if kind == dshKind {
			a3.providers.data.Providers = []deepseek.Provider{
				{ID: officialDSH, Source: "acp", Inherited: true},
				{ID: "company", Source: "home", Name: "团队网关", API: "openai-completions", URL: "https://gateway.example/v1", Stored: true, Models: []deepseek.ProviderModel{{ID: "qwen", Name: "Qwen", Efforts: []string{"low", "medium", "high"}}, {ID: "glm", Name: "GLM"}}},
				{ID: "openai", Source: "web", Name: "OpenAI", Inherited: true},
			}
			a3.providers.expanded = "company"
			a3.editProvider(a3.providers.data.Providers[1], false)
			write("settings-provider.png", 1180, 820)
			writeDark("settings-provider-dark.png", 960, 560)
			a3.settingsForm.provider.models = true
			a3.settingsForm.provider.editing = 0
			a3.settingsForm.provider.advanced = true
			write("settings-provider-models.png", 1180, 820)
			picker := &modelPicker{direct: true, limit: 40}
			picker.populate([]deepseek.ProviderModel{{ID: "qwen"}, {ID: "deepseek-v4-flash", Name: "DeepSeek V4 Flash"}, {ID: "deepseek-v4-pro", Name: "DeepSeek V4 Pro"}, {ID: "glm"}, {ID: "kimi-k2.5", Name: "Kimi K2.5"}}, a3.settingsForm.provider.p.Models)
			picker.rows[0].checked = true
			picker.rows[1].checked = true
			a3.settingsForm.provider.picker = picker
			write("settings-provider-picker.png", 1180, 820)
			writeDark("settings-provider-picker-dark.png", 960, 560)
			a3.settingsForm = nil
			a3.settingsSection = sectionPlugins
			a3.dshPlugins.entries = []deepseek.Plugin{{ID: "@deepseek-ai/dsh-timeline", Title: "时间线", Enabled: true}, {ID: "@deepseek-ai/dsh-subagent-codex", Title: "Codex 子智能体", Spec: "@deepseek-ai/dsh-subagent-codex@0.3.0-rc.4"}}
			write("settings-dsh-plugins.png", 1180, 820)
			a3.settingsSection = sectionTeam
			writeDark("settings-dsh-team.png", 960, 560)
			a3.settingsSection = sectionModels
		}
		write("settings-"+string(kind)+".png", 1180, 820)
		writeDark("settings-"+string(kind)+"-dark.png", 960, 560)
		if kind == agentapi.KindClaude {
			a3.settingsSection = sectionMCP
			a3.preferences[kind] = agentapi.Preferences{Servers: []agentapi.MCPServer{
				{Name: "docs", URL: "https://example.com/mcp"}, {Name: "workspace", Command: "node", Disabled: true},
			}}
			write("settings-mcp.png", 1180, 820)
			a3.settingsForm = &settingsForm{}
			writeDark("settings-mcp-edit.png", 960, 560)
			a3.settingsForm = nil
			a3.settingsSection = sectionSkills
			a3.localSkills = localSkillList{kind: kind, root: a3.cwd, skills: []settingsSkill{
				{Name: "code-review", Path: a3.cwd + "/.claude/skills/code-review/SKILL.md"},
				{Name: "release-notes", Path: a3.cwd + "/.claude/skills/release-notes/SKILL.md"},
			}}
			write("settings-skills.png", 1180, 820)
			a3.settingsForm = &settingsForm{}
			write("settings-skill-new.png", 1180, 820)
			a3.settingsForm = nil
		}
		a3.selectAgentSection(sectionPermissions)
		write("settings-"+string(kind)+"-permissions.png", 1180, 820)
	}
	a3.selectSettingsTab(settingsFirstAgent)
	writeDark("settings-dark.png", 1180, 820)
	a3.autoSave = "delay"
	a3.selectSettingsTab(settingsEditor)
	a3.themeMode = "light"
	write("settings-editor.png", 1180, 820)
	a3.selectSettingsTab(settingsWorkspace)
	a3.themeMode = "light"
	write("settings-workspace.png", 1180, 820)
	a3.selectSettingsTab(settingsAbout)
	a3.themeMode = "dark"
	write("settings-about.png", 1180, 820)
}
