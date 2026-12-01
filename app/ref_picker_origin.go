package app

import (
	"slices"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/picker"
)

// fromHereBadge marks the ref picker's rows that come from where the owner
// was when the first overlay opened.
var fromHereBadge = ui.Badge{Text: "from here", Tone: "accent"}

// fromHereRefs lists, in order, the records of kinds (any kind when empty)
// around the focus the bottom overlay opened over: every subject of the
// context chain (innermost, the focused record, first), then the
// selection, then the focused record's own ref fields (a task's pane, a
// context item's task).
func (a *App) fromHereRefs(kinds []string) []core.Ref {
	// The origin belongs to the overlays open now; with none open it is left
	// over from an earlier one and says nothing about where the owner is.
	if a.modalOrigin == nil || a.modals == nil || a.modals.Empty() || !a.refPickerFromHereEnabled() {
		return nil
	}
	s := *a.modalOrigin
	chain := ui.ContextChain(a.View(s), s.ActiveFrame().FocusID, nil)
	var subjects, selection []core.Ref
	for _, f := range chain {
		if f.Subject != nil {
			subjects = append(subjects, *f.Subject)
		}
		selection = append(selection, f.Subjects...)
	}
	candidates := append(subjects, selection...)
	if len(subjects) > 0 {
		candidates = append(candidates, a.refFieldValues(subjects[0])...)
	}
	return refsOfKinds(candidates, kinds)
}

// refsOfKinds keeps the first of each distinct ref whose kind is in kinds
// (every kind when kinds is empty), in order.
func refsOfKinds(refs []core.Ref, kinds []string) []core.Ref {
	var out []core.Ref
	seen := map[core.Ref]bool{}
	for _, r := range refs {
		if r.Kind == "" || r.ID == "" || seen[r] || (len(kinds) > 0 && !slices.Contains(kinds, r.Kind)) {
			continue
		}
		seen[r] = true
		out = append(out, r)
	}
	return out
}

// refFieldValues returns the records ref's record points at through its
// schema's ref fields, in field order.
func (a *App) refFieldValues(ref core.Ref) []core.Ref {
	rec, ok := a.recordAt(ref)
	if !ok {
		return nil
	}
	fields := rec.MergedFields()
	var out []core.Ref
	for _, f := range a.schema(ref.Kind).Fields {
		if f.Type == core.ParamRef {
			out = append(out, currentPickedRefs(fields[f.Name])...)
		}
	}
	return out
}

// recordAt reads a stored record or an extension's cached one.
func (a *App) recordAt(ref core.Ref) (data.Record, bool) {
	if rec, ok := a.cachedExternal(ref); ok {
		return rec, true
	}
	if a.Store == nil {
		return data.Record{}, false
	}
	rec, err := a.Store.Get(ref)
	if err != nil || rec == nil {
		return data.Record{}, false
	}
	return *rec, true
}

// fromHereRecords is fromHereRefs read as records that sourceQuery keeps.
func (a *App) fromHereRecords(kinds []string, sourceQuery string) []data.Record {
	var recs []data.Record
	for _, r := range a.fromHereRefs(kinds) {
		if rec, ok := a.recordAt(r); ok {
			recs = append(recs, rec)
		}
	}
	return a.filterBySourceQuery(recs, sourceQuery)
}

// refPickerModel lists the "from here" records first, in their order and
// badged, then every other record as the record picker shows them.
func (a *App) refPickerModel(title string, here, all []data.Record) *picker.Model {
	reg, opts := a.Store.Registry(), a.styleOptions()
	items := make([]picker.Item, 0, len(here))
	seen := map[core.Ref]bool{}
	for _, rec := range here {
		one := views.PickerFromRecordsWith(reg, "", []data.Record{rec}, opts).Items
		if len(one) == 0 {
			continue
		}
		it := one[0]
		it.Badges = append([]ui.Badge{fromHereBadge}, it.Badges...)
		items = append(items, it)
		seen[rec.Ref()] = true
	}
	rest := make([]data.Record, 0, len(all))
	for _, rec := range all {
		if !seen[rec.Ref()] {
			rest = append(rest, rec)
		}
	}
	pm := views.PickerFromRecordsWith(reg, title, rest, opts)
	pm.Items = append(items, pm.Items...)
	return pm
}
