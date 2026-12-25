package brand

import (
	"image/color"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMarkIsTheIconGrid(t *testing.T) {
	if w, h := ui.ImageSize(Mark); w != 24 || h != 24 {
		t.Fatalf("mark size = %v x %v, want 24 x 24", w, h)
	}
}

// The packaged application icon must come from the same drawing the
// sidebar shows; regenerate it with `go run ./tools/icon` when the mark
// changes.
func TestPackagedIconMatchesMark(t *testing.T) {
	f, err := os.Open("../../resources/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	got := ui.Render(IconView(Mark), Canvas, Canvas, 1)
	if got == nil {
		t.Fatal("icon rendered nothing")
	}
	if got.Bounds() != want.Bounds() {
		t.Fatalf("icon bounds = %v, want %v (run go run ./tools/icon)", got.Bounds(), want.Bounds())
	}
	for y := got.Bounds().Min.Y; y < got.Bounds().Max.Y; y++ {
		for x := got.Bounds().Min.X; x < got.Bounds().Max.X; x++ {
			if got.RGBAAt(x, y) != color.RGBAModel.Convert(want.At(x, y)).(color.RGBA) {
				t.Fatalf("icon pixel (%d,%d) = %v, want %v (run go run ./tools/icon)",
					x, y, got.RGBAAt(x, y), want.At(x, y))
			}
		}
	}
}
