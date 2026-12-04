package app

import (
	"fmt"
	"io"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/table"
)

// presentationsFileName is the user's file of noun presentation forms. It is
// read when present and never written.
const presentationsFileName = "presentations.json"

// loadPresentations lays the user's presentations.json (JSONC) over the
// embedded defaults and hands the result to the store's snapshots.
func (a *App) loadPresentations(b []byte) {
	reg, err := data.LoadPresentations(config.StripJSONC(b))
	if err != nil {
		a.warn("%s: %v", presentationsFileName, err)
		return
	}
	a.cfg.Presentations = reg
	a.Store.SetPresentations(reg)
}

// presentations is the registry in effect.
func (a *App) presentations() *data.PresentationRegistry {
	if a.cfg != nil && a.cfg.Presentations != nil {
		return a.cfg.Presentations
	}
	return a.Store.Presentations()
}

// declarativePresentations reports whether references draw from their
// declared presentation forms (ui.declarativePresentations).
func (a *App) declarativePresentations() bool {
	return a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetDeclarativePresentations, true)
}

// labelRefCells puts, in every cell of rows whose record value names
// records (data.ValueRefs: a reference, a list of them, a bare id in a
// refKinds field; declared, undeclared or local), the labels of those
// records, all read in one batch (ref_labels.go).
func (a *App) labelRefCells(schema data.Schema, rows []table.Row, items []data.Record) {
	names := a.recordRefLabels(items)
	label := func(r core.Ref) string { return names[r] }
	for i, rec := range items {
		if i >= len(rows) {
			return
		}
		for name, v := range rec.MergedFields() {
			if _, has := rows[i].Cells[name]; !has {
				continue
			}
			spec, _ := schema.Field(name)
			if refs := data.ValueRefs(spec, v); len(refs) > 0 {
				rows[i].Cells[name] = data.JoinLabels(refs, label)
			}
		}
	}
}

// presentationsText writes one row per noun and form.
func presentationsText(w io.Writer, rows []data.NounPresentations) {
	fmt.Fprintln(w, "KIND\tFORM\tICON\tTITLE FIELDS\tTONE FIELD\tBADGES\tMAX")
	for _, r := range rows {
		for _, form := range data.PresentationForms {
			spec := r.Forms[form]
			icon := spec.Icon
			if spec.IconField != "" {
				icon = strings.TrimSpace(icon + " ‹" + spec.IconField + "›")
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%d\n", r.Kind, form, icon, strings.Join(spec.TitleFields, " "),
				spec.ToneField, strings.Join(spec.BadgeFields, " "), spec.MaxLen)
		}
	}
}
