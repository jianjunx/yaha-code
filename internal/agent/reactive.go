package agent

import (
	"my-codex/internal/design"

	"github.com/egoist/mygo/ui"
)

// Background updates publish only to the parts of the window that display
// them. Replacing the window also disposes native text input (including
// marked text), pointer capture and any open menus.
type liveViews struct {
	treeSelected                                                   *ui.Selector[string]
	treeSelection                                                  region
	treeBranches                                                   map[string]*region
	gitChanges, gitHistory, searchFields, terminal, sidebarSearch  region
	prediction, commitMessage                                      region
	transcript, reply, commandOutput, turn, threads, usage, notice region
	tree, git, file, tabs, suggestions, hooks, search              region
}

func (v *liveViews) refreshThreads() {
	v.threads.refresh()
	v.tabs.refresh()
}

// A turn change can alter both the transcript's waiting row and the
// controls around the editor. Neither region owns the editor itself.
func (v *liveViews) refreshTurn() {
	v.turn.refresh()
	v.transcript.refresh()
}

// A region shares a signal across its consumers in the current window.
// When it is off screen its next mount will read the latest model directly.
type region struct {
	revision *ui.Signal[uint64]
}

func (r *region) refresh() {
	if v := r.revision; v != nil {
		v.Set(v.Peek() + 1)
	}
}

func (r *region) read() uint64 {
	if r.revision == nil {
		r.revision = ui.NewSignal(uint64(0))
	}
	return r.revision.Get()
}

func (r *region) show(draw func()) {
	ui.DynamicOn(r.read, func(uint64) { draw() })
}

// Use for changes owned by one region. Rebuilding the window also remounts
// unrelated fields and makes scroll views flash when restoring their offsets.
func (r *region) action(fn func()) func() {
	return func() {
		fn()
		r.refresh()
	}
}

// The existing session and workspace models are also used outside the UI.
// Publish changes after a command or a window update finishes mutating them.
func (a *App) refresh() {
	if a.revision != nil {
		a.revision.Set(a.revision.Peek() + 1)
	}
}

func (a *App) action(fn func()) func() {
	if fn == nil {
		return nil
	}
	revision := a.revision
	return func() {
		fn()
		if revision != nil {
			revision.Set(revision.Peek() + 1)
		} else {
			a.refresh()
		}
	}
}

func (a *App) shortcut(mods ui.Modifiers, key ui.Key, fn func()) {
	ui.Shortcut(mods, key, a.action(fn))
}

func (a *App) view() {
	a.mount(a.windowContent)()
}

func (a *App) mount(component func()) func() {
	return func() {
		revision := ui.NewSignal(uint64(0))
		a.revision = revision
		a.live = liveViews{}
		fold := ui.AnimateTo(func() float32 {
			revision.Get()
			if a.collapsed {
				return 1
			}
			return 0
		}, design.EaseInOut)
		// Keep the rail stationary. Only the clipped panel width and content
		// pose follow these animations, so typing never remounts a tool.
		open := ui.AnimateTo(func() float32 {
			revision.Get()
			if a.panel == PanelNone {
				return 0
			}
			return 1
		}, design.EaseInOut)
		swap := ui.NewAnimated(1, design.EaseOut)
		ui.Watch(func() Panel { revision.Get(); return a.panel }, func(next, prev Panel) {
			if next != PanelNone && prev != PanelNone {
				swap.Jump(0)
				swap.Set(1)
			} else {
				swap.Jump(1)
			}
		})
		// Only structural changes rebuild this subtree. In particular a focused
		// widget reading selection or scroll state must not subscribe the window.
		c := ui.Current()
		type layout struct {
			revision         uint64
			fold             float32
			size             ui.Size
			bar              ui.TitleBar
			vibrancy, active bool
		}
		ui.DynamicOn(func() layout {
			return layout{
				revision: revision.Get(), fold: fold.Get(), size: c.Size().Get(),
				bar: c.TitleBar().Get(), vibrancy: c.Vibrancy().Get(), active: c.WindowActive().Get(),
			}
		}, func(layout) {
			a.revision, a.sidebarAnimation = revision, fold
			a.panelOpen, a.panelSwap = open, swap
			component()
		})
	}
}

type scrollPane uint8

const (
	scrollSidebar scrollPane = iota + 1
	scrollContent
	scrollTools
	scrollTabs
)

// MyGo hit-tests each scroll event at the current pointer. Consume a
// gesture's tail if it crosses a pane boundary, before a List or ScrollView
// can move. ScrollEnded only ends finger contact, not the ensuing momentum.
func (a *App) blockCrossPaneScroll(pane scrollPane, ev ui.ScrollEvent) bool {
	switch {
	case ev.Momentum, ev.Phase == ui.ScrollMoved, ev.Phase == ui.ScrollEnded:
		return a.scrollOwner != pane
	case ev.Phase == ui.ScrollCanceled:
		a.scrollOwner = 0
	default:
		// A fresh gesture or an independent wheel notch takes over immediately.
		a.scrollOwner = pane
	}
	return false
}

func scrollState(slot **ui.ScrollState) *ui.ScrollState {
	if *slot == nil {
		*slot = ui.NewScrollState()
	}
	return *slot
}

// DynamicOn mounts a replacement before disposing the previous subtree.
// Reuse the signal across that overlap so MyGo can carry the selection
// and edit history forward. An external model edit starts a new history.
type inputBinding struct {
	value *ui.Signal[string]
	users int
}

func (a *App) inputSignal(field *string) *ui.Signal[string] {
	if a.inputs == nil {
		a.inputs = make(map[*string]*inputBinding)
	}
	binding := a.inputs[field]
	if binding == nil || binding.value.Peek() != *field {
		binding = &inputBinding{value: ui.NewSignal(*field)}
		a.inputs[field] = binding
	}
	binding.users++
	ui.Watch(binding.value.Get, func(v, _ string) { *field = v })
	ui.OnCleanup(func() {
		binding.users--
		if binding.users == 0 && a.inputs[field] == binding {
			delete(a.inputs, field)
		}
	})
	return binding.value
}
