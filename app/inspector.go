package app

import (
	"cmp"
	"strconv"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// The inspector is the record page (record_page_modal.go) opened by
// record.inspect on one entry of the subject chain at the focus
// (inspector_subjects.go), docked by inspect.placement and anchored to the
// inspected element, with the chain drawn as a strip of tabs above the page
// (inspect.subjectStrip). ( and ) step along the chain
// (inspect.subject.step). Every property and relation edits in place
// through the one write path; a screen element (node) writes override rules
// into the active tweak, which the next frame applies (tweak_apply.go).
const (
	CmdRecordInspect      = "record.inspect"
	CmdInspectSubjectStep = "inspect.subject.step"

	// SetInspectSubject picks the chain entry record.inspect opens on:
	// record (the nearest record) or node (the screen element).
	SetInspectSubject = "inspect.subject"
	// SetInspectSubjectStrip draws the chain as a strip of tabs.
	SetInspectSubjectStrip = "inspect.subjectStrip"
	// SetInspectPlacement is where the inspector opens (a layout
	// placement: opposite, center, left, right, top, bottom).
	SetInspectPlacement = "inspect.placement"
	// SetInspectWidthPct is the docked inspector's share of the screen.
	SetInspectWidthPct = "inspect.widthPct"

	inspectStripID       = "inspect.subjects"
	defaultInspectWidth  = 40
	minInspectWidthPct   = 10
	inspectSubjectPrefix = "inspect.subject."
)

// inspector is the open inspector's subject chain and where it stands, and
// the tweak layer the view applies (tweak_apply.go).
type inspector struct {
	chain     []subjectEntry
	pos       int
	anchor    string
	placement string
	open      bool // the record page modal was opened by record.inspect
	tweaks    tweakLayer
}

func (a *App) registerInspector() {
	a.handle(CmdRecordInspect, a.recordInspect)
	a.handle(CmdInspectSubjectStep, a.inspectSubjectStep)
}

// recordInspect works out the subject chain at the focus (or at the node
// the target arg names, or for the record the ref arg names) and opens the
// inspector on the entry inspect.subject (or the subject arg) picks.
func (a *App) recordInspect(s core.State, c core.Command) core.StepResult {
	target := strings.TrimSpace(c.Arg("target"))
	var lead []subjectEntry
	if ref, ok := argRef(c.Args["ref"]); ok {
		lead = []subjectEntry{{Ref: ref, Role: subjectRoleRecord}}
		if ref.Kind == kindNode {
			lead[0].Role = subjectRoleNode
			target = a.nodeTarget(ref.ID)
		}
		c.Target = nil
	}
	chain := uniqueSubjects(append(lead, a.subjectChain(s, c, target)...))
	if len(chain) == 0 {
		a.say("nothing here to inspect")
		return core.Next(s)
	}
	start := 0
	if len(lead) == 0 {
		start = subjectStart(chain, cmp.Or(c.Arg("subject"), a.settingString(SetInspectSubject)))
	}
	anchor := target
	if anchor == "" {
		anchor = s.ActiveFrame().FocusID
	}
	if strings.HasPrefix(anchor, recordPagePrefix) {
		anchor = a.insp.anchor // inspecting inside the inspector keeps it where it is
	}
	a.insp.chain, a.insp.pos, a.insp.anchor = chain, start, anchor
	a.insp.placement = cmp.Or(c.Arg("placement"), a.settingString(SetInspectPlacement), layout.PlacementOpposite)
	a.say("inspect %s", a.subjectChainText())
	return core.Next(a.openInspector(s))
}

// argRef reads a ref argument: a ref, its {kind, id} form or "kind:id".
func argRef(v any) (core.Ref, bool) {
	if ref, ok := data.AsRef(v); ok {
		return ref, true
	}
	if text, ok := v.(string); ok && strings.TrimSpace(text) != "" {
		if refs, err := data.ParseRefs(text); err == nil && len(refs) == 1 && refs[0].ID != "" {
			return refs[0], true
		}
	}
	return core.Ref{}, false
}

// nodeTarget is the drawn node ID of a node record's ID: the node an item
// ("<node>#<index>") is in, the drawn ID of a node with none ("@0.2").
func (a *App) nodeTarget(id string) string {
	id, _, _ = strings.Cut(id, "#")
	for _, d := range a.drawnNodes() {
		if d.id == id && d.n.ID != "" {
			return d.n.ID
		}
	}
	return id
}

// inspectSubjectStep moves the open inspector by along its chain, wrapping.
func (a *App) inspectSubjectStep(s core.State, c core.Command) core.StepResult {
	if !a.inspectorOpen(s) {
		a.say("no inspector is open · record.inspect opens one")
		return core.Next(s)
	}
	by := 1
	if v, ok := c.Args["by"]; ok && v != nil {
		by = intArg(v)
	}
	n := len(a.insp.chain)
	a.insp.pos = ((a.insp.pos+by)%n + n) % n
	s = a.openInspector(s)
	a.say("inspect %s", a.subjectChainText())
	return core.Next(s)
}

// inspectorOpen reports whether the top modal is the record page that
// record.inspect opened.
func (a *App) inspectorOpen(s core.State) bool {
	n := len(s.Modals)
	return a.insp.open && len(a.insp.chain) > 0 && n > 0 && s.Modals[n-1].ID == recordPageModalID
}

// openInspector opens (or re-targets) the record page on the chain's
// current entry, placed by the inspector's placement.
func (a *App) openInspector(s core.State) core.State {
	cur := a.insp.chain[a.insp.pos]
	return a.openRecordPageWith(s, cur.Ref, "", a.inspectorLayout())
}

// inspectorLayout places the inspector: docked placements take
// inspect.widthPct of the screen on their axis (opposite docks a side),
// center keeps the record page's size.
func (a *App) inspectorLayout() recordPageLayout {
	lay := recordPageLayout{Placement: a.insp.placement, AnchorID: a.insp.anchor, inspector: true}
	pct := min(max(a.settingIntOr(SetInspectWidthPct, defaultInspectWidth), minInspectWidthPct), 100)
	switch lay.Placement {
	case layout.PlacementLeft, layout.PlacementRight, layout.PlacementOpposite:
		lay.WidthPct = pct
	case layout.PlacementTop, layout.PlacementBottom:
		lay.HeightPct = pct
	}
	if a.settingBoolOr(SetInspectSubjectStrip, true) {
		chain, pos := a.insp.chain, a.insp.pos
		crumbs := make([]ui.Crumb, len(chain))
		for i, e := range chain {
			crumbs[i] = a.subjectCrumb(e)
		}
		lay.Wrap = func(page ui.ViewNode) ui.ViewNode { return subjectStrip(crumbs, pos, page) }
	}
	return lay
}

// subjectStrip draws the chain as a tab strip (the tabs kind: the current
// subject is the active tab, the page its content).
func subjectStrip(crumbs []ui.Crumb, pos int, page ui.ViewNode) ui.ViewNode {
	strip := ui.ViewNode{ID: inspectStripID, Kind: ui.KindTabs, Props: map[string]any{"active": pos}, Box: layout.Constraints{Flex: 1}}
	for i, c := range crumbs {
		tab := ui.ViewNode{ID: inspectSubjectPrefix + strconv.Itoa(i), Kind: ui.KindVStack, Title: c.Text()}
		if i == pos {
			tab.Children = []ui.ViewNode{page}
		}
		strip.Children = append(strip.Children, tab)
	}
	return strip
}

// subjectChainText is the chain as the status line shows it, the current
// subject in brackets.
func (a *App) subjectChainText() string {
	parts := make([]string, len(a.insp.chain))
	for i, e := range a.insp.chain {
		parts[i] = data.RefText(e.Ref)
		if i == a.insp.pos {
			parts[i] = "[" + parts[i] + "]"
		}
	}
	return strings.Join(parts, " › ")
}
