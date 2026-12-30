package agent

import (
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"
)

// The buffer keeps portable links. MyGo lays out each replacement inline and
// handles its selection, navigation, deletion and undo as a single character.
type composerBuffer struct {
	element                 ui.Element
	revision                *ui.Signal[uint64]
	editor                  *editor.State
	baseTheme               *editor.Theme
	project, synced, parsed string
	chips                   []composerChip
	code                    []codeRange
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

func composerChips(text string, code ...codeRange) []composerChip {
	var chips []composerChip
	at := 0
	for _, r := range code {
		if r.Start < at || r.End <= r.Start || r.End > len(text) {
			continue
		}
		chips = appendReferenceChips(chips, text[at:r.Start], at)
		chips = append(chips, codeChip(text, r))
		at = r.End
	}
	return appendReferenceChips(chips, text[at:], at)
}

func appendReferenceChips(chips []composerChip, text string, offset int) []composerChip {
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
		chip.start += offset
		chip.end += offset
		chips = append(chips, chip)
	}
	return chips
}

func webAddress(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

func composerPrompt(text string, code ...codeRange) (string, []codex.UserPart) {
	var b strings.Builder
	var refs []codex.UserPart
	at := 0
	for _, chip := range composerChips(text, code...) {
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
		case "file", "code":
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

const composerPlaceholder = "想要说点什么？"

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
		Buffer: editor.NewBuffer(a.draft), Font: editor.Font{Family: design.Sans, Size: design.SizeBase}, LineHeight: 1.65,
		SoftWrap: true, LineNumbers: editor.LineNumbersOff, NoFolding: true, NoActiveLine: true, NoAutoClose: true,
		NoIndentGuides: true, NoScrollPastEnd: true, NoScrollbars: true, Whitespace: editor.WhitespaceNone,
		Label: "描述你要做的事", Placeholder: composerPlaceholder,
	}
	st.Select(len(a.draft), len(a.draft))
	*b = composerBuffer{editor: st, code: b.codeFor(a.draft), project: a.workdir(), synced: a.draft, version: st.Buffer.Version(), caret: st.Cursor(), needsLayout: true}
	st.Buffer.OnEdit(b.editCode)
}

func (b *composerBuffer) parse(draft string) []composerChip {
	if b.parsed != draft {
		b.parsed, b.chips, b.needsLayout = draft, composerChips(draft, b.codeFor(draft)...), true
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
	a.dismissPrediction()
	a.prepareComposer()
	b := &a.composition
	b.editor.Insert(text)
	a.draft = b.editor.Buffer.String()
	b.synced, b.version, b.caret = a.draft, b.editor.Buffer.Version(), b.editor.Cursor()
}

// Changes to the input only invalidate its height, suggestions and send button.
// Keep the editor mounted while typing so selection and input methods survive.
func (a *App) trackComposer() {
	a.composition.revision.Get()
}

func (b *composerBuffer) changed() {
	b.revision.Set(b.revision.Peek() + 1)
}

func (a *App) composerEditor() ui.Element {
	c := ui.Current()
	b := &a.composition
	st := b.editor

	if base := a.codeTheme(); b.baseTheme != base {
		theme := *base
		theme.Background = design.Elevated
		// Hidden Markdown brackets must not outline the inline chip at the caret.
		theme.MatchingBracket = design.Elevated.Alpha(0)
		b.baseTheme, st.Theme = base, &theme
	}
	b.revision = ui.NewSignal(uint64(0))
	// The context menu performs a paste directly. Remember the selection as
	// the menu opens, and convert a pasted URL in the same undo slot.
	var menuVersion uint64
	var selection editor.Selection
	menuOpen := false
	st.ContextMenu = func(*ui.Menu) {
		menuVersion, selection = st.Buffer.Version(), st.Selection()
		menuOpen = true
	}
	st.OnInput = func(ev editor.InputEvent) bool {
		menuOpen = false
		pasteCommand := ev.Kind == editor.InputCommand && (ev.Text == "paste" || ev.Text == "pasteAndMatchStyle")
		pasteKey := ev.Kind == editor.InputKeyDown && ev.Key == ui.KeyV && (ev.Mods == ui.Cmd || ev.Mods == ui.Ctrl)
		if pasteCommand || pasteKey {
			if text := c.Clipboard().Text(); text != "" {
				st.Insert(composerPaste(text))
				return true
			}
			if a.pasteImage(c) {
				a.refresh()
				return true
			}
			return false
		}
		if ev.Kind == editor.InputText && ev.Text == " " && a.pickerOpen {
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
		if ev.Kind != editor.InputKeyDown {
			return false
		}
		if a.composerPickerKey(ev.Key, ev.Mods) {
			b.changed()
			return true
		}
		if a.predictionKey(ev.Key, ev.Mods) {
			return true
		}
		if ev.Key == ui.KeyEnter {
			switch ev.Mods {
			case 0:
				a.submit(st.Buffer.String())
				a.refresh()
				return true
			case ui.Shift:
				st.Insert("\n")
				return true
			}
		}
		return false
	}
	focused := b.element.Valid() && ui.Untrack(b.element.Focused)
	b.element = editor.View(st).Style(s.Width(s.Fill), s.Height(func() float32 {
		a.trackComposer()
		// Multi-line replacements hide rows during layout, after the edit.
		st.VisibleLines()
		return max(55, min(178, float32(st.LineTop(st.Buffer.LineCount()))))
	}))
	if focused {
		b.element.Focus()
	}

	type position struct {
		version uint64
		caret   int
	}
	ui.Watch(func() position { return position{st.Version(), st.Cursor()} }, func(pos, _ position) {
		if b.editor != st {
			return
		}
		if menuOpen && pos.version != menuVersion {
			menuOpen = false
			clipboard := strings.ReplaceAll(c.Clipboard().Text(), "\r\n", "\n")
			marked := composerPaste(clipboard)
			start := min(selection.Anchor, selection.Head)
			if marked != clipboard && st.Cursor() == start+len(clipboard) && st.Buffer.Slice(start, st.Cursor()) == clipboard && st.Run(editor.Undo) {
				st.Insert(marked)
			}
		}
		if b.version != st.Buffer.Version() || b.caret != st.Cursor() {
			if b.version != st.Buffer.Version() {
				a.dismissPrediction()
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
			// Measure the space between glyphs because ShapeText trims trailing spaces.

			spaced := ui.ShapeText("i i", s.Of(s.Font(st.Font.Family), s.FontSize(st.Font.Size)), 0).Width
			joined := ui.ShapeText("ii", s.Of(s.Font(st.Font.Family), s.FontSize(st.Font.Size)), 0).Width
			space := spaced - joined
			for _, chip := range chips {
				replacements = append(replacements, a.chipReplacement(chip, space))
			}
			st.SetReplacements(replacements)
		}
		b.changed()
	})
	return b.element
}

func (a *App) chipReplacement(chip composerChip, space float32) editor.Replacement {
	var site *sitePreview
	if chip.kind == "link" {
		site = a.sitePreview(chip.target)
	}
	label, glyph, artwork := chipAppearance(chip, site)
	chip.label = label

	w := ui.ShapeText(chip.label, s.Of(s.FontSize(12), s.Font(design.Sans)), 0).Width
	if chip.kind == "code" {
		// Leave room for the spaces around the separator in the line count.
		w += 2 * space
	}
	clickable := chip.kind == "file" || chip.kind == "link" || chip.kind == "code"
	return editor.Replacement{Start: chip.start, End: chip.end, Width: min(240, w+30) + 2*space, Interactive: clickable,
		Content: func(e ui.Element, _ editor.Replacement) {
			c := ui.Current()
			labelColor := design.Ink
			if clickable || chip.kind == "skill" {
				labelColor = design.AccentInk
			}

			e.Style(s.Align(s.Center), s.Justify(s.Center), s.PaddingX(space)).Children(func() {
				var row ui.Element
				if clickable {
					row = ui.ButtonBase().Label(chip.label).KeepFocus().Style(s.Cursor(s.CursorPointer))
					if chip.kind == "code" {
						a.codeChipPreview(row, chip.target)
					} else {
						row.Tooltip(chip.target).OnClick(a.action(func() {
							if chip.kind == "file" {
								a.openFileTab(chip.target, 0)
							} else {
								c.OpenURL(chip.target)
							}
						}))
					}
				} else {
					row = ui.Row().Label(chip.label)
				}

				row.Style(s.Width(s.Fill), s.Height(19), s.PaddingX(5), s.Gap(4), s.Align(s.Center), s.Justify(s.Start), s.Radius(5), s.Background(design.Inset)).Children(func() {
					if artwork != nil {
						ui.Image(func() ui.ImageSource { return artwork }).Style(s.Width(14), s.Height(14), s.NoShrink(true))
					} else {
						ui.Icon(glyph).Style(s.FontSize(14), s.TextColor(design.Ink3))
					}
					ui.Text(chip.label).Style(s.FontSize(12), s.TextColor(labelColor), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1))
				})
			})
		}}
}

func chipAppearance(chip composerChip, site *sitePreview) (string, *ui.SVG, ui.ImageSource) {
	label := chip.label
	var glyph *ui.SVG
	var artwork ui.ImageSource
	switch chip.kind {
	case "code":
		glyph = kit.Code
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
