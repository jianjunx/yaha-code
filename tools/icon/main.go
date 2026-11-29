// Command icon draws the app's icon: the squircle and the mark on it.
//
// The icon is generated rather than kept as a binary blob, so the mark
// stays a piece of code that can be adjusted and re-rendered.
//
//	go run ./tools/icon              writes resources/icon.png
//	go run ./tools/icon -candidates  also writes the alternative marks
package main

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"

	"my-codex/internal/design"

	"github.com/egoist/mygo/ui"
)

// The icon canvas. The squircle fills it edge to edge, the way a macOS
// app icon does: the system draws no frame of its own.
const (
	canvas = 1024
	radius = 228 // 22.3% of the canvas, the macOS squircle proportion
)

// The mark is drawn on a 24 grid, the same grid the app's icons use, and
// scaled up to the canvas. The number is the size of that grid: the mark
// itself fills 62% of it, so 780 puts the Y at roughly half the canvas.
const markRatio = 780.0 / canvas

// svg builds an SVG from a body, the way the icon set does: one stroke
// width, round joins, no fill.
func svg(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

// The mark: a solid Y, the first letter of the name, with the arms cut on
// a slant at the top. The slant is what separates it from a typed letter:
// the arms end in the angles of a code bracket, and the mark reads as a Y
// and as a pair of chevrons at the same time.
var mark = svg(`<path d="M4.6 4.4h4.3L12 10.9l3.1-6.5h4.3l-4.8 8.6v6.6H9.4v-6.6z" fill="currentColor" stroke="none"/>`)

// The alternatives, kept so the mark can be compared before it is changed.
var alternatives = []struct {
	name  string
	glyph *ui.SVG
}{
	{"proportional", svg(`<path d="M4.6 4.4h4.3L12 10.9l3.1-6.5h4.3l-4.8 8.6v6.6H9.4v-6.6z" fill="currentColor" stroke="none"/>`)},
	{"proportional-cut", svg(`<path d="M4.4 5.2 8.9 4.4 12 10.9 15.1 4.4 19.6 5.2l-5 8.4v6H9.4v-6z" fill="currentColor" stroke="none"/>`)},
	{"proportional-wide", svg(`<path d="M4.2 4.4h4.6L12 11.2l3.2-6.8h4.6l-5.3 8.9v6.3H9.5v-6.3z" fill="currentColor" stroke="none"/>`)},
	{"plain-y", svg(`<path d="M3.6 4.4h4.6L12 10.6l3.8-6.2h4.6l-5.9 8.8v6.4H9.5v-6.4z" fill="currentColor" stroke="none"/>`)},
	{"stroke-y", svg(`<path d="M5.2 5.4 12 12.8 18.8 5.4" stroke-width="2.8"/><path d="M12 12.8v6.6" stroke-width="2.8"/>`)},
	{"slash-tail", svg(`<path d="M5.2 5.4 12 12.8 18.8 5.4" stroke-width="2.8"/><path d="M12.4 12.6 10.4 19.4" stroke-width="2.8"/>`)},
	{"brackets", svg(`<path d="M8.8 5.6 4 12l4.8 6.4" stroke-width="2.6"/><path d="M15.2 5.6 20 12l-4.8 6.4" stroke-width="2.6"/><path d="M12 9.6v9.8" stroke-width="2.6"/>`)},
	{"slash-foot", svg(`<path d="M3.6 4.4h4.6L12 10.6l3.8-6.2h4.6l-5.9 8.8v4.4L9.5 19.6v-6.4z" fill="currentColor" stroke="none"/>`)},
	{"y-c", svg(`<path d="M5.2 5.4 12 12.8 18.8 5.4" stroke-width="2.8"/><path d="M12 12.8v2.4c0 3.4-2.6 5.2-5.2 4.4-2.2-.7-3.2-3.1-2.4-5.1" stroke-width="2.8"/>`)},
}

// iconView draws the squircle with the mark centred on it. It scales to
// whatever size it is rendered at, so a contact sheet and the real icon
// are the same drawing.
func iconView(glyph *ui.SVG) func(c *ui.Context) {
	return func(c *ui.Context) {
		w, h := c.Size()
		size := min(w, h)
		ui.Box(c).Size(size, size).Radius(size * radius / canvas).
			Gradient(design.Accent, design.Purple, 135).
			Justify(ui.Center).AlignItems(ui.Center).
			Children(func() {
				ui.Icon(c, glyph).FontSize(size * markRatio).TextColor(ui.Hex("#ffffff"))
			})
	}
}

// render draws one icon and writes it as a PNG.
func render(path string, glyph *ui.SVG) error {
	img := ui.Render(iconView(glyph), canvas, canvas, 1)
	if img == nil {
		return fmt.Errorf("%s: nothing was drawn", path)
	}
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer out.Close()
	return png.Encode(out, img)
}

// sheet draws the alternatives side by side, so they can be compared at a
// glance before one of them is chosen.
func sheet(path string) error {
	const cell = 320
	img := image.NewRGBA(image.Rect(0, 0, cell*len(alternatives), cell))
	for i, alt := range alternatives {
		one := ui.Render(iconView(alt.glyph), cell, cell, 1)
		for y := 0; y < cell; y++ {
			for x := 0; x < cell; x++ {
				img.SetRGBA(i*cell+x, y, one.RGBAAt(x, y))
			}
		}
	}
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer out.Close()
	return png.Encode(out, img)
}

func main() {
	out := flag.String("out", "resources", "where to write the icon")
	candidates := flag.Bool("candidates", false, "also write the alternative marks")
	flag.Parse()

	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	path := filepath.Join(*out, "icon.png")
	if err := render(path, mark); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("wrote", path)

	if *candidates {
		for _, alt := range alternatives {
			p := filepath.Join(*out, "icon-"+alt.name+".png")
			if err := render(p, alt.glyph); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println("wrote", p)
		}
		sheetPath := filepath.Join(*out, "icon-candidates.png")
		if err := sheet(sheetPath); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("wrote", sheetPath)
	}
}
