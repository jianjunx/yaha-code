package agent

import (
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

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
			p.Icon(glyph, r, design.AccentInk)
		}
	}}
}

func (a *App) messageText(c *ui.Context, cwd, text string, refs []codex.UserPart) {
	chips := messageChips(text, refs)
	if len(chips) == 0 {
		ui.Text(c, text).FontSize(14).TextColor(design.Text).LineHeight(1.55).Selectable()
		return
	}
	for _, ch := range chips {
		if ch.kind == "link" && (strings.HasPrefix(ch.target, "https://") || strings.HasPrefix(ch.target, "http://")) {
			a.sitePreview(ch.target)
		}
	}
	a.drawMessageChips(c, cwd, text, chips)
}

func (a *App) drawMessageChips(c *ui.Context, cwd, text string, chips []composerChip) {
	icons := make(map[int]markdown.InlineObject)
	services := c.Services()
	ui.Text(c, "").FontSize(14).TextColor(design.Text).LineHeight(1.55).Selectable().DrawObjects(func(p *ui.Painter, at int, r ui.Rect) {
		if icon, ok := icons[at]; ok {
			icon.Draw(p, r)
		}
	}).Children(func() {
		at, pos := 0, 0
		for _, ch := range chips {
			prefix := text[at:ch.start] + " "
			ui.Text(c, prefix)
			pos += utf8.RuneCountInString(prefix)
			visual := ch
			if ch.kind == "file" {
				if path, _ := conversationFile(cwd, ch.target); path != "" {
					visual.target = path
				}
			}
			label, glyph, art := chipAppearance(visual, a.linkPreviews[ch.target])
			icons[pos] = messageIcon(14, glyph, art)
			el := ui.RichText(c, ui.Span{Text: "\uFFFC", ObjectWidth: 18, ObjectHeight: 12, ObjectDescent: 2}, ui.Span{Text: "\u2060" + label, Size: 12}).Label(label).TextColor(design.AccentInk).Background(design.Inset).Radius(5).PaddingX(4)
			if ch.kind == "file" || ch.kind == "link" || ch.kind == "skill" && (filepath.IsAbs(ch.target) || strings.HasPrefix(ch.target, "file:")) {
				el.Role(ui.RoleLink).Focusable().Cursor(ui.CursorPointer).Tooltip(ch.target).OnClick(func() { a.openConversationLink(services, cwd, ch.target) })
			}
			ui.Text(c, " ")
			pos += 3 + utf8.RuneCountInString(label)
			at = ch.end
		}
		ui.Text(c, text[at:])
	})
}

// Use the parsed paragraph so code examples and Markdown destinations never
// get scanned as prose. Richly formatted paragraphs keep Markdown's renderer.
func (a *App) referenceParagraph(c *ui.Context, cwd string, d *parser.Document, i int, refs []codex.UserPart) bool {
	if d.Block(i).Kind != parser.Paragraph {
		return false
	}
	var body strings.Builder
	var chips []composerChip
	in := d.Inlines(i)
	for k := 0; k < len(in); k++ {
		n := in[k]
		switch n.Kind {
		case parser.Text:
			start := body.Len()
			for _, ch := range messageChips(n.Text, refs) {
				ch.start += start
				ch.end += start
				chips = append(chips, ch)
			}
			body.WriteString(n.Text)
		case parser.Link:
			kind := messageLinkKind(n.Dest)
			if n.Pending || kind == "" || n.Next != k+2 || (in[k+1].Kind != parser.Text && in[k+1].Kind != parser.Code) {
				return false
			}
			label := in[k+1].Text
			start := body.Len()
			body.WriteString(label)
			chips = append(chips, composerChip{start: start, end: body.Len(), kind: kind, target: n.Dest, label: label})
			k = n.Next - 1
		default:
			return false
		}
	}
	if len(chips) == 0 {
		return false
	}
	a.drawMessageChips(c, cwd, body.String(), chips)
	return true
}
