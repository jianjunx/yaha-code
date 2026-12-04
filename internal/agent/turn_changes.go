package agent

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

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

func changeCounts(c *ui.Context, f turnFileChange) {
	if f.added > 0 {
		ui.Textf(c, "+%d", f.added).Font(design.Mono).FontSize(10.5).TextColor(design.GreenInk)
	}
	if f.removed > 0 {
		ui.Textf(c, "-%d", f.removed).Font(design.Mono).FontSize(10.5).TextColor(design.RedInk)
	}
}

func (a *App) turnChangeSummary(c *ui.Context, s *Session, g chatGroup, width float32) {
	const gap = 5
	measure := func(text, font string, size float32) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: text, Font: font, Size: size})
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
	row := ui.Row(c).Key(g.key).FillWidth().Gap(gap).AlignItems(ui.Center)
	if expanded {
		row.Wrap()
	} else if fit < len(files) {
		fit = max(1, fit)
		files = files[:fit]
		if fit == 1 {
			widths[0] = min(widths[0], max(0, width-gap-moreWidth(len(g.files)-1)))
		}
	}
	row.Children(func() {
		for i, f := range files {
			c.Key(i)
			b := ui.ButtonBase(c).Height(27).Width(widths[i]).Clip().PaddingX(8).Gap(6).AlignItems(ui.Center).Radius(6).Border(1, design.Line).Cursor(ui.CursorPointer).Label(f.label(f.path))
			hoverSurface(b, design.Surface, design.Inset, design.Hover)
			b.Children(func() {
				ui.Image(c, kit.FileGlyph(f.path)).Size(14, 14).Shrink(0)
				ui.Text(c, f.label(filepath.Base(f.path))).Font(design.Mono).FontSize(11).TextColor(design.AccentInk).SingleLine().Ellipsis("…").Shrink(1)
				changeCounts(c, f)
			})
			b.OnClick(func() {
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
			})
			ui.TooltipBase(c, b, func(panel ui.Element) { fileChangePanel(c, b, panel, f) })
		}
		if fit < len(g.files) {
			label := more(len(g.files) - fit)
			if expanded {
				label = "收起"
			}
			ui.ButtonBase(c).Label(label).PaddingX(5).Height(27).Center().Cursor(ui.CursorPointer).OnClick(func() {
				if s.output == nil {
					s.output = make(map[string]bool)
				}
				s.output[g.key] = !expanded
			}).Children(func() { ui.Text(c, label).FontSize(11).TextColor(design.Muted) })
		}
	})
}

func fileChangePanel(c *ui.Context, anchor, panel ui.Element, f turnFileChange) {
	panel.AttachTo(anchor, ui.AnchorBottomStart, ui.AnchorTopStart).Margin(4, 0, 0, 0).Width(350).MaxWidthPercent(94).Radius(9).Border(1, design.Line).Background(design.Surface).Clip()
	design.Shadow(panel, 3)
	panel.Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			ui.Row(c).FillWidth().Padding(7, 10).Gap(6).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(design.Line).Children(func() {
				ui.Text(c, f.label(f.path)).Font(design.Mono).FontSize(10.5).TextColor(design.Ink2).Grow(1).SingleLine().Ellipsis("…")
				changeCounts(c, f)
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
				ui.Row(c).FillWidth().Background(bg).Padding(2, 10).AlignItems(ui.Start).Children(func() {
					ui.Text(c, sign).Font(design.Mono).FontSize(11).TextColor(ink).Width(16).Shrink(0)
					ui.Text(c, code).Font(design.Mono).FontSize(11).TextColor(ink).Grow(1).Shrink(1).SingleLine().Ellipsis("…")
				})
			}
			if len(f.lines) == 0 {
				ui.Text(c, "无文本差异").Padding(6, 10).FontSize(11).TextColor(design.Muted)
				return
			}
			for i := range min(len(f.lines), 8) {
				drawLine(i)
			}
			if len(f.lines) > 8 {
				ui.Textf(c, "还有 %d 行", len(f.lines)-8).FontSize(10.5).TextColor(design.Muted).Padding(4, 10)
			}
		})
	})
}
