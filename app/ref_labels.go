package app

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/form"
)

// The one way a reference becomes text: the chip form of the record it
// points at (data/presentations: the noun's title fields, its empty-title
// rule, its missing rule), read in one batch per surface. Index cells, tree
// meta, form fields and the ref picker's chips all name refs through it, so a
// ref reads the same everywhere and never as a bare id. The id stays
// inspectable: forms draw it muted after the label (form.refIds), the Show
// page lists the record's own id property, yank copies "kind:id", and the
// picker filter matches it.

// refLabels names every ref of refs in one batch: each target's chip label,
// or, with ui.declarativePresentations off, its title through the store one
// by one.
func (a *App) refLabels(refs []core.Ref) map[core.Ref]string {
	names := make(map[core.Ref]string, len(refs))
	if len(refs) == 0 || a.Store == nil {
		return names
	}
	if !a.declarativePresentations() {
		for _, ref := range refs {
			if _, seen := names[ref]; !seen {
				names[ref] = a.title(ref)
			}
		}
		return names
	}
	resolved := a.Store.ResolveRefsFor(refs)
	resolved.Presentations = a.presentations()
	for _, ref := range refs {
		if _, seen := names[ref]; !seen {
			names[ref] = resolved.Presentation(ref, data.FormChip).Label
		}
	}
	return names
}

// refLabel names one ref (refLabels of one).
func (a *App) refLabel(ref core.Ref) string {
	if ref.Kind == "" || ref.ID == "" {
		return ""
	}
	return a.refLabels([]core.Ref{ref})[ref]
}

// refLabelCache is refLabel remembered until the store changes: a form
// redraws on every key, and its few refs are read once per store revision.
func (a *App) refLabelCache() func(core.Ref) string {
	var rev int64 = -1
	seen := map[core.Ref]string{}
	return func(ref core.Ref) string {
		if now := a.storeRev(); now != rev {
			rev, seen = now, map[core.Ref]string{}
		}
		label, ok := seen[ref]
		if !ok {
			label = a.refLabel(ref)
			seen[ref] = label
		}
		return label
	}
}

// applyFormRefLabels lets form fm name the records its ref fields point at
// and keep their ids after the labels while form.refIds is on.
func (a *App) applyFormRefLabels(fm *form.Model) {
	if a == nil || a.Store == nil {
		return
	}
	fm.RefLabel = a.refLabelCache()
	fm.RefIDs = a.settingBoolOr(SetFormRefIDs, true)
}

// chipLabel is how a ref to rec reads when rec is already loaded: its chip
// label, or its title with ui.declarativePresentations off.
func (a *App) chipLabel(schema data.Schema, rec data.Record) string {
	if !a.declarativePresentations() {
		return views.Title(schema, rec)
	}
	return a.presentations().Resolve(rec, schema, data.FormChip).Label
}

// recordLabel names rec in a row: its title, or, when it has none, its
// noun's empty-title label (chipLabel) in place of a bare id.
func (a *App) recordLabel(schema data.Schema, rec data.Record) string {
	if t := views.Title(schema, rec); t != rec.ID || !a.declarativePresentations() {
		return t
	}
	return a.chipLabel(schema, rec)
}

// treeRefLabeler names the refs the records of nodes hold, all read in one
// batch; a ref outside the batch is read on its first use and kept.
func (a *App) treeRefLabeler(nodes []data.TreeNode) func(core.Ref) string {
	var recs []data.Record
	var walk func([]data.TreeNode)
	walk = func(ns []data.TreeNode) {
		for _, n := range ns {
			recs = append(recs, n.Record)
			walk(n.Children)
		}
	}
	walk(nodes)
	names := a.recordRefLabels(recs)
	return func(ref core.Ref) string {
		label, ok := names[ref]
		if !ok {
			label = a.refLabel(ref)
			names[ref] = label
		}
		return label
	}
}

// recordRefLabels names every record the records' fields name (declared,
// undeclared or local; data.RecordRefs), in one batch.
func (a *App) recordRefLabels(items []data.Record) map[core.Ref]string {
	var refs []core.Ref
	schemas := map[string]data.Schema{}
	for _, rec := range items {
		sc, ok := schemas[rec.Kind]
		if !ok {
			sc = a.schema(rec.Kind)
			schemas[rec.Kind] = sc
		}
		refs = append(refs, data.RecordRefs(sc, rec)...)
	}
	return a.refLabels(refs)
}
