package kit

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"my-codex/internal/design"
)

func TestFlowMovesLeftToRightAndRespectsReducedMotion(t *testing.T) {
	design.SetMode(false)
	tt := ui.NewTester(func(c *ui.Context) { Flow(ui.Box(c).Size(200, 26).Background(design.Surface)) }, 200, 26)
	center := func() float64 {
		shot := tt.Image()
		surface := design.Surface.SRGB()
		var total, weighted float64
		for x := 0; x < 200; x++ {
			pixel := shot.RGBAAt(x, 13)
			weight := float64(abs(float32(int(pixel.R)-int(surface.R))) + abs(float32(int(pixel.G)-int(surface.G))) + abs(float32(int(pixel.B)-int(surface.B))))
			total += weight
			weighted += float64(x) * weight
		}
		if total == 0 {
			t.Fatal("running flow has no visible highlight")
		}
		return weighted / total
	}
	tt.Advance(350 * time.Millisecond)
	left := center()
	tt.Advance(500 * time.Millisecond)
	right := center()
	if right < left+40 {
		t.Fatalf("flow did not travel left to right: %v -> %v", left, right)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	before := append([]byte(nil), tt.Image().Pix...)
	tt.Advance(500 * time.Millisecond)
	if !bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("flow ignored reduced-motion preference")
	}
}

func TestLoadingStateHasPixelMotionAndElapsedTime(t *testing.T) {
	design.SetMode(false)
	tt := ui.NewTester(func(c *ui.Context) { LoadingState(c, "正在思考…", time.Time{}) }, 300, 45)
	if !tt.HasText("正在思考…") || !tt.HasText("0.0s") {
		t.Fatalf("missing loading state: %v", tt.Texts())
	}
	before := append([]byte(nil), tt.Image().Pix...)
	tt.Advance(350 * time.Millisecond)
	if bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("loading state does not animate")
	}
	tt.Advance(650 * time.Millisecond)
	if !tt.HasText("1.0s") {
		t.Fatalf("elapsed time did not update: %v", tt.Texts())
	}
}
