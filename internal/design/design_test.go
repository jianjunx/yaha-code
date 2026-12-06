package design

import "testing"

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
