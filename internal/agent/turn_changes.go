package agent

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"
)

type turnFileChange struct {
	patch          editor.FilePatch
	path           string
	operation      int
	added, removed int
	lines          []string
}

func (f *turnFileChange) appendLine(line string) {
	f.lines = append(f.lines, line)
	switch {
	case strings.HasPrefix(line, "+"):
		f.added++
	case strings.HasPrefix(line, "-"):
		f.removed++
	}
}

// A live turn diff is cumulative: replace the previous snapshot, including
// when the turn undoes its changes and the final diff is empty.
func (s *Session) setTurnDiff(id, diff string) {
	patches, err := editor.ParsePatch(diff)
	if strings.TrimSpace(diff) != "" && (err != nil || len(patches) == 0) {
		return
	}
	files := make([]turnFileChange, 0, len(patches))
	for _, patch := range patches {
		path := patch.NewName
		if path == "" {
			path = patch.OldName
		}
		if path == "" {
			continue
		}
		f := turnFileChange{path: path, patch: patch}
		for i, hunk := range patch.Hunks {
			if i > 0 {
				f.appendLine("…")
			}
			for _, line := range hunk.Lines {
				f.appendLine(line)
			}
		}
		files = append(files, f)
	}
	if s.finishedTurns == nil {
		s.finishedTurns = make(map[string]finishedTurn)
	}
	turn := s.finishedTurns[id]
	turn.files, turn.hasTurnDiff = files, true
	s.finishedTurns[id] = turn
}

func appliedFileChange(it *codex.Item) bool {
	return it.Kind == codex.KindFileChange && len(it.Changes) > 0 && (it.Status == "completed" || it.Status == "" && it.Complete)
}

// Restored turns carry per-operation file changes instead of the live snapshot.
func itemFileChanges(items []*codex.Item, cwd string) []turnFileChange {
	var files []turnFileChange
	counts := make(map[string]int)
	for _, it := range items {
		if !appliedFileChange(it) {
			continue
		}
		for _, ch := range it.Changes {
			if ch.Path == "" {
				continue
			}
			path := filepath.Clean(ch.Path)
			if filepath.IsAbs(path) && cwd != "" {
				if rel, err := filepath.Rel(cwd, path); err == nil {
					path = rel
				}
			}
			counts[path]++
			files = append(files, turnFileChange{path: path, operation: counts[path]})
			f := &files[len(files)-1]
			if ch.Diff == "" {
				continue
			}
			raw := (ch.Kind == "add" || ch.Kind == "delete") && !strings.HasPrefix(ch.Diff, "diff --git ") && !strings.HasPrefix(ch.Diff, "@@") && !strings.HasPrefix(ch.Diff, "--- ")
			patchText := ch.Diff
			if strings.HasPrefix(patchText, "@@") {
				patchText = "--- a/file\n+++ b/file\n" + patchText
			}
			inHunk := false
			for line := range strings.SplitSeq(strings.TrimSuffix(ch.Diff, "\n"), "\n") {
				switch {
				case raw && ch.Kind == "add":
					line = "+" + line
				case raw:
					line = "-" + line
				case strings.HasPrefix(line, "@@"):
					if inHunk {
						f.appendLine("…")
					}
					inHunk = true
					continue
				case !inHunk && (strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "diff --git ") || strings.HasPrefix(line, "index ")):
					continue
				}
				f.appendLine(line)
			}
			if patches, err := editor.ParsePatch(patchText); !raw && err == nil && len(patches) == 1 && (len(patches[0].Hunks) > 0 || patches[0].Binary) {
				f.patch.Hunks = append(f.patch.Hunks, patches[0].Hunks...)
				f.patch.Binary = patches[0].Binary
			} else {
				// Some restored operations only contain marked lines, without hunk coordinates.
				h := editor.PatchHunk{OldStart: 1, NewStart: 1}
				for _, line := range f.lines {
					if line == "…" {
						if len(h.Lines) > 0 {
							f.patch.Hunks = append(f.patch.Hunks, h)
						}
						h = editor.PatchHunk{OldStart: h.OldStart + h.OldLines, NewStart: h.NewStart + h.NewLines}
						continue
					}
					if line == "" {
						continue
					}
					switch line[0] {
					case '+':
						h.NewLines++
					case '-':
						h.OldLines++
					case ' ':
						h.NewLines++
						h.OldLines++
					case '\\':
					default:
						continue
					}
					h.Lines = append(h.Lines, line)
				}
				if len(h.Lines) > 0 {
					f.patch.Hunks = append(f.patch.Hunks, h)
				}
			}
		}
	}
	for i := range files {
		if counts[files[i].path] == 1 {
			files[i].operation = 0
		}
	}
	return files
}

func (f turnFileChange) label(path string) string {
	if f.operation > 0 {
		return fmt.Sprintf("%s · 第 %d 次", path, f.operation)
	}
	return path
}

func changeCounts(f turnFileChange) {
	if f.added > 0 {
		ui.Textf("+%d", f.added).Style(style.Font(design.Mono), style.FontSize(10.5), style.TextColor(design.GreenInk))
	}
	if f.removed > 0 {
		ui.Textf("-%d", f.removed).Style(style.Font(design.Mono), style.FontSize(10.5), style.TextColor(design.RedInk))
	}
}

func (a *App) turnChangeSummary(s *Session, g chatGroup, width float32) {

	const gap = 5
	measure := func(text, font string, size float32) float32 {

		w := ui.ShapeText(text, style.Of(style.Font(font), style.FontSize(size)), 0).Width
		return float32(math.Ceil(float64(w)))
	}
	files := g.files
	widths := make([]float32, len(files))
	var used float32
	fit := 0
	more := func(n int) string { return fmt.Sprintf("+%d 更多", n) }
	moreWidth := func(n int) float32 { return 10 + measure(more(n), design.Sans, 11) }
	for i, f := range files {
		// Include both borders and insets, the file icon and each inter-item gap.
		w := 2 + 16 + 14 + 6 + measure(f.label(filepath.Base(f.path)), design.Mono, 11)
		if f.added > 0 {
			w += 6 + measure(fmt.Sprintf("+%d", f.added), design.Mono, 10.5)
		}
		if f.removed > 0 {
			w += 6 + measure(fmt.Sprintf("-%d", f.removed), design.Mono, 10.5)
		}
		widths[i] = min(w, max(0, width))
		if fit == i {
			next := used + widths[i]
			if i > 0 {
				next += gap
			}
			if next <= width {
				used = next
				fit++
			}
		}
	}
	if fit < len(files) {
		for fit > 1 && used+gap+moreWidth(len(files)-fit) > width {
			used -= widths[fit-1] + gap
			fit--
		}
	}
	expanded := s.output[g.key] && fit < len(files)
	row := ui.Row().Key(g.key).Style(style.Width(style.Fill), style.Gap(gap), style.Align(style.Center))
	if expanded {
		row.Style(style.Wrap(true))
	} else if fit < len(files) {
		fit = max(1, fit)
		files = files[:fit]
		if fit == 1 {
			widths[0] = min(widths[0], max(0, width-gap-moreWidth(len(g.files)-1)))
		}
	}
	row.Children(func() {
		for i, f := range files {

			b := ui.ButtonBase().Key(i).Style(style.Height(27), style.Width(widths[i]), style.Overflow(style.Clip), style.Padding(0, 8, 0, 8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.BorderWidth(1), style.BorderColor(design.Line), style.Cursor(style.CursorPointer)).Label(f.label(f.path))
			hoverSurface(b, design.Surface, design.Inset, design.Hover)
			b.Children(func() {
				ui.Image(kit.FileGlyph(f.path)).Style(style.Width(14), style.Height(14), style.NoShrink(true))
				ui.Text(f.label(filepath.Base(f.path))).Style(style.Font(design.Mono), style.FontSize(11), style.TextColor(design.Link), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
				changeCounts(f)
			})
			b.OnClick(a.action(func() {
				path := f.path
				if !filepath.IsAbs(path) {
					root := s.Info.CWD
					if root == "" {
						root = a.workdir()
					}
					path = filepath.Join(root, path)
				}
				t := Tab{Kind: TabTurnDiff, Path: path, Title: f.label(filepath.Base(path)), TurnKey: fmt.Sprintf("%s/%s/%d", s.Info.ID, g.key, f.operation), Wrap: true}
				if i := a.tabAt(t.key()); i >= 0 {
					a.activateTab(i)
					return
				}
				if f.patch.Binary || len(f.patch.Hunks) > 0 {
					d := newDiffState()
					d.SetPatch(f.patch)
					t.Files = []editor.FilePatch{f.patch}
					t.Diffs = []*editor.DiffState{d}
				}
				a.tabs = append(a.tabs, t)
				a.activateTab(len(a.tabs) - 1)
			}))
			ui.TooltipBase(b, f.label(f.path), func(panel ui.Element) { fileChangePanel(panel, f) })
		}
		if fit < len(g.files) {
			label := more(len(g.files) - fit)
			if expanded {
				label = "收起"
			}
			ui.ButtonBase().Label(label).Style(style.Padding(0, 5, 0, 5), style.Height(27), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).OnClick(a.live.transcript.action(func() {
				if s.output == nil {
					s.output = make(map[string]bool)
				}
				s.output[g.key] = !expanded
			})).Children(func() { ui.Text(label).Style(style.FontSize(11), style.TextColor(design.Muted)) })
		}
	})
}

func fileChangePanel(panel ui.Element, f turnFileChange) {
	panel.Style(style.Width(350), style.MaxWidth(style.Percent(94)), style.Overflow(style.Clip))
	design.Popover(panel)
	panel.Children(func() {
		ui.Column().Style(style.Width(style.Fill)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Padding(7, 10), style.Gap(6), style.Align(style.Center), style.BorderColor(design.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Text(f.label(f.path)).Style(style.Font(design.Mono), style.FontSize(10.5), style.TextColor(design.Ink2), style.Grow(1), style.SingleLine(true), style.Ellipsis("…"))
				changeCounts(f)
			})
			drawLine := func(i int) {
				line := f.lines[i]
				bg, ink := design.Surface, design.Ink2
				if strings.HasPrefix(line, "+") {
					bg, ink = design.GreenTint, design.GreenInk
				}
				if strings.HasPrefix(line, "-") {
					bg, ink = design.RedTint, design.RedInk
				}
				sign, code := "", line
				if len(line) > 0 && strings.ContainsRune("+- ", rune(line[0])) {
					sign, code = line[:1], line[1:]
				}
				ui.Row().Style(style.Width(style.Fill), style.Background(bg), style.Padding(2, 10), style.Align(style.Start)).Children(func() {
					ui.Text(sign).Style(style.Font(design.Mono), style.FontSize(11), style.TextColor(ink), style.Width(16), style.NoShrink(true))
					ui.Text(code).Style(style.Font(design.Mono), style.FontSize(11), style.TextColor(ink), style.Grow(1), style.Shrink(1), style.SingleLine(true), style.Ellipsis("…"))
				})
			}
			if len(f.lines) == 0 {
				ui.Text("无文本差异").Style(style.Padding(6, 10), style.FontSize(11), style.TextColor(design.Muted))
				return
			}
			for i := range min(len(f.lines), 8) {
				drawLine(i)
			}
			if len(f.lines) > 8 {
				ui.Textf("还有 %d 行", len(f.lines)-8).Style(style.FontSize(10.5), style.TextColor(design.Muted), style.Padding(4, 10))
			}
		})
	})
}
