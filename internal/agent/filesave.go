package agent

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

// A file tab is an editor of its file: the text is the buffer's, ⌘S writes
// it back, and the tab says so with a dot until it lands. Everything here
// runs around that one idea — the write itself is the only part that is
// allowed to be slow, so it happens off the UI thread, and the tab is only
// marked saved once the bytes are on disk.

// saveActiveFile is ⌘S: write the file of the tab on screen. The editor
// has no save binding of its own, so the window owns the key wherever a
// file is open; anywhere else it does nothing.
func (a *App) saveActiveFile() {
	t := a.activeTab()
	if t == nil || t.Kind != TabFile || t.Ed == nil || t.Ed.Buffer == nil {
		return
	}
	if !t.dirty() {
		return
	}
	a.saveFile(t.key(), nil)
}

// saveFile writes a tab's editor back to its file and marks the tab saved
// when the bytes land. The text is taken as a snapshot, so typing while
// the write runs is not lost; the version the snapshot is of becomes the
// saved one, so an edit made after it keeps the tab dirty until the next
// save. after runs on the UI thread once it is done, for callers that
// close the tab or quit the app behind the save.
func (a *App) saveFile(key string, after func()) {
	t := a.tabByKey(key)
	if t == nil || t.Kind != TabFile || t.Ed == nil || t.Ed.Buffer == nil {
		if after != nil {
			after()
		}
		return
	}
	// A snapshot is safe to read from any goroutine, so the copy of the
	// text happens off the UI thread rather than on it.
	snap := t.Ed.Buffer.Snapshot()
	version := snap.Version()
	path := t.Path
	go func() {
		err := writeFileKeepMode(path, []byte(snap.String()))
		a.post(func() {
			if after != nil {
				defer a.refresh()
			}
			if err == nil && inside(a.workdir(), path) {
				a.queueFindRefresh()
			}
			tab := a.tabByKey(key)
			if tab == nil {
				// The tab went away while the write ran: the file is
				// written either way, and there is no dot left to clear.
				if after != nil {
					after()
				}
				return
			}
			if err != nil {
				a.setNotice("保存失败：" + shortErr(err.Error()))
			} else {
				tab.saved = version
				a.live.tabs.refresh()
				// A Markdown preview reads the loaded text while the tab
				// is clean, so the save refreshes it.
				if isMarkdownPath(path) && tab.Ed != nil && tab.Ed.Buffer != nil {
					tab.Body = tab.Ed.Buffer.String()
				}
				a.refreshGit()
			}
			if after != nil {
				after()
			}
		})
	}()
}

// writeFileKeepMode writes a file in place, keeping the mode it had: a
// save is not the moment to turn an executable into a plain file. A file
// that is gone — moved to the Trash while its tab was open — stays gone:
// a save writes the tab's text, it does not bring the file back.
func writeFileKeepMode(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, info.Mode().Perm())
}

// dirtyFileKeys are the keys of the tabs whose files hold unsaved edits,
// in strip order.
func (a *App) dirtyFileKeys() []string {
	var out []string
	for i := range a.tabs {
		if a.tabs[i].dirty() {
			out = append(out, a.tabs[i].key())
		}
	}
	return out
}

// askSaveOne asks what to do about one tab's unsaved edits: save them,
// drop them, or keep the tab open. keep runs once the tab is clean — it
// is the thing that was waiting on the answer, a close or a replacement.
func (a *App) askSaveOne(key string, keep func()) {
	t := a.tabByKey(key)
	if t == nil || !t.dirty() {
		if keep != nil {
			keep()
		}
		return
	}
	name := filepath.Base(t.Path)
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:    mygo.MessageWarning,
			Title:   "未保存的修改",
			Message: fmt.Sprintf("「%s」有未保存的修改", name),
			Detail:  "保存会写回磁盘；不保存则丢弃这些修改。",
			Buttons: []string{"保存", "取消", "不保存"},
			// The save is what a user means by closing; dismissing the
			// dialog keeps the tab, so it is the cancel button.
			DefaultButton:      0,
			CancelButton:       1,
			DestructiveButtons: []int{2},
		})
		if err != nil {
			// No dialog to answer — a headless run, or a shutting down
			// app. Keeping the tab is the safe reading of silence.
			return
		}
		switch res.Button {
		case 0:
			a.saveFile(key, keep)
		case 2:
			a.update(func() {
				if tab := a.tabByKey(key); tab != nil && tab.Ed != nil && tab.Ed.Buffer != nil {
					// Give the edits up: the saved version becomes the
					// one on screen, so the tab reads clean.
					tab.saved = tab.Ed.Buffer.Version()
				}
				if keep != nil {
					keep()
				}
			})
		}
	}()
}

// askSaveMany asks about several tabs at once — closing the strip,
// switching project, quitting. after runs once every one of them is clean,
// saved or given up.
func (a *App) askSaveMany(keys []string, after func()) {
	var dirty []string
	for _, k := range keys {
		if t := a.tabByKey(k); t != nil && t.dirty() {
			dirty = append(dirty, k)
		}
	}
	if len(dirty) == 0 {
		if after != nil {
			after()
		}
		return
	}
	n := len(dirty)
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:    mygo.MessageWarning,
			Title:   "未保存的修改",
			Message: fmt.Sprintf("%d 个文件有未保存的修改", n),
			Detail:  "保存会逐个写回磁盘；不保存则丢弃这些修改。",
			Buttons: []string{"全部保存", "取消", "不保存"},
			// Saving everything is the answer that loses nothing;
			// dismissing keeps the window as it is.
			DefaultButton:      0,
			CancelButton:       1,
			DestructiveButtons: []int{2},
		})
		if err != nil {
			return
		}
		switch res.Button {
		case 0:
			a.saveFiles(dirty, after)
		case 2:
			a.update(func() {
				for _, k := range dirty {
					if tab := a.tabByKey(k); tab != nil && tab.Ed != nil && tab.Ed.Buffer != nil {
						tab.saved = tab.Ed.Buffer.Version()
					}
				}
				if after != nil {
					after()
				}
			})
		}
	}()
}

// saveFiles writes the tabs of keys one by one and then runs after: one
// write at a time keeps the notices in order and the disk quiet.
func (a *App) saveFiles(keys []string, after func()) {
	if len(keys) == 0 {
		a.update(func() {
			if after != nil {
				after()
			}
		})
		return
	}
	a.saveFile(keys[0], func() { a.saveFiles(keys[1:], after) })
}

// saveAllSync writes every unsaved file back on the calling thread. It is
// for the one case with no next frame to finish the job in: the OS ending
// the session, where the quit cannot be held for a dialog.
func (a *App) saveAllSync() int {
	keys := a.dirtyFileKeys()
	saved := 0
	for _, k := range keys {
		t := a.tabByKey(k)
		if t == nil || t.Ed == nil || t.Ed.Buffer == nil {
			continue
		}
		snap := t.Ed.Buffer.Snapshot()
		if err := writeFileKeepMode(t.Path, []byte(snap.String())); err != nil {
			continue
		}
		t.saved = snap.Version()
		saved++
	}
	return saved
}

// quitWithUnsaved is the app's quit, held once when files are unsaved: the
// dialog asks, and the answer either saves everything and quits, quits
// without the edits, or keeps the window open.
func (a *App) quitWithUnsaved(e *mygo.QuitEvent) {
	if len(a.dirtyFileKeys()) == 0 {
		return
	}
	if e.SessionEnding {
		// Logout or restart: the quit cannot be canceled and the process
		// may go once this returns, so write what there is right now.
		a.saveAllSync()
		return
	}
	e.PreventDefault()
	a.askSaveMany(a.dirtyFileKeys(), func() { mygo.App.Quit() })
}
