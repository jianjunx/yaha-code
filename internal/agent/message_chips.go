package agent

import (
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"my-codex/internal/codex"
	"my-codex/internal/design"
)

// Older messages store the model-facing spelling of composer references.
var messageReference = regexp.MustCompile(`\[([^\[\]\n]+)\]\((<?[^()\n]+>?)\)|@(/[^\s，。！？、；]+)|\$[\w.:-]+|/[a-zA-Z]+\b`)

func messageChips(text string, refs []codex.UserPart) []composerChip {
	var chips []composerChip
	portable := composerChips(text)
	plain := func(lo, hi int) {
		part := text[lo:hi]
		var candidates []composerChip
		// The regexes below backtrack over every byte they are given, and a
		// chat runs this on each paragraph of each message every frame. Plain
		// prose has no reference in it: ask the bytes first, and skip the
		// search where there is nothing to find.
		if strings.ContainsAny(part, "[@$/") {
			for _, m := range messageReference.FindAllStringSubmatchIndex(part, -1) {
				token := part[m[0]:m[1]]
				ch := composerChip{start: lo + m[0], end: lo + m[1]}
				switch {
				case m[2] >= 0:
					ch.label = part[m[2]:m[3]]
					ch.target = strings.Trim(part[m[4]:m[5]], "<>")
					ch.kind = messageLinkKind(ch.target)
				case m[6] >= 0:
					ch.target = part[m[6]:m[7]]
					ch.label = filepath.Base(ch.target)
					ch.kind = "file"
				case token[0] == '$':
					for _, ref := range refs {
						if (ref.Type == "skill" || ref.Type == "mention") && "$"+ref.Name == token {
							ch.kind, ch.label, ch.target = "skill", token, ref.Path
							break
						}
					}
				case composerCommandName(token) != "" && (m[0] == 0 || strings.ContainsAny(part[m[0]-1:m[0]], " \t\n")):
					ch.kind, ch.label = "command", token
				}
				if ch.kind != "" {
					candidates = append(candidates, ch)
				}
			}
		}
		if strings.Contains(part, "://") || foldContains(part, "www.") {
			for _, m := range pastedURL.FindAllStringIndex(part, -1) {
				marked := linkifyPaste(part[m[0]:m[1]])
				parsed := composerChips(marked)
				if len(parsed) != 1 {
					continue
				}
				ch := parsed[0]
				ch.start = lo + m[0]
				ch.end = lo + m[1] - (len(marked) - ch.end)
				candidates = append(candidates, ch)
			}
		}
		slices.SortStableFunc(candidates, func(a, b composerChip) int { return a.start - b.start })
		for _, ch := range candidates {
			if ch.start >= lo {
				chips = append(chips, ch)
				lo = ch.end
			}
		}
	}
	at := 0
	for _, ch := range portable {
		if ch.kind == "file" || ch.kind == "skill" && filepath.IsAbs(ch.target) {
			ch.target = strings.Trim(fileChipText(ch.target), "<>")
		}
		plain(at, ch.start)
		chips = append(chips, ch)
		at = ch.end
	}
	plain(at, len(text))
	return chips
}

func messageLinkKind(dest string) string {
	if filepath.Separator == '\\' && hasDrivePath(dest) {
		return "file"
	}
	u, err := url.Parse(dest)
	if err != nil {
		return ""
	}
	switch {
	case webAddress(u) || u.Scheme == "mailto":
		return "link"
	case u.Scheme == "plugin" || u.Scheme == "app" || filepath.Base(u.Path) == "SKILL.md":
		return "skill"
	case composerCommandName(dest) != "":
		return "command"
	}
	if path, _ := conversationFile("", dest); path != "" {
		return "file"
	}
	return ""
}

func (a *App) messageLinkIcon(dest string, size float32) (markdown.InlineObject, bool) {
	kind := messageLinkKind(dest)
	if kind == "" {
		return markdown.InlineObject{}, false
	}
	path := dest
	if kind == "file" {
		path, _ = conversationFile("", dest)
	}
	_, glyph, art := chipAppearance(composerChip{kind: kind, target: path}, a.linkPreviews[dest])
	return messageIcon(size, glyph, art), true
}

func messageIcon(size float32, glyph *ui.SVG, art ui.ImageSource) markdown.InlineObject {
	return markdown.InlineObject{Width: size + 4, Height: size * .82, Depth: size * .18, Draw: func(p *ui.Painter, r ui.Rect) {
		r.W = size
		if art != nil {
			p.Image(art, r, ui.Contain)
		} else {
			p.Icon(glyph, r, design.Link)
		}
	}}
}

func (a *App) messageText(cwd, text string, refs []codex.UserPart) {
	chips := messageChips(text, refs)

	if len(chips) == 0 {
		ui.Text(text).Style(s.FontSize(14), s.TextColor(design.Text), s.LineHeight(1.55)).Selectable()
		return
	}
	a.drawMessageChips(cwd, text, chips)
}

// A run is either ordinary formatted prose or one inline reference.
type messageRun struct {
	span ui.Span
	chip composerChip
}

func messageRuns(text string, chips []composerChip, style ui.Span) []messageRun {
	return appendMessageRuns(make([]messageRun, 0, len(chips)*3+1), text, chips, style)
}

// appendMessageRuns adds the runs of text to runs, which the caller keeps
// across the inline nodes of a paragraph: a message of a chat was giving
// each node a slice of its own, and growing it, every frame.
func appendMessageRuns(runs []messageRun, text string, chips []composerChip, style ui.Span) []messageRun {
	at := 0
	for _, ch := range chips {
		style.Text = text[at:ch.start] + " "
		runs = append(runs, messageRun{span: style}, messageRun{span: style, chip: ch}, messageRun{span: ui.Span{Text: " "}})
		at = ch.end
	}
	if at < len(text) {
		style.Text = text[at:]
		runs = append(runs, messageRun{span: style})
	}
	return runs
}

func (a *App) drawMessageChips(cwd, text string, chips []composerChip) {
	a.drawMessageRuns(cwd, messageRuns(text, chips, ui.Span{}))
}

func (a *App) drawMessageRuns(cwd string, runs []messageRun) {
	services := ui.Current()
	ui.Column().Selectable().Children(func() {
		ui.RichText(func() {
			for _, run := range runs {
				ch := run.chip
				if ch.kind == "" {
					ui.Spans([]ui.Span{run.span})

					continue
				}
				visual := ch
				if ch.kind == "file" {
					if path, _ := conversationFile(cwd, ch.target); path != "" {
						visual.target = path
					}
				}
				label, glyph, art := chipAppearance(visual, a.linkPreviews[ch.target])
				icon := messageIcon(14, glyph, art)
				glyphBox := ui.Box().Style(s.Width(icon.Width), s.Height(icon.Height+icon.Depth), s.BaselineShift(-icon.Depth)).Draw(icon.Draw).AccessHidden(true)
				el := ui.Text("\u2060"+label).Label(label).Style(run.span.Style, s.TextColor(design.Link), s.Padding(0, 4, 0, 4))
				clickable := ch.kind == "file" || ch.kind == "link" || ch.kind == "skill" && (filepath.IsAbs(ch.target) || strings.HasPrefix(ch.target, "file:"))
				if clickable {
					open := a.action(func() { a.openConversationLink(services, cwd, ch.target) })
					menu := func(m *ui.Menu) { a.conversationLinkMenu(m, services, cwd, ch.target) }
					glyphBox.Style(s.Cursor(s.CursorPointer)).Tooltip(ch.target).OnClick(open).ContextMenu(menu)
					el.Role(ui.RoleLink).Focusable().Style(s.Cursor(s.CursorPointer), s.Hover(s.DottedUnderline(true), s.DecorationThickness(1))).Tooltip(ch.target).OnClick(open).ContextMenu(menu)
				}
			}
		}).Style(s.FontSize(14), s.TextColor(design.Text), s.LineHeight(1.55))
	})
}

// Scan prose for references while preserving inline formatting around links.
func (a *App) referenceParagraph(cwd string, d *parser.Document, i int, refs []codex.UserPart) bool {
	if d.Block(i).Kind != parser.Paragraph {
		return false
	}
	if !strings.ContainsAny(d.Source()[d.Block(i).Start:d.Block(i).End], "[:/@$<.") {
		return false
	}
	in := d.Inlines(i)
	type illustration struct {
		at     int
		source messageAttachment
	}
	var images []illustration
	var runs []messageRun
	hasChip := false
	var appendInlines func(int, int, ui.Span) bool
	appendInlines = func(start, end int, style ui.Span) bool {
		for k := start; k < end; {
			n := in[k]
			switch n.Kind {
			case parser.Text, parser.Mention, parser.Reference:
				chips := messageChips(n.Text, refs)
				hasChip = hasChip || len(chips) > 0
				runs = appendMessageRuns(runs, n.Text, chips, style)
			case parser.Code, parser.LineBreak, parser.SoftBreak:
				span := style
				switch n.Kind {
				case parser.Code:
					span.Text = n.Text
					span.Style = s.Of(span.Style, s.Font(design.Mono), s.FontSize(12), s.Background(design.Inset), s.Radius(3))
				case parser.LineBreak:
					span.Text = "\n"
				case parser.SoftBreak:
					span.Text = " "
				}
				runs = append(runs, messageRun{span: span})
			case parser.Strong, parser.Emphasis, parser.Strikethrough:
				nested := style
				switch n.Kind {
				case parser.Strong:
					nested.Style = s.Of(nested.Style, s.FontWeight(600))
				case parser.Emphasis:
					nested.Style = s.Of(nested.Style, s.Italic(true))
				case parser.Strikethrough:
					nested.Style = s.Of(nested.Style, s.Strikethrough(true))
				}
				if !appendInlines(k+1, n.Next, nested) {
					return false
				}
			case parser.Image:
				if n.Pending {
					return false
				}
				label := parser.PlainText(in[k+1 : n.Next])
				if label == "" {
					label = "图片"
				}
				source := messageAttachment{name: label}
				if strings.HasPrefix(n.Dest, "data:image/") {
					source.url = n.Dest
				} else if messageLinkKind(n.Dest) == "link" {
					// Remote images stay opt-in, like other external links.
					chip := composerChip{end: len(label), kind: "link", target: n.Dest, label: label}
					runs = append(runs, messageRuns(label, []composerChip{chip}, style)...)
					hasChip = true
					k = n.Next
					continue
				} else {
					source.path, _ = conversationFile(cwd, strings.TrimPrefix(n.Dest, "sandbox:"))
				}
				images = append(images, illustration{len(runs), source})
			case parser.Link:
				kind := messageLinkKind(n.Dest)
				if n.Pending || kind == "" {
					return false
				}
				label := parser.PlainText(in[k+1 : n.Next])
				chip := composerChip{end: len(label), kind: kind, target: n.Dest, label: label}
				runs = append(runs, messageRuns(label, []composerChip{chip}, style)...)
				hasChip = true
			default:
				return false
			}
			k = n.Next
		}
		return true
	}
	if !appendInlines(0, len(in), ui.Span{}) || (!hasChip && len(images) == 0) {
		return false
	}
	if len(images) == 0 {
		a.drawMessageRuns(cwd, runs)
		return true
	}
	drawText := func(part []messageRun) {
		for len(part) > 0 && strings.TrimSpace(part[0].span.Text) == "" {
			part = part[1:]
		}
		for len(part) > 0 && strings.TrimSpace(part[len(part)-1].span.Text) == "" {
			part = part[:len(part)-1]
		}
		if len(part) > 0 {
			a.drawMessageRuns(cwd, part)
		}
	}
	start := 0
	for _, img := range images {
		drawText(runs[start:img.at])

		a.replyImage(img.source)
		start = img.at
	}
	drawText(runs[start:])
	return true
}
