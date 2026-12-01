package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

func parsePickedRef(raw any) (core.Ref, bool) {
	if r, ok := data.AsRef(raw); ok {
		return r, r.Kind != "" && r.ID != ""
	}
	s := strings.TrimSpace(data.Text(raw))
	if kind, id, ok := strings.Cut(s, ":"); ok && kind != "" && id != "" {
		return core.Ref{Kind: kind, ID: id}, true
	}
	return core.Ref{}, false
}

func currentPickedRefs(v any) []core.Ref {
	var out []core.Ref
	seen := map[core.Ref]bool{}
	add := func(r core.Ref) {
		if r.Kind == "" || r.ID == "" || seen[r] {
			return
		}
		seen[r] = true
		out = append(out, r)
	}
	addRaw := func(raw any) {
		if r, ok := parsePickedRef(raw); ok {
			add(r)
		}
	}
	switch x := v.(type) {
	case []core.Ref:
		for _, r := range x {
			add(r)
		}
	case []string:
		for _, s := range x {
			addRaw(s)
		}
	case []any:
		for _, item := range x {
			addRaw(item)
		}
	default:
		addRaw(v)
	}
	return out
}

func (a *App) formPickRef(getForm func() *modal.FormModal) func(form.RefRequest) modal.Result {
	return func(req form.RefRequest) modal.Result {
		field := req.Field
		if req.Repeatable {
			var selected []core.Ref
			if fm := getForm(); fm != nil && fm.Model() != nil {
				selected = currentPickedRefs(fm.Model().Values[field])
			}
			return modal.Result{
				Handled: true,
				Push: a.newRefPickerModalWith(req, selected, nil, func(refs []core.Ref) {
					if fm := getForm(); fm != nil {
						vals := make([]string, 0, len(refs))
						for _, r := range refs {
							vals = append(vals, data.RefText(r))
						}
						fm.SetValue(field, vals)
						if fm.Model().ActiveFieldName() != field {
							fm.FocusField(field)
						}
					}
				}),
			}
		}
		return modal.Result{
			Handled: true,
			Push: a.newRefPickerModal(req, func(r core.Ref) {
				if fm := getForm(); fm != nil {
					fm.SetValue(field, r)
					if fm.Model().ActiveFieldName() != field {
						fm.FocusField(field)
					}
				}
			}),
		}
	}
}

func (a *App) newRefPickerModal(req form.RefRequest, onPick func(core.Ref)) *modal.PickerModal {
	return a.newRefPickerModalWith(req, nil, onPick, nil)
}

// queryRefPickerRecords lists every record of kinds (every registered noun
// when empty): stored ones from the store, an extension's from its read
// cache. sourceQuery, when set, keeps the records the expression holds for
// (the BadgeRules expression language over id, kind, fields, facts...).
func (a *App) queryRefPickerRecords(kinds []string, sourceQuery string) ([]string, []data.Record) {
	if len(kinds) == 0 {
		for _, sc := range a.Store.Registry().List() {
			kinds = append(kinds, sc.Kind)
		}
	}
	var recs []data.Record
	for _, kind := range kinds {
		recs = append(recs, a.refPickerKindRecords(kind)...)
	}
	return kinds, a.filterBySourceQuery(recs, sourceQuery)
}

func (a *App) refPickerKindRecords(kind string) []data.Record {
	if ext, ok := a.externalRecords(kind); ok {
		return ext
	}
	res, err := a.Store.Query(data.Query{Kind: kind})
	if err != nil {
		a.fail("read "+kind, err)
	}
	return res.Items
}

// filterBySourceQuery keeps the records q holds for. An expression that does
// not parse filters nothing, so the picker still offers every record.
func (a *App) filterBySourceQuery(recs []data.Record, q string) []data.Record {
	if strings.TrimSpace(q) == "" {
		return recs
	}
	now := a.now()
	out := make([]data.Record, 0, len(recs))
	for _, rec := range recs {
		ok, err := views.EvalExpr(q, views.RecordExprEnv(a.schema(rec.Kind), rec, now))
		if err != nil {
			return recs
		}
		if ok {
			out = append(out, rec)
		}
	}
	return out
}

func markedPickerRefs(pm *picker.Model, fallback *core.Ref) []core.Ref {
	var refs []core.Ref
	seen := map[core.Ref]bool{}
	for _, it := range pm.MarkedItems() {
		if it.Ref != nil && !seen[*it.Ref] {
			seen[*it.Ref] = true
			refs = append(refs, *it.Ref)
		}
	}
	if len(refs) == 0 && fallback != nil {
		refs = append(refs, *fallback)
	}
	return refs
}

func (a *App) refPickerCreateHook(kinds []string, repeatable bool, pm *picker.Model, onPick func(core.Ref), onPickMany func([]core.Ref)) *modal.PickerCreateHook {
	if len(kinds) != 1 {
		return nil
	}
	if _, known := a.Store.Registry().Get(kinds[0]); !known {
		return nil
	}
	if repeatable {
		return a.pickerCreateHook(kinds[0], func(rec data.Record) modal.Result {
			refs := markedPickerRefs(pm, nil)
			createdRef := rec.Ref()
			if !slices.Contains(refs, createdRef) {
				refs = append(refs, createdRef)
			}
			if onPickMany != nil {
				onPickMany(refs)
			}
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
		})
	}
	return a.pickerCreateHook(kinds[0], func(rec data.Record) modal.Result {
		if onPick != nil {
			onPick(rec.Ref())
		}
		return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
	})
}

func (a *App) newRefPickerModalWith(req form.RefRequest, selected []core.Ref, onPick func(core.Ref), onPickMany func([]core.Ref)) *modal.PickerModal {
	kinds, recs := a.queryRefPickerRecords(req.RefKinds, req.SourceQuery)
	pm := a.refPickerModel("Pick "+views.Label(req.Field), a.fromHereRecords(req.RefKinds, req.SourceQuery), recs)
	if req.Repeatable {
		pm.MultiSelect = true
		pm.Marked = make(map[string]bool, len(selected))
		for _, r := range selected {
			pm.Marked[data.RefText(r)] = true
		}
		pm.Placeholder = "filter or create · space/ctrl+space marks · enter confirms"
	}
	opts := modal.PickerOptions{
		ID:            "ref",
		PageSize:      10,
		StartInFilter: req.Repeatable,
		Create:        a.refPickerCreateHook(kinds, req.Repeatable, pm, onPick, onPickMany),
		OnConfirm: func(picked picker.Item) modal.Result {
			if req.Repeatable {
				if onPickMany != nil {
					onPickMany(markedPickerRefs(pm, picked.Ref))
				}
				return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
			}
			if picked.Ref != nil && onPick != nil {
				onPick(*picked.Ref)
			}
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
		},
	}
	return a.newPickerModal(pm, opts)
}
