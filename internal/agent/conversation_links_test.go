package agent

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"my-codex/internal/codex"

	"github.com/egoist/mygo/ui"
)

func TestConversationFileLinks(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		target string
		path   string
		line   int
	}{
		{"docs/runner%20config.go#L12-L16", filepath.Join(dir, "docs/runner config.go"), 12},
		{"runner.go:7:2", filepath.Join(dir, "runner.go"), 7},
		{"file:///tmp/runner.go#L4", "/tmp/runner.go", 4},
		{"https://example.com/runner.go", "", 0},
		{"file://remote/tmp/runner.go", "", 0},
	}
	for _, test := range tests {
		path, line := conversationFile(dir, test.target)
		if path != test.path || line != test.line {
			t.Errorf("%q = %q:%d, want %q:%d", test.target, path, line, test.path, test.line)
		}
	}

	a := New()
	a.collapsed = true
	s := a.ensureSession(codex.SessionInfo{ID: "chat", CWD: dir})
	a.current = s
	s.Items = []*codex.Item{{
		ID: "reply", Kind: codex.KindAgentMessage, Complete: true,
		Text: "**查看** [Runner 配置](docs/runner%20config.go#L12)。",
	}}
	tt := ui.NewTester(a.mount(a.chat), 700, 400)
	r, ok := tt.Find("Runner 配置")
	if !ok {
		t.Fatal("missing formatted paragraph link")
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "message-link-hover.png")
	}
	if err := tt.Click("Runner 配置"); err != nil {
		t.Fatal(err)
	}
	tab := a.activeTab()
	if tab == nil || tab.Kind != TabFile || tab.Path != tests[0].path || tab.Line != 12 || tab.Preview {
		t.Fatalf("file link did not open a tab at line 12: %+v", tab)
	}
}

func TestMessageChipsInUserBubble(t *testing.T) {
	a := New()
	path := filepath.Join(t.TempDir(), "100% # ready.go")
	ref := codex.UserPart{Type: "skill", Name: "review", Path: "/skills/review/SKILL.md"}
	body := "查看" + fileChipText(path) + "并用 " + skillChipText(ref) + " 参考 https://example.com。"
	a.linkPreviews = map[string]*sitePreview{"https://example.com": {title: "文档站"}}
	tt := ui.NewTester(func() { a.messageText("", body, nil) }, 540, 120)
	for _, label := range []string{"文档站", "$review", filepath.Base(path)} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing %q in %v", label, tt.Texts())
		}
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "message-chips.png")
	}
	if err := tt.Click(filepath.Base(path)); err != nil {
		t.Fatal(err)
	}
	if tab := a.activeTab(); tab == nil || tab.Path != path {
		t.Fatalf("file chip opened %+v", tab)
	}
	old := messageChips("检查 @/src/main.go 和 $review，参考 www.example.com。 /hooks", []codex.UserPart{ref})
	if len(old) != 4 || old[0].kind != "file" || old[1].kind != "skill" || old[2].target != "https://www.example.com" || old[3].kind != "command" {
		t.Fatalf("history references %+v", old)
	}
}

// Plain prose has no reference syntax in it, and the scan asks the bytes
// before it runs the regexes: what a pasted address looks like in either
// case still has to be found.
func TestMessageChipsSkipPlainProse(t *testing.T) {
	if chips := messageChips("把这一段的双向绑定改成显式赋值，顺手补一个测试。", nil); len(chips) != 0 {
		t.Fatalf("plain prose made %+v", chips)
	}
	for _, text := range []string{"see HTTP://example.com now", "see WWW.example.com now"} {
		chips := messageChips(text, nil)
		if len(chips) != 1 || chips[0].kind != "link" {
			t.Fatalf("%q made %+v", text, chips)
		}
	}
}

func TestConversationMarkdownLinkOpensPreview(t *testing.T) {
	a := New()
	root := t.TempDir()

	a.openConversationLink(nil, root, "guide.MD#L4")
	tab := a.activeTab()
	if tab == nil || !tab.Preview || tab.Path != filepath.Join(root, "guide.MD") || tab.Line != 4 {
		t.Fatalf("unexpected Markdown tab: %+v", tab)
	}
	tab.Preview = false
	a.openConversationLink(nil, root, "guide.MD")
	if a.activeTab() != tab || !tab.Preview {
		t.Fatal("opening the link again should restore preview on the existing tab")
	}
}

func TestFileReferenceSurvivesConversationReload(t *testing.T) {
	a := New()
	path := filepath.Join(t.TempDir(), "设计 notes #100%.md")
	prompt, _ := composerPrompt("检查" + fileChipText(path) + "并回复")
	tt := ui.NewTester(func() { a.messageText("", prompt, nil) }, 540, 120)
	if err := tt.Click(filepath.Base(path)); err != nil {
		t.Fatal(err)
	}
	if tab := a.activeTab(); tab == nil || tab.Path != path || !tab.Preview {
		t.Fatalf("restored link opened %+v", tab)
	}
}

func TestConversationLinkContextMenus(t *testing.T) {
	a := New()
	s := a.ensureSession(codex.SessionInfo{ID: "menu-chat", CWD: t.TempDir()})
	const address = "https://example.com/docs?q=1#part"
	for i, body := range []string{
		"[文件](notes.md#L4) 和 [网页](" + address + ")",
		"# [文件](notes.md#L4) 和 [网页](" + address + ")",
	} {
		tt := ui.NewTester(func() {
			a.agentRow(s, &codex.Item{Text: body, Complete: true})
		}, 600, 300)
		rightClick := func(label string) {
			t.Helper()
			if i == 0 {
				if err := tt.RightClick(label); err != nil {
					t.Fatal(err)
				}
				return
			}
			// A heading is one accessible text element in MyGo 1.0. Hit each
			// link inside that line, as the native markdown renderer does.
			r, ok := tt.Find("\uFFFC\u2060文件 和 \uFFFC\u2060网页")
			if !ok {
				t.Fatalf("heading missing: %v", tt.Texts())
			}
			x := r.X + r.H
			if label == "网页" {
				x += 3 * r.H
			}
			tt.RightClickAt(ui.Point{X: x, Y: r.Y + r.H/2})
		}
		rightClick("文件")
		if !slices.Contains(tt.Menu(), revealFileLabel()) {
			t.Fatalf("file menu %d = %v (%v)", i, tt.Menu(), tt.Texts())
		}
		tt.CloseMenu()
		rightClick("网页")
		if err := tt.ChooseMenuItem("复制链接地址"); err != nil {
			t.Fatal(err)
		}
		if got := tt.Clipboard(); got != address {
			t.Fatalf("copied %q, want %q", got, address)
		}
	}
}
