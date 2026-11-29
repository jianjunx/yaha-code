// Command icon draws the app's icon: the white ground and the mark on it.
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
	"strconv"
	"strings"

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
// itself fills about 85% of it, so 870 puts the Y at two thirds of the
// canvas.
const markRatio = 870.0 / canvas

// The colors of the mark. The ground is plain white; the Y is the app's
// accent; the speed lines behind it are a step lighter, so the letter
// stays the loudest thing on the ground.
const (
	ground = "#ffffff"
	letter = "#0285ff"
	trail  = "#5aabff"
)

// pt is a point on the 24 grid.
type pt struct{ x, y float32 }

// shear leans a shape to the right, the way an italic does: the top of
// the shape moves right, the bottom stays where it was.
func shear(pts []pt, k, base float32) []pt {
	out := make([]pt, len(pts))
	for i, p := range pts {
		out[i] = pt{x: p.x + k*(base-p.y), y: p.y}
	}
	return out
}

// path turns points into a closed SVG path.
func path(pts []pt) string {
	var b strings.Builder
	for i, p := range pts {
		if i == 0 {
			b.WriteString("M")
		} else {
			b.WriteString("L")
		}
		b.WriteString(strconv.FormatFloat(float64(p.x), 'f', 2, 32))
		b.WriteString(" ")
		b.WriteString(strconv.FormatFloat(float64(p.y), 'f', 2, 32))
	}
	b.WriteString("Z")
	return b.String()
}

// rect is a bar of the trail.
func rect(x, y, w, h float32) string {
	f := func(v float32) string { return strconv.FormatFloat(float64(v), 'f', 2, 32) }
	return "M" + f(x) + " " + f(y) + "h" + f(w) + "v" + f(h) + "h" + f(-w) + "Z"
}

// The Y, drawn upright first: the outer corner of the left arm, the inner
// corner of it, the bottom of the V, the inner corner of the right arm,
// the outer corner of it, and the stem.
var yUpright = []pt{
	{5.4, 4.6},
	{9.3, 4.6},
	{12.0, 10.8},
	{14.7, 4.6},
	{18.6, 4.6},
	{14.4, 13.0},
	{14.4, 19.4},
	{9.6, 19.4},
	{9.6, 13.0},
}

// The lean of the letter, and the three bars of the trail behind it.
const (
	lean = 0.19
	barH = 1.2
)

// trailBars are the three horizontal lines: x of the left end, x of the
// right end, and the y of the top. They all end at the same x, so the
// three of them make a wedge pointing at the letter — a trail of speed,
// the way the Go mark trails its wordmark.
var trailBars = [][3]float32{
	{0.8, 7.0, 4.6},
	{2.4, 7.0, 7.6},
	{4.0, 7.0, 10.6},
}

// markSVG draws the letter and the trail. The letter is sheared; the
// trail stays horizontal, the way rules under italic type do.
func markSVG(trailColor string, bars [][3]float32) *ui.SVG {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24">`)
	b.WriteString(`<path d="` + path(shear(yUpright, lean, 19.4)) + `" fill="` + letter + `"/>`)
	for _, bar := range bars {
		b.WriteString(`<path d="` + rect(bar[0], bar[2], bar[1]-bar[0], barH) + `" fill="` + trailColor + `"/>`)
	}
	b.WriteString(`</svg>`)
	return ui.MustParseSVG([]byte(b.String()))
}

// The mark as it ships.
var mark = markSVG(trail, trailBars)

// The alternatives, kept so the mark can be compared before it is changed.
var alternatives = []struct {
	name  string
	glyph *ui.SVG
}{
	{"even-trail", markSVG(trail, [][3]float32{{0.8, 7.0, 4.6}, {0.8, 7.0, 7.6}, {0.8, 7.0, 10.6}})},
	{"stepped-trail", markSVG(trail, [][3]float32{{0.8, 7.0, 4.6}, {0.8, 5.6, 7.6}, {0.8, 4.2, 10.6}})},
	{"same-blue", markSVG(letter, trailBars)},
}

// iconView draws the ground with the mark centred on it. It scales to
// whatever size it is rendered at, so a contact sheet and the real icon
// are the same drawing.
func iconView(glyph *ui.SVG) func(c *ui.Context) {
	return func(c *ui.Context) {
		w, h := c.Size()
		size := min(w, h)
		ui.Box(c).Size(size, size).Radius(size * radius / canvas).
			Background(ui.Hex(ground)).
			Justify(ui.Center).AlignItems(ui.Center).
			Children(func() {
				ui.Image(c, glyph).Size(size*markRatio, size*markRatio)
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
