package views

import (
	"maps"
	"strings"

	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

const (
	WorkSectionID     = "project.work"
	WorkSectionTabsID = "project.work.tabs"
)

// WorkViewTab is one view of the unified Work section. Extra marks a view
// that is reachable but not part of the cycle; it is drawn only while active.
type WorkViewTab struct {
	ID, Label string
	Extra     bool
}

// WorkSectionSpec is everything the unified Work section draws: its views,
// the active one, the grouping of the outline (empty when the active view
// has none) and the body of the active view, already rendered.
type WorkSectionSpec struct {
	Tabs          []WorkViewTab
	ActiveView    string
	Grouping      string
	GroupingLabel string
	Grouped       bool
	Hint          string
	NeedsMeStrip  *ui.ViewNode
	Body          ui.ViewNode
}

// WorkSectionView stacks the optional attention strip and one-line tabs
// over the active view's body.
// It keeps the body's own facts and adds the Work facts bindings guard on.
func WorkSectionView(spec WorkSectionSpec) ui.ViewNode {
	facts := maps.Clone(spec.Body.Facts)
	if facts == nil {
		facts = map[string]any{}
	}
	facts["workSection"] = true
	facts["workView"] = spec.ActiveView
	facts["workGrouping"] = spec.Grouping
	facts["workGrouped"] = spec.Grouped
	facts["workGroupable"] = spec.GroupingLabel != ""

	body := spec.Body
	if body.Box == (layout.Constraints{}) {
		body.Box = layout.Constraints{Flex: 1}
	}
	children := []ui.ViewNode{workTabStrip(spec), body}
	if spec.NeedsMeStrip != nil {
		children = append([]ui.ViewNode{*spec.NeedsMeStrip}, children...)
	}
	return ui.ViewNode{
		ID:       WorkSectionID,
		Kind:     ui.KindVStack,
		Scope:    ScopeProjectContent,
		Box:      layout.Constraints{Flex: 1},
		Facts:    facts,
		Children: children,
	}
}

// workTabStrip draws the views as "[Active]  Other  Other", then the
// grouping and the key hint, each in its own tone.
func workTabStrip(spec WorkSectionSpec) ui.ViewNode {
	var b strings.Builder
	var spans []ui.ToneSpan
	add := func(s, tone string) {
		from := len([]rune(b.String()))
		b.WriteString(s)
		spans = append(spans, ui.ToneSpan{From: from, To: from + len([]rune(s)), Tone: tone})
	}
	add(" ", "muted")
	for _, tab := range spec.Tabs {
		active := tab.ID == spec.ActiveView
		switch {
		case active:
			add("["+tab.Label+"]", "accent")
		case tab.Extra:
			continue
		default:
			add(" "+tab.Label+" ", "muted")
		}
		add(" ", "muted")
	}
	if spec.GroupingLabel != "" {
		add("· group: ", "muted")
		add(spec.GroupingLabel, "info")
		add(" ", "muted")
	}
	if spec.Hint != "" {
		add("· "+spec.Hint, "muted")
	}
	return ui.ViewNode{
		ID:   WorkSectionTabsID,
		Kind: ui.KindText,
		Box:  layout.Constraints{FixedH: 1},
		Props: map[string]any{
			"text":  b.String(),
			"spans": spans,
		},
		Facts: map[string]any{"workView": spec.ActiveView, "workGrouping": spec.Grouping},
	}
}
