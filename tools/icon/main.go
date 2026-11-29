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
	"math"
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
// scaled up to the canvas.
const markRatio = 850.0 / canvas

// The colors of the mark. The ground is plain white; the letters are the
// app's accent; the speed lines behind them are a step lighter, so the
// letter stays the loudest thing on the ground.
const (
	ground = "#ffffff"
	letter = "#0285ff"
	trail  = "#5aabff"
)

// f formats a number for an SVG path.
func f(v float32) string {
	return strconv.FormatFloat(float64(v), 'f', 2, 32)
}

// corner is a point of a letter's outline together with how round that
// corner should be.
type corner struct {
	x, y float32
	r    float32
}

// roundedPath draws a closed outline whose every corner is rounded: each
// corner becomes a quadratic curve that starts and ends on the two edges
// meeting there. A letter drawn this way keeps its weight but loses the
// sharp edges, and reads as soft rather than machined.
func roundedPath(cs []corner) string {
	n := len(cs)
	entry := make([]corner, n)
	exit := make([]corner, n)
	for i, c := range cs {
		prev, next := cs[(i-1+n)%n], cs[(i+1)%n]
		d1 := math.Hypot(float64(prev.x-c.x), float64(prev.y-c.y))
		d2 := math.Hypot(float64(next.x-c.x), float64(next.y-c.y))
		// A corner may not eat more than half of the edge it sits on.
		r1 := math.Min(float64(c.r), d1/2)
		r2 := math.Min(float64(c.r), d2/2)
		entry[i] = corner{
			x: c.x + float32(float64(prev.x-c.x)/d1*r1),
			y: c.y + float32(float64(prev.y-c.y)/d1*r1),
		}
		exit[i] = corner{
			x: c.x + float32(float64(next.x-c.x)/d2*r2),
			y: c.y + float32(float64(next.y-c.y)/d2*r2),
		}
	}
	var b strings.Builder
	b.WriteString("M" + f(entry[0].x) + " " + f(entry[0].y))
	for j := 0; j < n; j++ {
		if j > 0 {
			b.WriteString("L" + f(entry[j].x) + " " + f(entry[j].y))
		}
		b.WriteString("Q" + f(cs[j].x) + " " + f(cs[j].y) + " " + f(exit[j].x) + " " + f(exit[j].y))
	}
	b.WriteString("Z")
	return b.String()
}

// circlePath is a circle written as a path, so that two of them can be
// cut out of one shape — the counter of the a.
func circlePath(cx, cy, r float32) string {
	return "M" + f(cx-r) + " " + f(cy) +
		"A" + f(r) + " " + f(r) + " 0 1 0 " + f(cx+r) + " " + f(cy) +
		"A" + f(r) + " " + f(r) + " 0 1 0 " + f(cx-r) + " " + f(cy) + "Z"
}

// The Y, drawn upright; the lean is applied to the whole letter group
// afterwards. The outline runs: across the top of the left arm, down its
// inner edge to where the arms meet, up the inner edge of the right arm,
// across its top, down its outer edge to the right shoulder, down the
// stem, across the bottom, up the left of the stem and back out along
// the outer edge of the left arm.
var yShape = []corner{
	{6.0, 5.0, 1.5},    // top-left of the left arm
	{9.2, 5.0, 1.1},    // top-right of the left arm
	{11.6, 10.6, 0.9},  // where the arms meet
	{14.0, 5.0, 1.1},   // top-left of the right arm
	{17.2, 5.0, 1.5},   // top-right of the right arm
	{13.55, 12.0, 0.8}, // right shoulder
	{13.55, 18.2, 1.0}, // bottom-right of the stem
	{9.65, 18.2, 1.0},  // bottom-left of the stem
	{9.65, 12.0, 0.8},  // left shoulder
}

// The ways the bowl of the a can be drawn.
const (
	aRing  = "ring"  // a ring whose counter sits to the left
	aSpur  = "spur"  // the same ring with a tail at the foot of the stem
	aUnion = "union" // a solid bowl with a straight stem beside it
)

// markSpec is the whole mark: the Y, the small a tucked into its lower
// right corner, and the speed lines trailing behind.
type markSpec struct {
	y      []corner
	aCx    float32 // centre of the bowl of the a
	aCy    float32
	aR     float32 // outer radius of the bowl
	aT     float32 // weight of the bowl
	aOff   float32 // how far the counter of the a sits to the left
	aSpur  float32 // how far the foot of the stem reaches past the bowl
	aStyle string
	bars   [][3]float32
	barH   float32
	lean   float32 // how far the letters lean to the right
	base   float32 // the line the lean pivots on
}

// a draws the small letter. It sits at the lower right of the Y, so the
// two of them read as Ya.
func (m markSpec) a() string {
	var b strings.Builder
	switch m.aStyle {
	case aUnion:
		// A solid bowl with a straight stem on its right, and the
		// counter cut out of the bowl in the colour of the ground.
		b.WriteString(`<circle cx="` + f(m.aCx) + `" cy="` + f(m.aCy) +
			`" r="` + f(m.aR) + `" fill="` + letter + `"/>`)
		b.WriteString(`<rect x="` + f(m.aCx+m.aR-m.aT) + `" y="` + f(m.aCy-m.aR) +
			`" width="` + f(m.aT) + `" height="` + f(2*m.aR+m.aSpur) +
			`" rx="` + f(m.aT/2) + `" fill="` + letter + `"/>`)
		b.WriteString(`<circle cx="` + f(m.aCx-m.aOff) + `" cy="` + f(m.aCy) +
			`" r="` + f(m.aR-m.aT) + `" fill="` + ground + `"/>`)
	default:
		// A ring: an outer circle with the counter cut out of it. The
		// counter sits to the left, so the heavier right side of the
		// bowl is the stem of the letter.
		b.WriteString(`<path d="` + circlePath(m.aCx, m.aCy, m.aR) + ` ` +
			circlePath(m.aCx-m.aOff, m.aCy, m.aR-m.aT) +
			`" fill-rule="evenodd" fill="` + letter + `"/>`)
		if m.aStyle == aSpur {
			b.WriteString(`<rect x="` + f(m.aCx+m.aR-m.aT) + `" y="` + f(m.aCy+m.aR-m.aT) +
				`" width="` + f(m.aT) + `" height="` + f(m.aT+m.aSpur) +
				`" rx="` + f(m.aT/3) + `" fill="` + letter + `"/>`)
		}
	}
	return b.String()
}

// svg draws the mark.
func (m markSpec) svg() *ui.SVG {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24">`)
	for _, bar := range m.bars {
		w := bar[1] - bar[0]
		b.WriteString(`<path d="M` + f(bar[0]) + ` ` + f(bar[2]) + `h` + f(w) +
			`v` + f(m.barH) + `h` + f(-w) + `Z" fill="` + trail + `"/>`)
	}
	// The letters lean to the right: the group is skewed about the
	// baseline, so both letters keep their feet on the same line.
	b.WriteString(`<g transform="matrix(1,0,` + f(-m.lean) + `,1,` + f(m.lean*m.base) + `,0)">`)
	b.WriteString(`<path d="` + roundedPath(m.y) + `" fill="` + letter + `"/>`)
	b.WriteString(m.a())
	b.WriteString(`</g>`)
	b.WriteString(`</svg>`)
	return ui.MustParseSVG([]byte(b.String()))
}

// The mark as it ships.
var mark = markSpec{
	y:      yShape,
	aCx:    17.1,
	aCy:    14.3,
	aR:     2.8,
	aT:     1.3,
	aOff:   0.45,
	aSpur:  0.7,
	aStyle: aUnion,
	// The speed lines trail the letter: they sit level with the middle
	// of the Y, from y 8 to 15.25, which puts the middle of the group
	// on the middle of the letter (the Y runs from 5 to 18.2).
	bars: [][3]float32{
		{1.0, 7.4, 8.0},
		{2.7, 7.4, 11.0},
		{4.4, 7.4, 14.0},
	},
	barH: 1.25,
	lean: 0.19,
	base: 18.2,
}

// The alternatives, kept so the mark can be compared before it is changed.
var alternatives = []struct {
	name  string
	glyph *ui.SVG
}{
	{"bars-up", barsDown(mark, -3)},
	{"bars-down2", barsDown(mark, -1)},
	{"bars-down4", barsDown(mark, 1)},
}

// barsDown moves the speed lines up or down as a group.
func barsDown(m markSpec, dy float32) *ui.SVG {
	c := m
	c.bars = make([][3]float32, len(m.bars))
	for i, bar := range m.bars {
		c.bars[i] = [3]float32{bar[0], bar[1], bar[2] + dy}
	}
	return c.svg()
}

// variant copies the mark and changes it.
func variant(m markSpec, change func(*markSpec)) *ui.SVG {
	c := m
	change(&c)
	return c.svg()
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
	if err := render(path, mark.svg()); err != nil {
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
