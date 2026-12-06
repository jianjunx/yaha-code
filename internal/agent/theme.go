package agent

import (
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// appearance is one of the three theme choices the window offers.
type appearance struct {
	value string
	label string
	hint  string
	icon  *ui.SVG
}

var appearances = []appearance{
	{value: "system", label: "跟随系统", hint: "跟着 macOS 的浅色与深色走", icon: kit.CircleHalf},
	{value: "light", label: "浅色", hint: "始终用浅色界面", icon: kit.Sun},
	{value: "dark", label: "深色", hint: "始终用深色界面", icon: kit.Moon},
}

// normalizeTheme turns a stored value into one of the three modes.
func normalizeTheme(v string) string {
	for _, a := range appearances {
		if a.value == v {
			return v
		}
	}
	return "system"
}

// themeSource is the mode as MyGo's app appearance, so the native title bar
// and menus follow the page.
func themeSource(mode string) mygo.ThemeSource {
	switch mode {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	}
	return mygo.ThemeSystem
}

// systemDark asks the desktop for its appearance. It yields false where no
// app is running, as in the screenshot tests.
func systemDark() (dark bool) {
	defer func() { _ = recover() }()
	return mygo.Theme.IsDark()
}

// darkAppearance is the mode the next frame draws in. Following the system
// reads the cached answer: asking AppKit is a trip to the main thread, and
// the frame it draws should not wait for it. OnUpdated, and a switch back to
// "system", refresh the cache.
func (a *App) darkAppearance() bool {
	switch a.themeMode {
	case "dark":
		return true
	case "light":
		return false
	}
	if !a.systemDarkKnown {
		a.systemDark = systemDark()
		a.systemDarkKnown = true
	}
	return a.systemDark
}

// refreshSystemDark reads the desktop's appearance again, on the main
// thread, after the system changed it or the mode went back to following it.
func (a *App) refreshSystemDark() {
	a.systemDark, a.systemDarkKnown = systemDark(), true
}

// setThemeMode switches the appearance, remembers it, and hands it to the
// native window chrome.
func (a *App) setThemeMode(mode string) {
	a.themeMode = normalizeTheme(mode)
	// Following the system again: the desktop may have changed while the
	// window was not looking.
	a.systemDarkKnown = false
	if a.themeMode == "system" {
		a.refreshSystemDark()
	}
	a.saveState()
	a.applyChrome()
}

// toggleAppearance flips between light and dark, for ⇧⌘L.
func (a *App) toggleAppearance() {
	if a.darkAppearance() {
		a.setThemeMode("light")
		return
	}
	a.setThemeMode("dark")
}

// applyChrome pushes the appearance to the native window: its background
// color, so a resize never flashes the other mode, and its appearance, so
// the traffic lights and menus match.
func (a *App) applyChrome() {
	if want := themeSource(a.themeMode); mygo.Theme.Source() != want {
		mygo.Theme.SetSource(want)
	}
	a.syncChrome()
}

// syncChrome repaints the native window for the mode on screen, without
// touching the app's appearance, so a system change does not loop back.
func (a *App) syncChrome() {
	dark := a.darkAppearance()
	bg := design.WindowBackground(dark)
	a.mu.Lock()
	win := a.win
	a.mu.Unlock()
	if win != nil {
		_ = win.SetBackgroundColor(bg)
		win.Invalidate()
	}
}
