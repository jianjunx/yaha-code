package agent

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"my-codex/internal/codex"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestInlineComposerCaretLinksAndFiles(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	a.draft = "前后"
	tt := ui.NewTester(a.mount(a.composer), 640, 280)
	if err := tt.Click("描述你要做的事"); err != nil {
		t.Fatal(err)
	}
	st := a.composition.editor
	st.Select(len("前"), len("前"))
	tt.Frame()
	path := filepath.Join(a.cwd, "有 空格.go")
	a.mention(path)
	tt.Frame()
	tt.Frame()
	if err := tt.Click(filepath.Base(path)); err != nil {
		t.Fatal(err)
	}
	if tab := a.activeTab(); tab == nil || tab.Path != path || tab.Kind != TabFile {
		t.Fatal("file chip did not open its editor")
	}
	if prompt, _ := composerPrompt(a.draft); prompt != "前"+fileChipText(path)+"后" {
		t.Fatalf("file was inserted away from the caret: %s", prompt)
	}
	tt.Key(0, ui.KeyBackspace)
	if a.draft != "前后" {
		t.Fatalf("Backspace split the file chip: %q", a.draft)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if len(st.Replacements()) != 1 {
		t.Fatal("undo did not restore the chip")
	}
	st.Select(len("前"), len("前"))
	tt.Key(0, ui.KeyDelete)
	if a.draft != "前后" {
		t.Fatalf("Delete split the restored file chip: %q", a.draft)
	}

	const addr = "https://example.org/post?q=1#part"
	a.linkPreviews = map[string]*sitePreview{addr: {title: "文章标题"}}
	tt.SetClipboard("请看 " + addr + "，谢谢")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	tt.Frame()
	if prompt, _ := composerPrompt(a.draft); prompt != "前请看 "+addr+"，谢谢后" {
		t.Fatalf("paste changed surrounding text: %q", prompt)
	}
	if err := tt.Click("文章标题"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tt.OpenedURLs(), []string{addr}) {
		t.Fatalf("opened %v", tt.OpenedURLs())
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "inline-composer.png")
	}
}

type previewTransport func(*http.Request) (*http.Response, error)

func (f previewTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSitePreviewUsesPageTitleAndRelativeIcon(t *testing.T) {
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	var requests []string
	client := &http.Client{Transport: previewTransport(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r.URL.Path)
		res := &http.Response{StatusCode: 200, Header: make(http.Header), Request: r}
		switch r.URL.Path {
		case "/docs/page":
			res.Body = io.NopCloser(strings.NewReader(`<html><head><title>文档 &amp; 示例</title><link rel="shortcut icon" href="../brand.png"></head>`))
		case "/brand.png":
			res.Body = io.NopCloser(bytes.NewReader(imageData.Bytes()))
		default:
			t.Fatalf("unexpected request %s", r.URL)
		}
		return res, nil
	})}
	site := readSitePreview(client, "https://example.org/docs/page")
	if site.title != "文档 & 示例" || site.icon == nil || !slices.Equal(requests, []string{"/docs/page", "/brand.png"}) {
		t.Fatalf("preview %+v, requests %v", site, requests)
	}
}

func TestComposerContextMenuPastesLinkAsOneEdit(t *testing.T) {
	a := New()
	tt := ui.NewTester(a.mount(a.composer), 640, 280)
	field, ok := tt.Find("描述你要做的事")
	if !ok {
		t.Fatal("missing composer")
	}
	tt.ClickAt(ui.Point{X: field.X + 5, Y: field.Y + 6})
	tt.Type("查看 ")
	tt.SetClipboard("https://example.org/docs")
	tt.RightClickAt(ui.Point{X: field.X + 70, Y: field.Y + 6})
	if err := tt.ChooseMenuItem("Paste"); err != nil {
		t.Fatalf("%v: %s", tt.Menu(), err)
	}
	tt.Frame()
	if len(a.composition.editor.Replacements()) != 1 {
		t.Fatalf("raw menu paste: %q", a.draft)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if a.draft != "查看 " {
		t.Fatalf("undo left part of the paste: %q", a.draft)
	}
}

func TestComposerRestoresLegacyFileAndSkill(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	file := filepath.Join(a.cwd, "notes.md")
	a.draft = "用 $review 检查 $review-other"
	skill := codex.UserPart{Type: "skill", Name: "review", Path: filepath.Join(a.cwd, "SKILL.md")}
	a.dollars.chosen = []codex.UserPart{skill}
	a.attachments = []Attachment{{Path: file, Name: "notes.md"}}
	tt := ui.NewTester(a.mount(a.composer), 640, 280)
	tt.Frame()
	prompt, refs := composerPrompt(a.draft)
	if len(a.attachments) != 0 || len(a.composition.editor.Replacements()) != 2 || !slices.Equal(refs, []codex.UserPart{skill}) || prompt != "用 $review 检查 $review-other "+fileChipText(file) {
		t.Fatalf("legacy draft: %q %+v", prompt, refs)
	}
}

func TestComposerLoadsClassicFavicon(t *testing.T) {
	// A two-color ICO with a 1-bit DIB, a palette, a pixel row and a mask.
	data := make([]byte, 22+40+8+4+4)
	data[2], data[4], data[6], data[7] = 1, 1, 2, 1
	binary.LittleEndian.PutUint32(data[14:], uint32(len(data)-22))
	binary.LittleEndian.PutUint32(data[18:], 22)
	frame := data[22:]
	frame[0], frame[4], frame[8], frame[12], frame[14] = 40, 2, 2, 1, 1
	frame[44], frame[48] = 255, 0x80
	icon := decodeSiteIcon(data)
	if icon == nil {
		t.Fatal("classic favicon failed to decode")
	}
	if w, h := ui.ImageSize(icon); w != 2 || h != 1 {
		t.Fatalf("favicon size %v x %v", w, h)
	}
	if decodeSiteIcon(data[:26]) != nil {
		t.Fatal("truncated ICO decoded")
	}
}

func TestInlineImageOnlyAttachesWhileSelectedReferenceExists(t *testing.T) {
	a := New()
	path := filepath.Join(t.TempDir(), "photo.png")
	a.draft = fileChipText(path)
	if len(a.attachmentImages()) > 0 {
		t.Fatal("a pasted file address attached local image bytes")
	}
	a.draft = ""
	a.addAttachment(path)
	if !slices.Equal(a.attachmentImages(), []string{path}) {
		t.Fatal("picked image missing")
	}
	tt := ui.NewTester(a.mount(a.composer), 640, 280)
	a.focusComposer = true
	a.refresh()
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if len(a.attachmentImages()) > 0 || hasDetachedAttachments(a.attachments) {
		t.Fatal("deleted inline image remained attached")
	}
}

func TestPickerReplacesOnlyQueryBeforeCaret(t *testing.T) {
	a := New()
	a.cwd = t.TempDir()
	a.mentionIndex = mentionIndex{root: a.cwd, files: []string{"main.go"}, loaded: time.Now()}
	a.draft = "请检查后文"
	tt := ui.NewTester(a.mount(a.composer), 640, 280)
	if err := tt.Click("描述你要做的事"); err != nil {
		t.Fatal(err)
	}
	st := a.composition.editor
	st.Select(len("请检查"), len("请检查"))
	tt.Frame()
	tt.Type("@main")
	tt.Key(0, ui.KeyTab)
	if prompt, _ := composerPrompt(a.draft); prompt != "请检查"+fileChipText(filepath.Join(a.cwd, "main.go"))+"后文" || a.pickerOpen {
		t.Fatalf("selection lost its position: %q", a.draft)
	}
}

func TestAdjacentComposerChipsHaveSpaceOnEachSide(t *testing.T) {
	a := New()
	a.draft = commandChipText("/new") + commandChipText("/copy")
	var space float32
	tt := ui.NewTester(func() {
		a.composer()
		font := a.composition.editor.Font

		double := ui.ShapeText("i  i", s.Of(s.Font(font.Family), s.FontSize(font.Size)), 0).Width
		single := ui.ShapeText("i i", s.Of(s.Font(font.Family), s.FontSize(font.Size)), 0).Width
		space = double - single
	}, 640, 280)
	tt.Frame()
	left, leftOK := tt.Find("/new")
	right, rightOK := tt.Find("/copy")
	gap := right.X - (left.X + left.W)
	if !leftOK || !rightOK || space <= 0 || gap < 2*space-1 || gap > 2*space+1 {
		t.Fatalf("gap %v, want two spaces of %v; chip bounds %+v, %+v", gap, space, left, right)
	}
}

func TestSkillChipAtCaret(t *testing.T) {
	a := New()
	a.draft = "数字" + skillChipText(codex.UserPart{Type: "skill", Name: "ams", Path: "/skills/ams/SKILL.md"})
	a.focusComposer = true
	tt := ui.NewTester(a.mount(a.composer), 400, 150)
	tt.Frame()
	if _, ok := tt.Find("$ams"); !ok || a.composition.editor.Theme.MatchingBracket.A != 0 || a.codeTheme().MatchingBracket.A == 0 {
		t.Fatal("skill chip should display without the source editor's bracket outline")
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		writeActivityShot(t, tt, dir, "skill-chip.png")
	}
}

func TestComposerKeepsCaretAcrossChatUpdates(t *testing.T) {
	a := New()
	a.collapsed = true
	s := a.ensureSession(codex.SessionInfo{ID: "composer-update"})
	a.current = s
	a.draft = "前后"
	tt := ui.NewTester(a.mount(a.chat), 720, 540)
	const field = "描述你要做的事"
	if err := tt.Click(field); err != nil {
		t.Fatal(err)
	}
	st := a.composition.editor
	st.Select(len("前"), len("前"))
	for _, word := range []string{"一", "二", "三"} {
		s.Items = append(s.Items, &codex.Item{ID: word, Kind: codex.KindAgentMessage, Text: word})
		a.refresh()
		tt.Frame()
		if !tt.Focused(field) {
			t.Fatal("incoming text took focus from the editor")
		}
		tt.Type(word)
	}
	if a.composition.editor != st || a.draft != "前一二三后" {
		t.Fatalf("draft after incoming updates: %q", a.draft)
	}
}
