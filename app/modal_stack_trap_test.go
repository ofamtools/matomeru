package app

import (
	"encoding/json"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
)

// stackPairs open one modal over another, the stacks people use most.
var stackPairs = []struct {
	name string
	want []string // the stack, bottom to top
	open func(t *testing.T) (*App, *Driver)
}{
	{"form>path", []string{"form", "path"}, func(t *testing.T) (*App, *Driver) {
		a, d := demoLegacy(t)
		d.Keys("2", "n")
		formToField(t, a, d, "defaultDir")
		d.Keys("p")
		return a, d
	}},
	{"form>ref", []string{"form", "ref"}, func(t *testing.T) (*App, *Driver) {
		a, d := demoLegacy(t)
		d.Keys("2", "n")
		formToField(t, a, d, "parent")
		d.Keys("p")
		return a, d
	}},
	{"palette>ref", []string{"palette", "ref"}, func(t *testing.T) (*App, *Driver) {
		a, d := demoLegacy(t)
		a.bind.specs = append(a.bind.specs, core.CommandSpec{
			ID: "modaltrap.test.cmd", Description: "Command with a ref param",
			Params: []core.ParamSpec{{Name: "target", Type: core.ParamRef, RefKinds: []string{data.KindTask}}},
		})
		d.Keys(":")
		d.Type("modaltrap.test.cmd")
		d.Keys("tab", "p")
		return a, d
	}},
	{"record.page>picker", []string{recordPageModalID, recordFieldEnumModalID}, func(t *testing.T) (*App, *Driver) {
		a, d, _, _ := fieldEditFixture(t, "priority")
		d.Keys("enter")
		return a, d
	}},
}

func formToField(t *testing.T, a *App, d *Driver, field string) {
	t.Helper()
	fm := a.activeRecordForm().Model()
	idx := slices.IndexFunc(fm.Specs, func(p core.ParamSpec) bool { return p.Name == field })
	if idx < 0 {
		t.Fatalf("task form has no %s field", field)
	}
	for i := 0; i < 40 && fm.ActiveIdx != idx; i++ {
		if fm.ActiveIdx < idx {
			d.Keys("j")
		} else {
			d.Keys("k")
		}
	}
}

// TestModalStackTrapInvariant: with two modals stacked, whatever happens
// (keys, a mouse press on the lower modal, focus.to a node behind the top,
// a posted state function that sets the focus, pops) the keys reach the top
// modal and the focus stays inside it. Run once per modal.clickOutside
// value: ignore keeps the stack on a press behind the top modal, close
// closes the top modal.
func TestModalStackTrapInvariant(t *testing.T) {
	for _, click := range []string{ModalClickOutsideIgnore, ModalClickOutsideClose} {
		for _, pair := range stackPairs {
			t.Run(click+"/"+pair.name, func(t *testing.T) {
				a, d := pair.open(t)
				setAppSetting(a, SetModalClickOutside, click)
				_ = d.Frame()
				checkStack(t, a, pair.want, "on open")
				page := a.State().Pages[a.State().ActivePage].FocusID
				lower := overlayOf(a, a.modals.Get(pair.want[0]))

				probeTop(t, a, d, "j", "keys")
				checkTrapped(t, a, pair.want, "after keys")

				for _, id := range []string{focusableIn(t, a, lower), page} {
					d.Send(core.CommandEvent{Command: core.Command{ID: core.CmdFocusTo, Args: map[string]any{"id": id}, Actor: User}})
					checkTrapped(t, a, pair.want, "after focus.to "+id)
				}
				probeTop(t, a, d, "k", "focus.to")

				a.post(func(s core.State) core.State { return withFocus(s, page) })
				d.Send(core.CommandEvent{Command: core.Command{ID: CmdWake, Actor: User}})
				checkTrapped(t, a, pair.want, "after a posted withFocus")
				probeTop(t, a, d, "j", "a posted withFocus")

				x, y := pointBehindTop(t, a, d, lower)
				d.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				want := pair.want
				if click == ModalClickOutsideClose {
					want = want[:len(want)-1]
				}
				checkTrapped(t, a, want, "after a press on the lower modal")

				for len(want) > 0 {
					for i := 0; i < 6 && slices.Equal(a.modals.IDs(), want); i++ { // esc steps out of a palette form and filter, and the escape guard asks twice
						d.Keys("esc")
					}
					want = want[:len(want)-1]
					checkStack(t, a, want, "after a pop")
					if len(want) > 0 {
						checkTrapped(t, a, want, "after a pop")
					}
				}
			})
		}
	}
}

// modal.open and modal.close go through the modal stack: the opened modal
// is a stack modal that holds the focus, and modal.close closes it.
func TestModalOpenCloseThroughStack(t *testing.T) {
	a, d := demo(t)
	d.Send(core.CommandEvent{Command: core.Command{ID: core.CmdModalOpen, Args: map[string]any{
		"id": "note", "data": map[string]any{"title": "Note", "children": []any{map[string]any{"id": "body", "kind": ui.KindText, "focusable": true, "props": map[string]any{"text": "hello"}}}},
	}, Actor: User}})
	_ = d.Frame()
	checkStack(t, a, []string{"note"}, "after modal.open")
	checkTrapped(t, a, []string{"note"}, "after modal.open")
	if got := a.Focus(); got != "modal.note/body" {
		t.Fatalf("modal.open focus %q, want its content's modal.note/body", got)
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: core.CmdModalClose, Args: map[string]any{"id": "note"}, Actor: User}})
	checkStack(t, a, nil, "after modal.close")
	if len(a.State().Modals) != 0 {
		t.Fatalf("modal.close left frames %v", a.State().Modals)
	}

	// A command a modal emits as it closes sees the page's focus trap, not
	// the closed modal's: focus.to a page node lands.
	d.Send(core.CommandEvent{Command: core.Command{ID: core.CmdPageOpen, Args: map[string]any{"id": "index:" + data.KindTask}, Actor: User}})
	_ = d.Frame()
	var target string
	for _, id := range a.State().Layout.FocusOrder {
		if id != a.Focus() {
			target = id
			break
		}
	}
	if target == "" {
		t.Fatalf("the page has one focusable node (%v); need two", a.State().Layout.FocusOrder)
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: core.CmdModalOpen, Args: map[string]any{"id": "note"}, Actor: User}})
	_ = d.Frame()
	res := a.applyModalResult(a.State(), modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit,
		Emit: []core.Command{{ID: core.CmdFocusTo, Args: map[string]any{"id": target}, Actor: User}}})
	if got := res.State.ActiveFrame().FocusID; got != target {
		t.Fatalf("focus.to emitted on close: focus %q, want %q", got, target)
	}
}

func checkStack(t *testing.T, a *App, want []string, when string) {
	t.Helper()
	if got := a.modals.IDs(); !slices.Equal(got, want) {
		t.Fatalf("%s: stack %v, want %v (status %q)", when, got, want, a.Status())
	}
}

// checkTrapped fails unless the stack is want and the focus, the context
// chain and the mode are the top modal's.
func checkTrapped(t *testing.T, a *App, want []string, when string) {
	t.Helper()
	checkStack(t, a, want, when)
	checkIsolated(t, a, background{}, when)
	top := a.modals.Top()
	if ov := overlayOf(a, top); topOverlayID(a) != ov {
		t.Fatalf("%s: the top modal %q (%s) is not the focus trap (%s)", when, top.ID(), ov, topOverlayID(a))
	}
	if got := a.Engine.Mode(a.State()); got != top.Mode() {
		t.Fatalf("%s: engine mode %q, the top modal's %q", when, got, top.Mode())
	}
}

// probeTop presses key and fails unless the top modal's drawing changed.
func probeTop(t *testing.T, a *App, d *Driver, key, when string) {
	t.Helper()
	before := topRegion(a, d)
	d.Keys(key)
	if after := topRegion(a, d); after == before {
		t.Fatalf("after %s: %s did not reach the top modal %q (mode %q, focus %q)", when, key, a.Modal(), a.Mode(), a.Focus())
	}
}

// topRegion is the top modal's drawing (its view, as JSON: the cursor of
// a list is a prop, not text, so the stripped frame would not show it).
func topRegion(a *App, d *Driver) string {
	_ = d.Frame()
	root := a.View(a.State())
	n := root.Find(overlayOf(a, a.modals.Top()))
	if n == nil {
		return ""
	}
	b, err := json.Marshal(n)
	if err != nil {
		return err.Error()
	}
	return string(b)
}

func overlayOf(a *App, m interface{ ID() string }) string {
	mod := a.modals.Get(m.ID())
	return a.modals.View(mod, a.Shell.W, a.Shell.H).ID
}

func topOverlayID(a *App) string {
	root := a.View(a.State())
	if trap := ui.FocusTrap(&root); trap != nil {
		return trap.ID
	}
	return ""
}

func focusableIn(t *testing.T, a *App, overlay string) string {
	t.Helper()
	root := a.View(a.State())
	ov := root.Find(overlay)
	if ov == nil {
		t.Fatalf("no overlay %q drawn", overlay)
	}
	var walk func(n *ui.ViewNode) string
	walk = func(n *ui.ViewNode) string {
		if n.Focusable && n.ID != "" {
			return n.ID
		}
		for i := range n.Children {
			if id := walk(&n.Children[i]); id != "" {
				return id
			}
		}
		return ""
	}
	id := walk(ov)
	if id == "" {
		t.Fatalf("overlay %q holds nothing focusable", overlay)
	}
	return id
}

// pointBehindTop is a cell of the lower modal's overlay that the press
// test hits behind the focus trap (modal.stackUnder visible draws the
// lower modal a step larger around the top one).
func pointBehindTop(t *testing.T, a *App, d *Driver, lower string) (int, int) {
	t.Helper()
	_ = d.Frame()
	s := a.State()
	r, ok := s.Layout.Rects[lower]
	if !ok {
		t.Fatalf("no rect for the lower overlay %q", lower)
	}
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			if id, _, _ := s.Layout.HitTest(x, y); s.Layout.Trap.Behind(id) {
				return x, y
			}
		}
	}
	t.Fatalf("no cell of %q lies behind the trap %q", lower, s.Layout.Trap.ID)
	return 0, 0
}
