package app

import (
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
)

// walkNodes calls fn for n and every node below it, in drawing order.
func walkNodes(n *ui.ViewNode, fn func(*ui.ViewNode)) {
	fn(n)
	for i := range n.Children {
		walkNodes(&n.Children[i], fn)
	}
}

// topModal is the open modal on top of the stack, or nil.
func (a *App) topModal() modal.Modal {
	if a.modals == nil || a.modals.Top() == nil {
		if a.Shell != nil {
			return a.pageModal(a.State())
		}
		return nil
	}
	return a.modals.Top()
}

// Motion targets: App.motion sends a motion command to whatever owns the
// focused node, found by node ID, never by component type. Each view build
// fills one traits.TargetRegistry: the Navigable models the app keeps (every
// filterable widget, every noun table), then the handlers a page registers
// for the nodes it draws (motionTargetSources, each defined beside the page
// it serves), then the generic node adapter (ui.NodeTargets) for every table,
// tree, picker, form or scroll node drawn without a model. A motion goes to
// the top modal first, then to the targets on ui.TargetPath(root, focus),
// innermost first; what none of them handles falls back to the app's focus
// steps (App.motion).

// motionTarget is a registered handler that may move the focus as well as a
// model: run reports whether it handled the motion and returns the next
// state.
type motionTarget struct {
	a   *App
	run func(s core.State, c core.Command) (core.StepResult, bool)
}

// HandleMotion implements traits.Navigable over the app's current state.
func (t motionTarget) HandleMotion(c core.Command) bool {
	_, ok := t.run(t.a.State(), c)
	return ok
}

// ownedTarget marks a node another handler owns (the open modal's focus):
// it handles nothing itself, and ui.NodeTargets leaves the node alone.
type ownedTarget struct{}

func (ownedTarget) HandleMotion(core.Command) bool { return false }

// horizontal reports whether c is a column move, which lists leave to the
// page's column focus (App.column).
func horizontal(c core.Command) bool {
	return c.ID == "motion.left" || c.ID == "motion.right"
}

// modelTarget registers a widget model: the motion moves it, then after (if
// set) runs. Column moves are left to the page.
func (a *App) modelTarget(nav traits.Navigable, after func(core.State)) motionTarget {
	return motionTarget{a: a, run: func(s core.State, c core.Command) (core.StepResult, bool) {
		if horizontal(c) || !nav.HandleMotion(c) {
			return core.StepResult{}, false
		}
		if after != nil {
			after(s)
		}
		return core.Next(s), true
	}}
}

// stateTarget registers a handler that reads and returns the app state.
func (a *App) stateTarget(run func(s core.State, c core.Command) (core.StepResult, bool)) motionTarget {
	return motionTarget{a: a, run: run}
}

// motionTargetSources register the handlers of the nodes each page draws.
// The first ones are the generic models; later ones override them for the
// nodes they own.
func (a *App) motionTargetSources() []func(s core.State, root ui.ViewNode, reg *traits.TargetRegistry) {
	return []func(s core.State, root ui.ViewNode, reg *traits.TargetRegistry){
		a.registerModelTargets,
		a.registerTreeTargets,
		a.registerShowTargets,
		a.registerPageTargets,
		a.registerModalTargets,
	}
}

// motionRegistry is the registry of the last view build.
func (a *App) motionRegistry() *traits.TargetRegistry {
	if a.nav.motionTargets == nil {
		a.nav.motionTargets = traits.NewTargetRegistry()
	}
	return a.nav.motionTargets
}

// bindMotionTargets fills the registry for root and lets the node adapter
// give every unowned table, tree, picker, form and scroll node its cursor
// and viewport; it returns root with those written in.
func (a *App) bindMotionTargets(s core.State, root ui.ViewNode) ui.ViewNode {
	if a == nil || a.nav == nil {
		return root
	}
	reg := a.motionRegistry()
	reg.Reset()
	for _, src := range a.motionTargetSources() {
		src(s, root, reg)
	}
	if a.nav.nodeTargets == nil {
		a.nav.nodeTargets = ui.NewNodeTargets()
	}
	a.nav.nodeTargets.ScrollOff = a.scrollOff()
	return a.nav.nodeTargets.Bind(root, s.ActiveFrame().FocusID, reg)
}

// registerModelTargets registers every Navigable widget the filter registry
// holds and every noun table, by node ID.
func (a *App) registerModelTargets(s core.State, _ ui.ViewNode, reg *traits.TargetRegistry) {
	a.filterRegistry().Each(func(id string, f traits.Filterable) {
		if nav, ok := f.(traits.Navigable); ok {
			reg.Register(id, a.modelTarget(nav, nil))
		}
	})
	for id, tbl := range a.nav.tables {
		reg.Register(id, a.modelTarget(tbl, a.syncVisualStatus))
	}
}

// registerModalTargets marks the open modal's focus node as the modal's own:
// the modal handles motions first (dispatchMotion), and the node adapter
// does not adapt its focus node.
func (a *App) registerModalTargets(_ core.State, _ ui.ViewNode, reg *traits.TargetRegistry) {
	if a.modals == nil || a.modals.Top() == nil {
		return
	}
	reg.Register(a.modals.Top().FocusID(), ownedTarget{})
}

// dispatchMotion offers c to the top modal, then to the targets on the
// focus path, innermost first. ok is false when nothing handled it.
func (a *App) dispatchMotion(s core.State, c core.Command, root ui.ViewNode) (core.StepResult, bool) {
	if top := a.topModal(); top != nil {
		a.configureModalViewport(s, top.FocusID())
		if res, ok := a.modalHandled(s, c); ok {
			return res, true
		}
	}
	reg := a.motionRegistry()
	a.nav.nodeTargets.Observe(s.Layout)
	for _, id := range ui.TargetPath(root, s.ActiveFrame().FocusID) {
		t := reg.Get(id)
		if t == nil {
			continue
		}
		a.configureTarget(s, id, t)
		if mt, ok := t.(motionTarget); ok {
			if res, handled := mt.run(s, c); handled {
				a.viewMemo.gen++
				return res, true
			}
			continue
		}
		if t.HandleMotion(c) {
			a.viewMemo.gen++
			return core.Next(s), true
		}
	}
	return core.StepResult{}, false
}

// configureTarget gives a node target (ui.NodeTarget) its scroll margin and
// the rows it was drawn in, as configureViewports does for the app's own
// widget models before each view build.
func (a *App) configureTarget(s core.State, id string, t traits.Navigable) {
	if _, model := t.(motionTarget); model {
		return // configureViewports sized it
	}
	vc, ok := t.(traits.ViewportConfigurable)
	if !ok {
		return
	}
	vc.SetScrollOff(a.viewportConfigFor(id))
	if h := targetRows(s, id); h > 0 {
		vc.SetViewportHeight(h)
	}
}

// configureModalViewport gives the top modal's viewport (the modal, or the
// form it holds) the popup margin and the rows its focus node was drawn in.
func (a *App) configureModalViewport(s core.State, focusID string) {
	m := a.topModal()
	var vc traits.ViewportConfigurable
	if fm, ok := m.(formModal); ok && fm.Model() != nil {
		vc = fm.Model()
	} else if v, ok := m.(traits.ViewportConfigurable); ok {
		vc = v
	}
	if vc == nil {
		return
	}
	vc.SetScrollOff(a.viewportConfigFor(focusID))
	if h := targetRows(s, focusID); h > 0 {
		vc.SetViewportHeight(h)
	}
}

// targetRows is the number of rows node id showed in the last frame: the
// span of the items it drew (a list's rows, a form's fields; a pinned line
// such as a form's submit row is not an item), else the height of its
// content rect.
func targetRows(s core.State, id string) int {
	if set, ok := s.Layout.Items[id]; ok && len(set.Items) > 0 {
		return set.Items[len(set.Items)-1].Index - set.Items[0].Index + 1
	}
	if r, ok := s.Layout.InnerRects[id]; ok {
		return r.H
	}
	return s.Layout.Rects[id].H
}

// edgeSpill reports whether c leaves the focused list at its edge for the
// next thing drawn (nav.edgeFocusSpill), read from the focused node's
// viewport facts (atTop, atBottom).
func (a *App) edgeSpill(root ui.ViewNode, focus string, c core.Command) bool {
	if !a.edgeFocusSpillEnabled() {
		return false
	}
	n := root.Find(focus)
	if n == nil {
		return false
	}
	_, spilled := traits.ResolveSpill(n.Facts, traits.SpillConfig{Top: true, Bottom: true}, c)
	return spilled
}
