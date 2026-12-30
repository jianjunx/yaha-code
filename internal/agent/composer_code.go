package agent

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"my-codex/internal/design"
)

// Keep the source in the editor so selection, copy and undo use the real text.
// Only the byte ranges need to travel with a saved draft.
type codeRange struct{ Start, End int }

const (
	codePasteLines = 10
	codePasteChars = 800
)

// Match syntax rather than length alone. Lists, paragraphs and bare URLs
// should remain editable even when they fill the composer.
var codeSyntax = regexp.MustCompile(`^(func|function|def|class|const|let|var|import|package|export|fn|struct|type)\s+\w` +
	`|^(if|for|while|return)\b.*[:;{]$|^[\w$.\[\]]+\s*:?=[^=]|=>|\w\([^)]*\)|[{};]$|^[{}\[\]],?$` +
	`|^"[^"]+"\s*:|^</?[\w-]+[ >]|^#(include|define)\b`)

func codeLines(text string) int {
	return 1 + strings.Count(strings.TrimSuffix(text, "\n"), "\n")
}

func longCode(text string) bool {
	if codeLines(text) < codePasteLines && utf8.RuneCountInString(text) < codePasteChars {
		return false
	}
	body := strings.TrimSpace(text)
	if strings.HasPrefix(body, "```") || strings.HasPrefix(body, "~~~") {
		return true
	}
	lines, matches := 0, 0
	// Bound the work on the UI thread for whole files.
	for line := range strings.Lines(body) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lines++
		if codeSyntax.MatchString(line) {
			matches++
		}
		if lines == 80 {
			break
		}
	}
	if lines == 1 {
		return matches == 1
	}
	return matches >= 2 && matches*3 >= lines
}

func composerPaste(text string) string {
	if longCode(text) {
		return text
	}
	return linkifyPaste(text)
}

// Process edits in reverse so offsets before each edit are still valid.
// Undo/redo and the native Paste menu report insertions here too.
func (b *composerBuffer) editCode(_ editor.Snapshot, next editor.Snapshot, changes []editor.Change) {
	for _, change := range slices.Backward(changes) {
		start, end := change.OldStart, change.OldEnd
		inserted := change.NewEnd - change.NewStart
		delta := inserted - (end - start)
		// Drop ranges touched by the edit and move the ones after it.
		i := 0
		for i < len(b.code) && b.code[i].End <= start {
			i++
		}
		j := i
		for j < len(b.code) && b.code[j].Start < end {
			j++
		}
		b.code = slices.Delete(b.code, i, j)
		for k := i; k < len(b.code); k++ {
			b.code[k].Start += delta
			b.code[k].End += delta
		}
		if inserted >= codePasteLines && longCode(next.Slice(change.NewStart, change.NewEnd)) {
			b.code = slices.Insert(b.code, i, codeRange{start, start + inserted})
		}
	}
}

func (b *composerBuffer) codeFor(draft string) []codeRange {
	if b.synced != draft {
		return nil
	}
	return b.code
}

func codeChip(text string, r codeRange) composerChip {
	source := text[r.Start:r.End]
	lines := codeLines(source)
	label := fmt.Sprintf("代码 · %d 行", lines)
	if lines == 1 {
		label = fmt.Sprintf("代码 · %d 字符", utf8.RuneCountInString(source))
	}
	return composerChip{start: r.Start, end: r.End, kind: "code", label: label, target: source}
}

func (a *App) codeChipPreview(row ui.Element, source string) {
	open := ui.NewSignal(false)
	row.Tooltip("预览代码").OnClick(func() { open.Set(!open.Peek()) })
	ui.PopoverBase(row, open, func(panel ui.Element) {
		design.Popover(panel)
		panel.Style(s.Padding(6))
		preview := a.codeState("", 0, true, source)
		preview.Label, preview.ReadOnly, preview.NoScrollPastEnd = "代码预览", true, true
		preview.Theme = a.codeTheme()
		size := ui.Current().Size()
		editor.View(preview).Style(
			s.Width(func() float32 { return min(520, max(1, size.Get().Width-40)) }),
			s.Height(func() float32 { return min(280, size.Get().Height*.55) }),
		)
	}, ui.Placement{Side: ui.SideTop, Offset: 4})
}
