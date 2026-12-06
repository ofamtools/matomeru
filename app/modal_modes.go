package app

import (
	"slices"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/modal"
)

// Modal mode layers.
//
// The modal stack is the one source of truth for every modal frame
// (settleModal runs modal.Stack.Sync after every command): a frame's focus
// and mode come from its modal. The app also runs typing layers over
// whatever surface has the focus, a modal included: the filter (filter.start
// sets ModeFilter), hints (ModeHints), and any handler or posted function
// that writes the top frame's mode. Such a mode belongs to the app, not to
// the modal, so the modal's Mode() cannot report it; it is kept here, per
// modal, and laid over the synced frame until a command writes the frame's
// mode again (back to the modal's own mode, which ends the layer) or the
// modal leaves the stack. The focus has no layer: it always comes from the
// modal, so nothing can move it behind the top modal.

// noteModalModes records the mode a command wrote on a stack modal's frame
// (prev is the state before the command, next after it; a frame the
// command opened counts as written) when that mode is not the modal's
// own. It returns next unchanged.
func (a *App) noteModalModes(prev, next core.State) core.State {
	if a.modals == nil || a.modals.Empty() {
		a.nav.modalModes = nil
		return next
	}
	for _, f := range next.Modals {
		m := a.modals.Get(f.ID)
		if m == nil {
			continue
		}
		i := slices.IndexFunc(prev.Modals, func(p core.Frame) bool { return p.ID == f.ID })
		if i >= 0 && prev.Modals[i].Mode == f.Mode {
			continue // the command did not write this frame's mode
		}
		if f.Mode == "" || f.Mode == m.Mode() {
			delete(a.nav.modalModes, m)
			continue
		}
		if a.nav.modalModes == nil {
			a.nav.modalModes = map[modal.Modal]string{}
		}
		a.nav.modalModes[m] = f.Mode
	}
	return next
}

// applyModalModes lays each recorded mode over its modal's synced frame and
// forgets the layers of modals no longer on the stack.
func (a *App) applyModalModes(s core.State) core.State {
	if len(a.nav.modalModes) == 0 {
		return s
	}
	var out []core.Frame
	for m, mode := range a.nav.modalModes {
		if a.modals.Get(m.ID()) != m {
			delete(a.nav.modalModes, m)
			continue
		}
		i := slices.IndexFunc(s.Modals, func(f core.Frame) bool { return f.ID == m.ID() })
		if i < 0 || s.Modals[i].Mode == mode {
			continue
		}
		if out == nil {
			out = slices.Clone(s.Modals)
		}
		out[i].Mode = mode
	}
	if out != nil {
		s.Modals = out
	}
	return s
}
