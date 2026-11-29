package agent

import (
	"fmt"
	"os"
	"time"

	"github.com/egoist/mygo"
)

// capture writes a PNG of the window when MYCODEX_CAPTURE names a path. It is
// how the UI is checked while iterating; it does nothing otherwise.
func capture(win *mygo.Window) {
	path := os.Getenv("MYCODEX_CAPTURE")
	if path == "" {
		return
	}
	delay := 1400 * time.Millisecond
	if v := os.Getenv("MYCODEX_CAPTURE_DELAY"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			delay = d
		}
	}
	time.Sleep(delay)
	png, err := win.CapturePage()
	if err != nil {
		fmt.Fprintln(os.Stderr, "capture:", err)
		return
	}
	if err := os.WriteFile(path, png, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "capture:", err)
		return
	}
	fmt.Fprintln(os.Stderr, "captured", path)
	if os.Getenv("MYCODEX_CAPTURE_QUIT") == "1" {
		win.Close()
	}
}
