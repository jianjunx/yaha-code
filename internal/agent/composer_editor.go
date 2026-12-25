package agent

import (
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"
)

// The buffer keeps portable links. MyGo lays out each replacement inline and
// handles its selection, navigation, deletion and undo as a single character.
type composerBuffer struct {
	editor                  *editor.State
	baseTheme               *editor.Theme
	project, synced, parsed string
	chips                   []composerChip
	version                 uint64
	caret                   int
	needsLayout             bool
}

type composerChip struct {
	start, end          int
	kind, label, target string
}

var chipPattern = regexp.MustCompile(`(?:\[([$/][^\[\]\n]*)\]\()?<([^<>\s]+)>`)
var pastedURL = regexp.MustCompile(`(?i)(?:https?://|\bwww\.)[^\s<>"，。！？、；《》【】（）]+`)

func fileChipText(path string) string {
	name := filepath.ToSlash(path)
	u := url.URL{Scheme: "file", Path: name}
	if hasDrivePath(name) {
		u.Path = "/" + name
	}
	if filepath.Separator == '\\' && strings.HasPrefix(name, "//") {
		u.Host, u.Path, _ = strings.Cut(name[2:], "/")
		u.Path = "/" + u.Path
	}
	return "<" + u.String() + ">"
}

func skillChipText(item codex.UserPart) string {
	target := item.Path
	if item.Type == "skill" {
		target = strings.Trim(fileChipText(target), "<>")
	}
	return "[$" + url.PathEscape(item.Name) + "](<" + target + ">)"
}

func commandChipText(name string) string { return "[" + name + "](<" + name + ">)" }

func composerChips(text string) []composerChip {
	var chips []composerChip
	for _, m := range chipPattern.FindAllStringSubmatchIndex(text, -1) {
		target := text[m[4]:m[5]]
		u, err := url.Parse(target)
		if err != nil {
			continue
		}
		chip := composerChip{start: m[0], end: m[1], target: target}
		label := ""
		if m[2] >= 0 && strings.HasPrefix(text[m[1]:], ")") {
			label = text[m[2]:m[3]]
			chip.end++
		} else {
			chip.start = m[4] - 1
		}
		switch {
		case strings.HasPrefix(label, "$") && (u.Scheme == "file" || u.Scheme == "plugin" || u.Scheme == "app"):
			chip.kind = "skill"
			chip.label, err = url.PathUnescape(label)
			if err != nil {
				continue
			}
			if u.Scheme == "file" {
				chip.target = fileURLPath(u)
			}
		case strings.HasPrefix(label, "/") && label == target && composerCommandName(label) != "":
			chip.kind, chip.label = "command", label
		case u.Scheme == "file" && filepath.IsAbs(fileURLPath(u)) && (u.Host == "" || filepath.Separator == '\\'):
			chip.kind, chip.target, chip.label = "file", fileURLPath(u), filepath.Base(fileURLPath(u))
		case webAddress(u):
			chip.kind, chip.label = "link", u.Hostname()
		default:
			continue
		}
		chips = append(chips, chip)
	}
	return chips
}

func webAddress(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

func composerPrompt(text string) (string, []codex.UserPart) {
	var b strings.Builder
	var refs []codex.UserPart
	at := 0
	for _, chip := range composerChips(text) {
		b.WriteString(text[at:chip.start])
		switch chip.kind {
		case "skill":
			kind := "skill"
			if strings.HasPrefix(chip.target, "plugin://") || strings.HasPrefix(chip.target, "app://") {
				kind = "mention"
			}
			ref := codex.UserPart{Type: kind, Name: strings.TrimPrefix(chip.label, "$"), Path: chip.target}
			if !slices.Contains(refs, ref) {
				refs = append(refs, ref)
			}
			b.WriteString(chip.label)
		case "file":
			b.WriteString(text[chip.start:chip.end])
		default:
			b.WriteString(chip.target)
		}
		at = chip.end
	}
	b.WriteString(text[at:])
	return b.String(), refs
}

func linkifyPaste(text string) string {
	var b strings.Builder
	at := 0
	for _, m := range pastedURL.FindAllStringIndex(text, -1) {
		raw := strings.TrimRight(text[m[0]:m[1]], ".,;:!?")
		for strings.HasSuffix(raw, ")") && strings.Count(raw, ")") > strings.Count(raw, "(") {
			raw = strings.TrimSuffix(raw, ")")
		}
		address := raw
		if strings.HasPrefix(strings.ToLower(raw), "www.") {
			address = "https://" + raw
		}
		u, err := url.Parse(address)
		if err != nil || !webAddress(u) || (m[0] > 0 && text[m[0]-1] == '<') {
			continue
		}
		b.WriteString(text[at:m[0]])
		b.WriteString("<" + address + ">")
		at = m[0] + len(raw)
	}
	b.WriteString(text[at:])
	return b.String()
}

func (a *App) prepareComposer() {
	a.restoreComposerSkills()
	// Previous releases stored referenced files above the text.
	for _, att := range a.attachments {
		if !att.Image {
			if a.draft != "" {
				a.draft += " "
			}
			a.draft += fileChipText(att.Path)
		}
	}
	a.attachments = slices.DeleteFunc(a.attachments, func(att Attachment) bool { return !att.Image })
	b := &a.composition
	if b.editor != nil && b.project == a.workdir() && b.synced == a.draft {
		return
	}
	st := &editor.State{
		Buffer: editor.NewBuffer(a.draft), Font: ui.Font{Family: design.Sans, Size: design.SizeBase}, LineHeight: 1.65,
		SoftWrap: true, LineNumbers: editor.LineNumbersOff, NoFolding: true, NoActiveLine: true, NoAutoClose: true,
		NoIndentGuides: true, NoScrollPastEnd: true, NoScrollbars: true, Whitespace: editor.WhitespaceNone,
		Label: "描述你要做的事", Placeholder: "想要说点什么？",
	}
	st.Select(len(a.draft), len(a.draft))
	*b = composerBuffer{editor: st, project: a.workdir(), synced: a.draft, version: st.Buffer.Version(), caret: st.Cursor(), needsLayout: true}
}

func (b *composerBuffer) parse(draft string) []composerChip {
	if b.parsed != draft {
		b.parsed, b.chips, b.needsLayout = draft, composerChips(draft), true
	}
	return b.chips
}

func (a *App) composerPrefix() string {
	b := &a.composition
	if b.editor == nil || b.synced != a.draft {
		return a.draft
	}
	n := min(b.editor.Cursor(), len(a.draft))
	start := 0
	for _, chip := range b.parse(a.draft) {
		if chip.end > n {
			break
		}
		start = chip.end
	}
	return a.draft[start:n]
}

func (a *App) selectComposerToken(prefix string) {
	a.prepareComposer()
	text := a.composerPrefix()
	if start, _, ok := prefixedToken(text, prefix); ok {
		end := a.composition.editor.Cursor()
		a.composition.editor.Select(end-len(text)+start, end)
	}
}

func (a *App) insertComposer(text string) {
	a.prepareComposer()
	b := &a.composition
	b.editor.Insert(text)
	a.draft = b.editor.Buffer.String()
	b.synced, b.version, b.caret = a.draft, b.editor.Buffer.Version(), b.editor.Cursor()
}

func (a *App) composerEditor(c *ui.Context) ui.Element {
	b := &a.composition
	st := b.editor
	services := c.Services()
	if base := a.codeTheme(); b.baseTheme != base {
		theme := *base
		theme.Background = design.Elevated
		// Hidden Markdown brackets must not outline the inline chip at the caret.
		theme.MatchingBracket = design.Elevated.Alpha(0)
		b.baseTheme, st.Theme = base, &theme
	}
	// MyGo's editor menu applies Paste directly to its buffer. Convert that
	// insertion in the same undo slot as a keyboard or system-menu paste.
	menuVersion, selection := st.Buffer.Version(), st.Selection()
	st.ContextMenu = func(_ *ui.Menu) {
		if st.Buffer.Version() == menuVersion {
			return
		}
		clipboard := services.ReadClipboard()
		marked := linkifyPaste(clipboard)
		start := min(selection.Anchor, selection.Head)
		if marked != clipboard && st.Cursor() == start+len(clipboard) && st.Buffer.Slice(start, st.Cursor()) == clipboard && st.Run(editor.Undo) {
			st.Insert(marked)
		}
	}
	st.OnInput = func(ev ui.InputEvent) bool {
		pasteCommand := ev.Kind == ui.InputCommand && (ev.Text == "paste" || ev.Text == "pasteAndMatchStyle")
		pasteKey := ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyV && (ev.Mods == ui.Cmd || ev.Mods == ui.Ctrl)
		if pasteCommand || pasteKey {
			if text := services.ReadClipboard(); text != "" {
				st.Insert(linkifyPaste(text))
				return true
			}
			return a.pasteImage(services)
		}
		if ev.Kind == ui.InputText && ev.Text == " " && a.pickerOpen {
			prefix := a.composerPrefix()
			for _, trigger := range []string{"/", "$"} {
				start, _, ok := prefixedToken(prefix, trigger)
				if !ok {
					continue
				}
				for _, option := range a.composerOptions(prefix) {
					if option.label == prefix[start:] {
						a.chooseComposerOption(option)
						st.Insert(" ")
						return true
					}
				}
			}
		}
		if ev.Kind != ui.InputKeyDown {
			return false
		}
		if a.composerPickerKey(ev.Key, ev.Mods) {
			return true
		}
		if ev.Key == ui.KeyEnter {
			switch ev.Mods {
			case 0:
				a.submit(strings.TrimSpace(st.Buffer.String()))
				return true
			case ui.Shift:
				st.Insert("\n")
				return true
			}
		}
		return false
	}
	if b.version != st.Buffer.Version() || b.caret != st.Cursor() {
		if b.version != st.Buffer.Version() {
			a.draft = st.Buffer.String()
			b.synced = a.draft
			b.version = st.Buffer.Version()
		}
		b.caret = st.Cursor()
		a.pickerIndex, a.pickerReveal = 0, true
		a.pickerOpen = len(a.composerOptions(a.composerPrefix())) > 0
		a.searchMention()
		a.updateDollarPicker()
	}
	chips := b.parse(a.draft)
	if b.needsLayout {
		b.needsLayout = false
		var replacements []editor.Replacement
		// Measure the space between glyphs because MeasureText trims trailing spaces.
		spaced, _ := c.MeasureText(0, ui.Span{Text: "i i", Font: st.Font.Family, Size: st.Font.Size})
		joined, _ := c.MeasureText(0, ui.Span{Text: "ii", Font: st.Font.Family, Size: st.Font.Size})
		space := spaced - joined
		for _, chip := range chips {
			replacements = append(replacements, a.chipReplacement(c, chip, space))
		}
		st.SetReplacements(replacements)
	}
	h := float32(st.LineTop(st.Buffer.LineCount()))
	return editor.View(c, st).FillWidth().Height(max(55, min(178, h)))
}

func (a *App) chipReplacement(c *ui.Context, chip composerChip, space float32) editor.Replacement {
	var site *sitePreview
	if chip.kind == "link" {
		site = a.sitePreview(chip.target)
	}
	label, glyph, artwork := chipAppearance(chip, site)
	chip.label = label
	w, _ := c.MeasureText(0, ui.Span{Text: chip.label, Size: 12, Font: design.Sans})
	clickable := chip.kind == "file" || chip.kind == "link"
	return editor.Replacement{Start: chip.start, End: chip.end, Width: min(240, w+30) + 2*space, Interactive: clickable,
		Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
			labelColor := design.Ink
			if clickable || chip.kind == "skill" {
				labelColor = design.AccentInk
			}
			e.Center().PaddingX(space).Children(func() {
				var row ui.Element
				if clickable {
					row = ui.ButtonBase(c)
					services := c.Services()
					row.Label(chip.label).KeepFocus().Cursor(ui.CursorPointer).Tooltip(chip.target).OnClick(func() {
						if chip.kind == "file" {
							a.openFileTab(chip.target, 0)
						} else {
							services.OpenURL(chip.target)
						}
					})
				} else {
					row = ui.Row(c).Label(chip.label)
				}
				row.FillWidth().Height(19).PaddingX(5).Gap(4).AlignItems(ui.Center).Justify(ui.Start).Radius(5).Background(design.Inset).Children(func() {
					if artwork != nil {
						ui.Image(c, artwork).Size(14, 14).Shrink(0)
					} else {
						ui.Icon(c, glyph).FontSize(14).TextColor(design.Ink3)
					}
					ui.Text(c, chip.label).FontSize(12).TextColor(labelColor).SingleLine().Ellipsis("…").Shrink(1)
				})
			})
		}}
}

func chipAppearance(chip composerChip, site *sitePreview) (string, *ui.SVG, ui.ImageSource) {
	label := chip.label
	var glyph *ui.SVG
	var artwork ui.ImageSource
	switch chip.kind {
	case "file":
		artwork = kit.FileGlyph(chip.target)
	case "command":
		glyph = kit.Terminal
	case "skill":
		glyph = kit.Wrench
	case "link":
		glyph = kit.Globe
		if site != nil {
			if site.title != "" {
				label = site.title
			}
			if site.icon != nil {
				artwork = site.icon
			}
		}
	}
	return label, glyph, artwork
}
