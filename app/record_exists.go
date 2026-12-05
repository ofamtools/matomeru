package app

import (
	"errors"
	"maps"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/modal"
)

// A create that names an ID a record already has (a noun record whose kind
// is taken: the schema's idFields) writes nothing; data.Store.Create answers
// data.ExistsError with that record's ref. The new-record form keeps what
// was typed, marks the ID's field, and a second submit with the same values
// opens the record that exists. A verb with no form (schema.noun.add) opens
// it at once.

// CmdRecordOpen opens a record's Show page (its subject, or the target).
const CmdRecordOpen = "record.open"

// existingRef is the record an ExistsError names.
func existingRef(err error) (core.Ref, bool) {
	var exists data.ExistsError
	if errors.As(err, &exists) {
		return exists.Ref, true
	}
	return core.Ref{}, false
}

// existsText names the record that exists by its label, with its ref.
func (a *App) existsText(ref core.Ref) string {
	if label := a.refLabel(ref); label != "" && label != ref.ID {
		return label + " (" + data.RefText(ref) + ")"
	}
	return data.RefText(ref)
}

// openExisting opens the record err names and says nothing was written.
func (a *App) openExisting(s core.State, err error) core.StepResult {
	ref, _ := existingRef(err)
	s = a.show(s, ref)
	a.say("%s exists already: nothing was written; opened it", a.existsText(ref))
	return core.Next(s)
}

// noteExisting marks the new-record form when its create named a record
// that exists: the ID field's error names it, and the values are kept so
// submitting them again opens it (existingSubmit).
func (a *App) noteExisting(rf *recordFormModal, values map[string]any, err error) bool {
	ref, ok := existingRef(err)
	if !ok || rf == nil {
		return false
	}
	rf.existing, rf.existingValues = &ref, maps.Clone(values)
	field := ""
	if ids := a.schema(rf.kind).IDFields; len(ids) > 0 {
		field = ids[0]
	}
	if fm := rf.Model(); fm != nil && field != "" {
		if fm.Errors == nil {
			fm.Errors = map[string]string{}
		}
		fm.Errors[field] = a.existsText(ref) + " exists already"
	}
	a.say("%s exists already: nothing was written · submit again to open it, or change %s", a.existsText(ref), field)
	return true
}

// recordFormSubmit is the record form's submit: the record a previous
// submit named when the values are the same (existingSubmit), else the
// create or save (submitForm), which closes the form when it wrote.
func (a *App) recordFormSubmit(rf *recordFormModal) func(map[string]any) modal.Result {
	return func(values map[string]any) modal.Result {
		if res, open := a.existingSubmit(rf, values); open {
			return res
		}
		if a.submitForm(rf, values) {
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
		}
		return modal.Result{Handled: true}
	}
}

// existingSubmit is the submit that opens the record a previous submit of
// the same values named, closing the form.
func (a *App) existingSubmit(rf *recordFormModal, values map[string]any) (modal.Result, bool) {
	if rf == nil || rf.existing == nil || !data.FormValuesEqual(values, rf.existingValues) {
		return modal.Result{}, false
	}
	target := *rf.existing
	return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit,
		Emit: []core.Command{{ID: CmdRecordOpen, Target: &target, Source: "form", Actor: User}}}, true
}
