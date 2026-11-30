package app

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
)

// Guards for keys on Work outline rows. A grouped outline holds rows that
// are not work items: group headers, "also here" aliases and Extras rows.
const (
	// whenWorkItemRow guards keys that move or reshape a row. Only a real
	// item has a place in the tree, so headers, aliases and Extras are out.
	whenWorkItemRow = "!facts.workGroup && !facts.workExtra"
	// whenWorkRecordRow guards keys that act on the row's work item. An
	// alias stands for its item, so it stays in; a header names no record,
	// and an Extras row is a lane or a source, not the item.
	whenWorkRecordRow = "!facts.workHeader && !facts.workExtra"
	// whenWorkNav is the Project Portal nav with the Work entry focused.
	whenWorkNav = `facts.section == "work"`
)

// workItemBindings gives the Work verbs that had no key one, on a task row
// in normal mode and in outline mode, and binds the legend. They carry no
// footer hint: a task row's footer is already full, and help (?), the legend
// and the Work tab strip name them.
func workItemBindings() []core.Binding {
	var out []core.Binding
	for _, at := range []struct{ mode, scope string }{{ModeNormal, data.KindTask}, {ModeOutline, ""}} {
		out = append(out,
			hidden(when(bind(at.mode, at.scope, "g u", CmdWorkReadinessCycle, "cycle readiness"), whenWorkRecordRow)),
			hidden(when(bind(at.mode, at.scope, "g x", CmdWorkMarkReviewed, "mark reviewed"), whenWorkRecordRow)),
			hidden(when(bind(at.mode, at.scope, "alt+i", CmdWorkIdeaMark, "mark as idea"), whenWorkRecordRow)),
			hidden(when(bind(at.mode, at.scope, "alt+p", CmdWorkIdeaPromote, "promote idea"), whenWorkRecordRow)),
		)
	}
	// The legend is global, so it stays out of every footer; the Work tab
	// strip names its key.
	return append(out,
		hidden(bind(ModeNormal, "", "g ?", CmdWorkLegend, "work legend")),
		bind(ModeOutline, "", "g ?", CmdWorkLegend, "work legend"),
	)
}

// workViewBindings reaches every Work view by key from the section's content
// and from the Work entry of the nav: alt+v / alt+V cycle, alt+1..alt+5 jump.
func workViewBindings() []core.Binding {
	var out []core.Binding
	for _, at := range []struct{ scope, when string }{
		{views.ScopeProjectContent, whenWorkSection},
		{views.ScopeProjectNav, whenWorkNav},
	} {
		out = append(out,
			when(with(bind(ModeNormal, at.scope, "alt+v", CmdWorkViewCycle, "work view"), map[string]any{"dir": "next"}), at.when),
			when(with(bind(ModeNormal, at.scope, "alt+V", CmdWorkViewCycle, "previous work view"), map[string]any{"dir": "prev"}), at.when),
		)
		for i, v := range workViewSpecs {
			key := "alt+" + string(rune('1'+i))
			out = append(out, when(with(bind(ModeNormal, at.scope, key, CmdWorkViewSet, "work: "+v.ID), map[string]any{"view": v.ID}), at.when))
		}
	}
	return out
}
