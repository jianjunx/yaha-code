package agent

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"my-codex/internal/codex"
	"my-codex/internal/design"
)

type turnFileChange struct {
	path           string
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
		f := turnFileChange{path: path}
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
	indices := make(map[string]int)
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
			i, ok := indices[path]
			if !ok {
				i = len(files)
				indices[path] = i
				files = append(files, turnFileChange{path: path})
			}
			f := &files[i]
			if ch.Diff == "" {
				continue
			}
			if len(f.lines) > 0 {
				f.appendLine("…")
			}
			raw := (ch.Kind == "add" || ch.Kind == "delete") && !strings.HasPrefix(ch.Diff, "diff --git ") && !strings.HasPrefix(ch.Diff, "@@") && !strings.HasPrefix(ch.Diff, "--- ")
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
		}
	}
	return files
}

func changeCounts(c *ui.Context, f turnFileChange) {
	if f.added > 0 {
		ui.Textf(c, "+%d", f.added).Font(design.Mono).FontSize(10.5).TextColor(design.GreenInk)
	}
	if f.removed > 0 {
		ui.Textf(c, "-%d", f.removed).Font(design.Mono).FontSize(10.5).TextColor(design.RedInk)
	}
}

func turnChangeSummary(c *ui.Context, s *Session, g chatGroup) {
	files := g.files
	expanded := s.output[g.key]
	if !expanded && len(files) > 3 {
		files = files[:3]
	}
	ui.Row(c).Key(g.key).FillWidth().Wrap().Gap(5).AlignItems(ui.Center).Children(func() {
		for _, f := range files {
			c.Key(f.path)
			b := ui.ButtonBase(c).Height(27).MaxWidthPercent(100).PaddingX(8).Gap(6).AlignItems(ui.Center).Radius(6).Border(1, design.Line).Cursor(ui.CursorPointer).Label(f.path)
			hoverSurface(b, design.Surface, design.Inset, design.Hover)
			b.Children(func() {
				ui.Text(c, filepath.Base(f.path)).Font(design.Mono).FontSize(11).TextColor(design.Ink).SingleLine().Ellipsis("…").Shrink(1)
				changeCounts(c, f)
			})
			open := ui.Local(b, "full-diff", func() bool { return false })
			b.OnClick(func() { *open = !*open })
			ui.PopoverBase(c, b, open, func(panel ui.Element) { fileChangePanel(c, b, panel, f, true) })
			if !*open {
				ui.TooltipBase(c, b, func(panel ui.Element) { fileChangePanel(c, b, panel, f, false) })
			}
		}
		if len(g.files) > 3 {
			label := fmt.Sprintf("+%d 更多", len(g.files)-3)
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

func fileChangePanel(c *ui.Context, anchor, panel ui.Element, f turnFileChange, full bool) {
	panel.AttachTo(anchor, ui.AnchorBottomStart, ui.AnchorTopStart).Margin(4, 0, 0, 0).Width(350).MaxWidthPercent(94).Radius(9).Border(1, design.Line).Background(design.Surface).Clip()
	design.Shadow(panel, 3)
	panel.Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			ui.Row(c).FillWidth().Padding(7, 10).Gap(6).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(design.Line).Children(func() {
				ui.Text(c, f.path).Font(design.Mono).FontSize(10.5).TextColor(design.Ink2).Grow(1).SingleLine().Ellipsis("…")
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
					text := ui.Text(c, code).Font(design.Mono).FontSize(11).TextColor(ink).Grow(1).Shrink(1)
					if full {
						text.Selectable()
					} else {
						text.SingleLine().Ellipsis("…")
					}
				})
			}
			if len(f.lines) == 0 {
				ui.Text(c, "无文本差异").Padding(6, 10).FontSize(11).TextColor(design.Muted)
				return
			}
			if full {
				list := ui.Local(panel, "diff-scroll", func() ui.ListState { return ui.ListState{} })
				_, height := c.Size()
				ui.List(c, list, len(f.lines), drawLine).FillWidth().Height(min(220, height*.45, float32(len(f.lines))*21))
				return
			}
			for i := range min(len(f.lines), 8) {
				drawLine(i)
			}
			if len(f.lines) > 8 {
				ui.Textf(c, "还有 %d 行，点击文件查看", len(f.lines)-8).FontSize(10.5).TextColor(design.Muted).Padding(4, 10)
			}
		})
	})
}
