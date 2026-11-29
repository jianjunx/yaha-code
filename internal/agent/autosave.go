package agent

import "time"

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
	a.autoSaveAt = time.Time{}
	a.saveState()
}

// setAutoSaveDelay chooses how long the timed mode waits after the last
// keystroke.
func (a *App) setAutoSaveDelay(ms int) {
	a.autoSaveDelay = normalizeAutoSaveDelay(ms)
	a.autoSaveAt = time.Time{}
	a.saveState()
}

// autoSaveTick is the frame's look at whether a save is due. It reads
// the tab on screen: the editor's focus, and the version of its buffer.
func (a *App) autoSaveTick() {
	if a.autoSave == "off" {
		a.autoSaveFocus = false
		return
	}
	t := a.activeTab()
	if t == nil || t.Kind != TabFile || t.Ed == nil || t.Ed.Buffer == nil {
		a.autoSaveFocus = false
		return
	}
	v := t.Ed.Buffer.Version()
	if v != a.autoSaveSeen {
		// The text moved: the wait, if any, starts from now.
		a.autoSaveSeen = v
		a.autoSaveAt = time.Now()
	}
	focused := t.Ed.Focused()
	switch {
	case !t.dirty():
		// Nothing to write; the clock rests until the next keystroke.
	case a.autoSave == "focus" && a.autoSaveFocus && !focused:
		// The keyboard left the editor: the moment 失焦时 waits for.
		a.saveFile(t.key(), nil)
	case a.autoSave == "delay" && !a.autoSaveAt.IsZero() &&
		time.Since(a.autoSaveAt) >= time.Duration(a.autoSaveDelay)*time.Millisecond:
		a.saveFile(t.key(), nil)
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
