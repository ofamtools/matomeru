package app

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// storeRefResolver supplies ochazuke's ref picker (modal.NewRefPicker)
// from the app's store: the nouns as kinds, their records as items. It
// holds no state of its own; every call reads the store (and an
// extension's read cache) through the app.
type storeRefResolver struct{ a *App }

var (
	_ modal.RefResolver = storeRefResolver{}
	_ modal.RefTitler   = storeRefResolver{}
)

// refResolver returns the app's ref picker data source.
func (a *App) refResolver() storeRefResolver { return storeRefResolver{a: a} }

// RefKindChoices returns allowed, or every registered noun when allowed is
// empty, each with its title and record count.
func (r storeRefResolver) RefKindChoices(allowed []string) []modal.RefKindChoice {
	kinds := allowed
	if len(kinds) == 0 {
		for _, sc := range r.a.Store.Registry().List() {
			kinds = append(kinds, sc.Kind)
		}
	}
	out := make([]modal.RefKindChoice, 0, len(kinds))
	for _, kind := range kinds {
		sc := r.a.schema(kind)
		out = append(out, modal.RefKindChoice{
			Kind:     kind,
			Title:    nonEmptyTitle(sc.Title, kind),
			Subtitle: kind,
			Count:    len(r.a.refPickerKindRecords(kind)),
		})
	}
	return out
}

// RefItems returns the records of kind as picker items: the record's title
// and its ref.
func (r storeRefResolver) RefItems(kind string) []picker.Item {
	sc := r.a.schema(kind)
	recs := r.a.refPickerKindRecords(kind)
	out := make([]picker.Item, 0, len(recs))
	for _, rec := range recs {
		ref := rec.Ref()
		title := r.a.recordLabel(sc, rec)
		out = append(out, picker.Item{
			ID:       rec.ID,
			Title:    title,
			Subtitle: data.RefText(ref),
			Ref:      &ref,
			Badges:   views.StatusBadges(sc, rec),
			Keywords: []string{rec.ID, data.RefText(ref), title},
			Fields:   views.RecordValues(sc, rec),
		})
	}
	r.a.flagPickerItems(out)
	return out
}

// RefTitle returns the label of the record ref names, for its chip.
func (r storeRefResolver) RefTitle(ref core.Ref) string {
	return r.a.refLabel(ref)
}
