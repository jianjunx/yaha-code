package design

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
)

// TestThemeIsBuiltOncePerMode checks that the frame's theme is shared rather
// than rebuilt: view() asks for it every frame.
func TestThemeIsBuiltOncePerMode(t *testing.T) {
	SetMode(false)
	light := Theme()
	if again := Theme(); again != light {
		t.Fatal("the light theme was built twice")
	}
	if light.Background != Bg || light.Text != Ink {
		t.Fatalf("the theme does not follow the tokens: %+v", light)
	}
	SetMode(true)
	dark := Theme()
	if dark == light || dark.Background != Bg {
		t.Fatal("the dark theme did not follow the mode")
	}
	if again := Theme(); again != dark {
		t.Fatal("the dark theme was built twice")
	}
	SetMode(false)
	if again := Theme(); again != light {
		t.Fatal("switching back did not reuse the light theme")
	}
}

// WCAG contrast for opaque text and backgrounds in the built-in palettes.
func luminance(c s.Color) float64 {
	linear := func(channel uint8) float64 {
		v := float64(channel) / 255
		if v <= .04045 {
			return v / 12.92
		}
		return math.Pow((v+.055)/1.055, 2.4)
	}
	return .2126*linear(c.R) + .7152*linear(c.G) + .0722*linear(c.B)
}

func TestAppearanceContrast(t *testing.T) {
	defer SetMode(DarkMode())
	for _, dark := range []bool{false, true, false} {
		SetMode(dark)
		p := Look(dark)
		if Theme().Focus != p.Focus || Link != p.Link || Info != p.Info || InfoTint != p.InfoTint || Accent == Link {
			t.Fatalf("dark=%v: inconsistent action, focus or information colors", dark)
		}
		for _, pair := range []struct {
			role   string
			fg, bg s.Color
		}{
			{"body", Ink, Surface}, {"sidebar", Ink2, Page}, {"menu", Ink2, Elevated},
			{"selected", AccentInk, AccentTint}, {"primary", OnAccent, Accent},
			{"hover", OnAccent, AccentHover}, {"pressed", OnAccent, AccentPressed},
			{"link", Link, Surface}, {"info", Link, InfoTint}, {"success", GreenInk, GreenTint},
			{"warning", OrangeInk, OrangeTint}, {"error", RedInk, RedTint},
		} {
			a, b := luminance(pair.fg), luminance(pair.bg)
			if ratio := (max(a, b) + .05) / (min(a, b) + .05); ratio < 4.5 {
				t.Errorf("dark=%v %s contrast %.2f, want at least 4.5", dark, pair.role, ratio)
			}
		}
	}
}
