package kit

import (
	"bytes"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"my-codex/internal/design"
)

func TestActivityClockStopsAndResumes(t *testing.T) {
	show := ui.NewSignal(true)
	var ticks int
	tt := ui.NewTester(func() {
		ui.Show(show.Get, func() {
			clock := activityClock(false)
			ui.Effect(func() { clock.Get(); ticks++ })
		})
	}, 100, 40)
	tt.Frame()
	before := ticks
	tt.Advance(time.Second)
	if n := ticks - before; n < 29 || n > 31 {
		t.Fatalf("activity clock ran %d times in one second", n)
	}
	tt.SetWindowActive(false)
	tt.Frame()
	if tt.Timers() != 0 {
		t.Fatal("inactive window kept an animation timer")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetWindowActive(true)
	tt.Frame()
	if tt.Timers() != 0 {
		t.Fatal("reduced motion restarted the animation timer")
	}
	tt.SetPreferences(ui.Preferences{})
	tt.Frame()
	if tt.Timers() != 1 {
		t.Fatalf("expected one timer on resume, got %d", tt.Timers())
	}
	show.Set(false)
	tt.Frame()
	if tt.Timers() != 0 {
		t.Fatal("unmounted activity kept its timer")
	}
}

func TestReducedMotionStillUpdatesElapsedTime(t *testing.T) {
	tt := ui.NewTesterWith(func() { ThinkingState("正在思考…", time.Time{}) }, 300, 45,
		ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.Advance(time.Second)
	if !tt.HasText("1.0s") {
		t.Fatalf("elapsed time stopped with the animation: %v", tt.Texts())
	}
}

func TestFlowMovesLeftToRightAndRespectsReducedMotion(t *testing.T) {
	design.SetMode(false)
	tt := ui.NewTester(func() { Flow(ui.Box().Style(s.Width(200), s.Height(26), s.Background(design.Surface))) }, 200, 26)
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
	tt := ui.NewTester(func() { LoadingState("正在思考…", time.Time{}) }, 300, 45)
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

func TestThinkingStarTwinklesAndRespectsReducedMotion(t *testing.T) {
	design.SetMode(false)
	tt := ui.NewTester(func() {
		ThinkingState("正在思考…", time.Time{})
	}, 300, 45)
	starCenter := func() [4]uint8 {
		p := tt.Image().RGBAAt(7, 16)
		return [4]uint8{p.R, p.G, p.B, p.A}
	}
	before := starCenter()
	tt.Advance(700 * time.Millisecond)
	if starCenter() == before || !tt.HasText("0.7s") {
		t.Fatal("the thinking star or elapsed time did not update")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	before = starCenter()
	tt.Advance(350 * time.Millisecond)
	if starCenter() != before {
		t.Fatal("the thinking star ignored reduced motion")
	}
}
