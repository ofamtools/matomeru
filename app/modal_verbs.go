package app

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
)

// Values of the modal.clickOutside setting: what a mouse press behind the
// top modal (the engine's pointer.outside) does.
const (
	ModalClickOutsideIgnore = "ignore"
	ModalClickOutsideClose  = "close"
)

// registerModalStackVerbs replaces the core modal.open, modal.close and
// pointer.outside built-ins (same IDs) with ones that go through the modal
// stack, so every modal frame belongs to a modal object.
func (a *App) registerModalStackVerbs() {
	for id, fn := range map[string]func(core.State, core.Command) core.StepResult{
		core.CmdModalOpen:      a.modalOpen,
		core.CmdModalClose:     a.modalClose,
		core.CmdPointerOutside: a.pointerOutside,
	} {
		a.handle(id, fn)
	}
}

// modalOpen is modal.open {id, mode, focus, data}: it pushes a content modal
// onto the stack. data.title names it (the id when absent) and
// data.children, view nodes as JSON, are its content.
func (a *App) modalOpen(s core.State, c core.Command) core.StepResult {
	id := cmp.Or(c.Arg("id"), "modal")
	data, _ := c.Args["data"].(map[string]any)
	m := modal.NewContent(modal.ContentSpec{
		ID:           id,
		Mode:         c.Arg("mode"),
		Title:        cmp.Or(stringArg(data, "title"), id),
		WidthPct:     40,
		Children:     modalOpenContent(data),
		InitialFocus: strings.TrimPrefix(c.Arg("focus"), "modal."+id+"/"),
	})
	s = a.pushModal(s, m)
	if d, ok := c.Args["data"]; ok {
		s = withModalData(s, id, d)
	}
	return core.Next(s)
}

// modalClose is modal.close {id}: it closes the top modal, or the one named
// by id, through the stack. A frame no stack modal owns is removed as the
// core command did.
func (a *App) modalClose(s core.State, c core.Command) core.StepResult {
	id := c.Arg("id")
	if a.modals != nil && !a.modals.Empty() {
		if id == "" || id == a.modals.Top().ID() {
			return a.applyModalResult(s, modal.Result{Handled: true, Close: true, CloseReason: modal.CloseCancel})
		}
		if a.modals.Has(id) {
			s, _ = a.modals.Close(s, id, modal.CloseCancel)
			return core.Next(s)
		}
	}
	i := len(s.Modals) - 1
	if id != "" {
		i = slices.IndexFunc(s.Modals, func(f core.Frame) bool { return f.ID == id })
	}
	if i >= 0 {
		s.Modals = slices.Delete(slices.Clone(s.Modals), i, i+1)
	}
	return core.Next(s)
}

// pointerOutside answers a mouse press behind the top modal as the
// modal.clickOutside setting says: ignore (nothing) or close (the top
// modal gets modal.cancel, as esc sends). The focus never moves behind it.
func (a *App) pointerOutside(s core.State, c core.Command) core.StepResult {
	if a.modalClickOutside() != ModalClickOutsideClose {
		return core.Next(s)
	}
	return a.handleModal(s, core.Command{ID: modal.CmdCancel, Actor: c.Actor, Source: c.ID})
}

func (a *App) modalClickOutside() string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return ModalClickOutsideIgnore
	}
	return a.cfg.Settings.String(SetModalClickOutside, ModalClickOutsideIgnore)
}

// withViewTrap sets the focus trap the engine reads (Layout.Trap) from the
// view of s. The trap is solved when a frame is drawn; a command that runs
// after the stack moved in the same step (a modal's emitted command) needs
// the trap of what is open now, not of the last frame drawn.
func (a *App) withViewTrap(s core.State) core.State {
	root := a.View(s)
	trap := ui.FocusTrap(&root)
	if trap == nil {
		s.Layout.Trap = layout.FocusTrap{}
		return s
	}
	t := layout.FocusTrap{Active: true, ID: trap.ID, Inside: map[string]bool{}}
	collectNodeIDs(trap, t.Inside)
	s.Layout.Trap = t
	return s
}

func collectNodeIDs(n *ui.ViewNode, into map[string]bool) {
	if n.ID != "" {
		into[n.ID] = true
	}
	for i := range n.Children {
		collectNodeIDs(&n.Children[i], into)
	}
}

// modalOpenContent decodes data.children (view nodes) for modal.open; a
// modal with no content says so.
func modalOpenContent(data map[string]any) []ui.ViewNode {
	var nodes []ui.ViewNode
	if raw, ok := data["children"]; ok {
		if b, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(b, &nodes)
		}
	}
	if len(nodes) == 0 {
		nodes = []ui.ViewNode{text("", "nothing to show", "muted")}
	}
	return nodes
}

// withModalData keeps modal.open's data on the modal's frame.
func withModalData(s core.State, id string, d any) core.State {
	i := slices.IndexFunc(s.Modals, func(f core.Frame) bool { return f.ID == id })
	if i < 0 {
		return s
	}
	s.Modals = slices.Clone(s.Modals)
	s.Modals[i].Data = d
	return s
}

func stringArg(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}
