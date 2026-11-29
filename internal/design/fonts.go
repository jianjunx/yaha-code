package design

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// Beautiful UI ships Inter for interface copy and JetBrains Mono for code.
// The faces are embedded so the desktop app does not depend on what the
// machine happens to have installed.
//
//go:embed fonts/Inter-Regular.ttf
var interRegular []byte

//go:embed fonts/Inter-Medium.ttf
var interMedium []byte

//go:embed fonts/Inter-SemiBold.ttf
var interSemiBold []byte

//go:embed fonts/Inter-Bold.ttf
var interBold []byte

//go:embed fonts/JetBrainsMono-Regular.ttf
var monoRegular []byte

//go:embed fonts/JetBrainsMono-Bold.ttf
var monoBold []byte

func registerFonts() {
	for _, b := range [][]byte{interRegular, interMedium, interSemiBold, interBold} {
		_ = ui.RegisterFont(b, Sans)
	}
	for _, b := range [][]byte{monoRegular, monoBold} {
		_ = ui.RegisterFont(b, Mono)
	}
}
