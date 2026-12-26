package agent

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Auto-save writes a file's text back without being asked. The choice is
// the user's: off, when the editor loses the keyboard, or a moment after
// the last keystroke. Everything here runs off the buffer's version
// number — the editor has no edit callback, and a version compare is one
// read, so a million-line file costs the same as an empty one.

// setAutoSave chooses the mode and remembers it.
func (a *App) setAutoSave(mode string) {
	a.autoSave = normalizeAutoSave(mode)
	// A new mode starts its clock over: a delay left over from the old
	// one would save at once.
	a.autoSaveEditor = nil
	a.saveState()
}

// setAutoSaveDelay chooses how long the timed mode waits after the last
// keystroke.
func (a *App) setAutoSaveDelay(ms int) {
	a.autoSaveDelay = normalizeAutoSaveDelay(ms)
	a.autoSaveEditor = nil
	a.saveState()
}

// autoSaveTick is the frame's look at whether a save is due. It reads
// the tab on screen: the editor's focus, and the version of its buffer.
func (a *App) autoSaveTick() {
	c := ui.Current()
	if a.autoSaveCancel != nil {
		a.autoSaveCancel()
		a.autoSaveCancel = nil
	}
	if a.autoSave == "off" {
		a.autoSaveFocus = false
		return
	}
	t := a.activeTab()
	if t == nil || t.Kind != TabFile || t.Ed == nil || t.Ed.Buffer == nil {
		a.autoSaveEditor = nil
		a.autoSaveFocus = false
		return
	}
	v := t.Ed.Buffer.Version()
	if t.Ed != a.autoSaveEditor || v != a.autoSaveSeen {
		a.autoSaveEditor = t.Ed
		// The text moved: the wait, if any, starts from now.
		a.autoSaveSeen = v
		a.autoSaveAt = c.Now()
	}
	focused := t.Ed.Focused()
	switch {
	case !t.dirty():
		// Nothing to write; the clock rests until the next keystroke.
	case a.autoSave == "focus" && a.autoSaveFocus && !focused:
		// The keyboard left the editor: the moment 失焦时 waits for.
		a.saveFile(t.key(), nil)
	case a.autoSave == "delay" && !a.autoSaveAt.IsZero():
		remaining := time.Duration(a.autoSaveDelay)*time.Millisecond - c.Now().Sub(a.autoSaveAt)
		if remaining > 0 {
			a.autoSaveCancel = c.After(remaining, a.autoSaveTick)
		} else {
			// Only submit once while the asynchronous write is in flight.
			a.autoSaveAt = time.Time{}
			a.saveFile(t.key(), nil)
		}
	}
	a.autoSaveFocus = focused
}

// autoSaveOnLeaving writes a tab's file when the keyboard walks away from
// it for good — a tab switch, in the focus mode. The delay mode does not
// need this: its clock keeps running for the tab on screen, and a tab
// left behind has already saved itself by then.
func (a *App) autoSaveOnLeaving(t *Tab) {
	if a.autoSave != "focus" || t == nil || !t.dirty() {
		return
	}
	a.saveFile(t.key(), nil)
}
