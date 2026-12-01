package kit

import (
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestRenderIcons draws every icon so a bad path can be seen.
//
//	MYCODEX_ICONS=/tmp/icons.png go test ./internal/kit -run TestRenderIcons
func TestRenderIcons(t *testing.T) {
	out := os.Getenv("MYCODEX_ICONS")
	if out == "" {
		t.Skip("set MYCODEX_ICONS=/tmp/icons.png")
	}
	icons := []*ui.SVG{
		Files, Search, GitBranch, Terminal, Folder, FolderOpen, FileCode,
		FileData, FileImage, FileConfig, GitCommit, GitCompare, Trash,
		Hook, Maximize, Rows, CaseSensitive, Refresh, Copy, X, Stop, Plus,
	}
	img := ui.Render(func(c *ui.Context) {
		ui.Row(c).Fill().Padding(10).Gap(10).Wrap().Children(func() {
			for _, ic := range icons {
				ui.Icon(c, ic).FontSize(22).TextColor(ui.Hex("#1b1b1d"))
			}
		})
	}, 320, 120, 2)
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, image.Image(img)); err != nil {
		t.Fatal(err)
	}
}
