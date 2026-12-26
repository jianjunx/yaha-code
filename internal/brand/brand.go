// Package brand draws Yaha Code's mark and app icon. The sidebar logo and
// the icon generator share this drawing, so the mark in the window and the
// application icon cannot drift apart.
package brand

import (
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The icon canvas. The squircle fills it edge to edge, the way a macOS
// app icon does: the system draws no frame of its own.
const (
	Canvas = 1024
	radius = 228 // 22.3% of the canvas, the macOS squircle proportion
)

// The mark is drawn on a 24 grid, the same grid the app's icons use, and
// scaled up to the canvas.
const markRatio = 850.0 / Canvas

// The colors of the mark. The ground is black and the letters are white,
// matching the app's monochrome accent; the speed lines behind them are
// gray, so the letter stays the loudest thing on the ground.
const (
	ground = "#000000"
	letter = "#ffffff"
	trail  = "#8a8a8a"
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

// Mark is the shipped mark as an SVG on the 24 grid: the blue Ya with its
// speed lines.
var Mark = mark.svg()

// Alternative is one candidate mark kept so the mark can be compared before
// it is changed.
type Alternative struct {
	Name  string
	Glyph *ui.SVG
}

// Alternatives are the candidate marks written by tools/icon -candidates.
var Alternatives = []Alternative{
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

// icon draws glyph as an app icon at size: the white squircle ground with
// the mark centred on it.
func icon(glyph *ui.SVG, size float32) ui.Element {
	return ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size*radius/Canvas), s.Background(s.Hex(ground)), s.Justify(s.Center), s.Align(s.Center)).
		Children(func() {
			ui.Image(glyph).Style(s.Width(size*markRatio), s.Height(size*markRatio))
		})
}

// Icon draws the app icon at size. The sidebar logo uses this same drawing
// as the packaged application icon.
func Icon(size float32) ui.Element {
	return icon(Mark, size)
}

// IconView draws glyph as an app icon filling the context, for rendering
// the icon (and the alternative marks) to an image.
func IconView(glyph *ui.SVG) func() {
	return func() {
		c := ui.Current()

		ui.Dynamic(func() { size := c.Size().Get(); icon(glyph, min(size.Width, size.Height)) })
	}
}
