package app

import (
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

// indexView is the Index page of a noun around table tableID, with the
// header "ui.nounIndexRichHeader" asks for.
func (a *App) indexView(schema data.Schema, tbl *table.Model, id, tableID string) ui.ViewNode {
	return views.IndexViewWith(schema, tbl, id, a.indexOptions(schema, tbl, tableID))
}

func (a *App) indexOptions(schema data.Schema, tbl *table.Model, tableID string) views.IndexOptions {
	if !a.cfg.Settings.Bool(SetNounIndexRichHeader, true) {
		return views.IndexOptions{}
	}
	opts := views.IndexOptions{
		RichHeader:    true,
		QuerySummary:  a.zeroFieldSpecs[tableID].FilterSummary(),
		Preset:        a.nav.activePreset[tableID],
		CustomColumns: a.customColumns(schema.Kind) != nil,
		Hierarchical:  tableID == workTable && schema.EffectiveHierarchy() != nil,
	}
	if opts.CustomColumns {
		opts.TotalColumns = len(a.tableKeys(tableID, tbl))
	}
	return opts
}

// nounKind resolves what the user typed to a registered noun kind: the kind
// itself, or its singular or plural title in any case.
func (a *App) nounKind(name string) (string, bool) {
	if a.Store == nil {
		return "", false
	}
	schemas := a.Store.Registry().List()
	for _, schema := range schemas {
		if schema.Kind == name {
			return schema.Kind, true
		}
	}
	for _, schema := range schemas {
		if strings.EqualFold(schema.Kind, name) || strings.EqualFold(schema.Title, name) || strings.EqualFold(schema.Plural, name) {
			return schema.Kind, true
		}
	}
	return "", false
}

// nounIndexOpen opens the index of the named noun in Work, in the given
// layout when the noun has a hierarchy. It is nouns.pick with a "kind".
func (a *App) nounIndexOpen(s core.State, name, view string) core.StepResult {
	kind, ok := a.nounKind(name)
	if !ok {
		a.say("no noun %q · g n lists every noun", name)
		return core.Next(s)
	}
	hierarchical := a.schema(kind).EffectiveHierarchy() != nil
	if (view == WorkTasksLayoutTable || view == WorkTasksLayoutTree) && hierarchical && a.trees != nil {
		a.trees.layoutOverride[kind] = view
	}
	s = a.browse(s, kind)
	if view == WorkTasksLayoutTree && !hierarchical {
		a.say("%s has no hierarchy to display as a tree: showing its table", kind)
	}
	return core.Next(s)
}
