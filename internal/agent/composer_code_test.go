package agent

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
)

func TestLongCode(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       bool
	}{
		{"short", strings.Repeat("x := f()\n", 9), false},
		{"python", strings.Repeat("def test():\n    print('中文')\n", 5), true},
		{"fenced", "```go\n" + strings.Repeat("// TODO\n", 8) + "```", true},
		{"minified", "const x='" + strings.Repeat("x", 790) + "'", true},
		{"prose", strings.Repeat("请检查这段描述中的问题。\n", 100), false},
		{"english", strings.Repeat("Please look for errors in this document (including the notes).\n", 15), false},
		{"links", strings.Repeat("https://example.org/docs?q=hello\n", 10), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := longCode(tc.text); got != tc.want {
				t.Fatalf("longCode = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestComposerCodeChip(t *testing.T) {
	a := New()
	a.draft = "请检查这里的错误"
	tt := ui.NewTester(a.mount(a.composer), 640, 380)
	const field = "描述你要做的事"
	if err := tt.Click(field); err != nil {
		t.Fatal(err)
	}
	before, _ := tt.Find(field)
	st := a.composition.editor
	st.Select(len("请检查"), len("请检查这里"))
	tt.Frame()
	code := strings.Repeat("    log.info('中文', 'https://example.org/api');\n", 30)
	tt.SetClipboard(code)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	tt.Frame()
	after, _ := tt.Find(field)
	if a.draft != "请检查"+code+"的错误" || len(st.Replacements()) != 1 || after.H > before.H || len(a.linkPreviews) != 0 {
		t.Errorf("paste: height %v -> %v, last top %v, chips %d, previews %d", before.H, after.H, st.LineTop(st.Buffer.LineCount()), len(st.Replacements()), len(a.linkPreviews))
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "code-chip.png")
	}
	if err := tt.Click("代码 · 30 行"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("代码预览"); !ok {
		t.Fatal("click did not open preview")
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "code-preview.png")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	if a.draft != "请检查的错误" {
		t.Fatalf("backspace split the chip: %q", a.draft)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if len(st.Replacements()) != 1 {
		t.Fatal("undo did not restore the code chip")
	}
	st.Select(0, 0)
	tt.Type("再")
	tt.Frame()
	st.Select(0, len(a.draft))
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "再请检查"+code+"的错误" {
		t.Fatalf("clipboard: %q", tt.Clipboard())
	}
	view := a.snapshotProjectView()
	a.applyProjectView(view)
	a.refresh()
	tt.Frame()
	rs := a.composition.editor.Replacements()
	if len(rs) != 1 || rs[0].Start != len("再请检查") || rs[0].End != len("再请检查")+len(code) {
		t.Fatalf("restored ranges: %+v", rs)
	}
}

func TestComposerCodeMenuAndSend(t *testing.T) {
	a, tt, sent := newCommitChat(t, agentapi.KindCodex)
	field, _ := tt.Find("描述你要做的事")
	code := strings.Repeat("    const x = '[$demo](<plugin://demo>) <https://example.org>';\n", 12)
	tt.SetClipboard(strings.ReplaceAll(code, "\n", "\r\n"))
	tt.RightClickAt(ui.Point{X: field.X + 5, Y: field.Y + 6})
	if err := tt.ChooseMenuItem("Paste"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.composition.editor.Replacements()) != 1 || a.draft != code {
		t.Fatalf("menu paste: %q", a.draft)
	}
	real := codex.UserPart{Type: "mention", Name: "real", Path: "plugin://real"}
	a.insertComposer(skillChipText(real))
	tt.Frame()
	tt.SetClipboard(code)
	if err := tt.Focus("描述你要做的事"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl, ui.KeyV)
	tt.Frame()
	if len(a.composition.editor.Replacements()) != 3 {
		t.Fatalf("expected two separate snippets and a skill, got %q", a.draft)
	}
	tt.Key(0, ui.KeyEnter)
	select {
	case msg := <-sent:
		if msg.text != code+"$real"+code || len(msg.opts.References) != 1 || msg.opts.References[0] != real {
			t.Fatalf("unexpected prompt: %+v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no prompt received")
	}
}

func TestComposerLargeCodePaste(t *testing.T) {
	for _, tc := range []struct{ label, source string }{
		{"代码 · 5000 行", strings.Repeat("result := compute(input)\n", 5000)},
		{"代码 · 12000 字符", strings.Repeat("foo();", 2000)},
	} {
		t.Run(tc.label, func(t *testing.T) {
			a := New()
			tt := ui.NewTester(a.mount(a.composer), 480, 320)
			const field = "描述你要做的事"
			if err := tt.Focus(field); err != nil {
				t.Fatal(err)
			}
			before, _ := tt.Find(field)
			tt.SetClipboard(tc.source)
			tt.Key(ui.Cmd, ui.KeyV)
			tt.Frame()
			tt.Frame()
			after, _ := tt.Find(field)
			if _, ok := tt.Find(tc.label); !ok || after.H != before.H || a.draft != tc.source {
				t.Fatalf("visible %t, height %v -> %v, draft length %d", ok, before.H, after.H, len(a.draft))
			}
			tt.Type("解释一下")
			tt.Key(ui.Cmd, ui.KeyZ)
			tt.Frame()
			if a.draft != tc.source || len(a.composition.editor.Replacements()) != 1 {
				t.Fatal("typing or undo changed the code")
			}
			tt.Key(ui.Cmd, ui.KeyZ)
			tt.Frame()
			if a.draft != "" || len(a.composition.editor.Replacements()) != 0 {
				t.Fatal("undo did not remove the paste")
			}
		})
	}
}
