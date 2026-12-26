package kit

import (
	"image/png"
	"os"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestRenderIcons draws every embedded Lucide icon so a bad path can be seen.
//
//	MYCODEX_ICONS=/tmp/icons.png go test ./internal/kit -run TestRenderIcons
func TestRenderIcons(t *testing.T) {
	out := os.Getenv("MYCODEX_ICONS")
	if out == "" {
		t.Skip("set MYCODEX_ICONS=/tmp/icons.png")
	}
	files, err := lucideFS.ReadDir("lucide")
	if err != nil {
		t.Fatal(err)
	}
	const columns, cell = 10, 32
	rows := (len(files) + columns - 1) / columns
	img := ui.Render(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true)).Children(func() {
			for _, file := range files {
				ic := lucide(strings.TrimSuffix(file.Name(), ".svg"))
				ui.Icon(ic).Style(s.FontSize(22), s.Margin(5), s.TextColor(s.Hex("#1b1b1d")))
			}
		})
	}, columns*cell, rows*cell, 2)
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
