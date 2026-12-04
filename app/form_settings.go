package app

import (
	settingsdefaults "ofam.dev/matomeru/defaults/settings"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/modal"
)

// Form settings: every form modal takes wrap (ui.wrapInputs), show-all-fields
// (edit.reactiveFields) and its scroll margin (viewportConfigFor) from the
// settings and, when the settings catalog's form view names its modal
// (defaults/settings/catalog/form.json "view"), its layout, short labels and
// filter. They are applied when a form modal is pushed and again, for every
// form modal on the stack, whenever the settings change (applySettings).

// settingsModalID is the ID of the Settings form modal.
const settingsModalID = "settings"

// formModal is any modal that holds a form (modal.FormModal and the app's
// wrappers around it).
type formModal interface {
	modal.Modal
	Model() *form.Model
}

// formViewFor returns the catalog's form view when it names modal id.
func formViewFor(id string) (settingsdefaults.FormView, bool) {
	v := settingsdefaults.MustLoad().View()
	return v, id != "" && v.Modal == id
}

// settingString is a string setting's value ("" without settings).
func (a *App) settingString(name string) string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return ""
	}
	return a.cfg.Settings.String(name, "")
}

// viewportConfigFor is the one place that answers which scroll margin
// component id gets: a component of an open modal (the modal, the node it
// focuses or the filterable it registers) gets the popup margin
// (ui.modalScrolloff, else ui.scrolloff), every other component ui.scrolloff.
// A per-component override extends it here.
func (a *App) viewportConfigFor(id string) int {
	if a.ownedByModal(id) {
		return a.modalScrollOff()
	}
	return a.scrollOff()
}

// applyFormSettings applies the settings to form fm of modal id.
func (a *App) applyFormSettings(id string, fm *form.Model) {
	if fm == nil {
		return
	}
	fm.Wrap = a.wrapInputs()
	fm.ShowAllFields = !a.settingBoolOr(SetFormReactiveFields, true)
	a.applyFormRefLabels(fm)
	fm.SetScrollOff(a.viewportConfigFor(id))
	v, ok := formViewFor(id)
	a.applyFormFilter(fm, formFilterFor(v, ok))
	if !ok {
		return
	}
	if v.Layout != "" {
		layout := v.Layouts[a.settingString(v.Layout)]
		fm.GroupBy, fm.SectionWidth = layout.GroupBy, layout.SectionWidth
		if fm.SectionWidth > 0 && fm.Sections == nil {
			fm.Sections = formSections()
		}
	}
	if v.ShortLabels != "" {
		fm.GroupShortLabels = a.settingBoolOr(v.ShortLabels, false)
	}
}

// formSections are the settings' sections (catalog/sections.json) as the
// form's sections: each with the form's settings that belong to it.
func formSections() []form.Section {
	c := settingsdefaults.MustLoad()
	fields := c.SectionFields()
	sections := c.Sections()
	out := make([]form.Section, 0, len(sections))
	for _, s := range sections {
		out = append(out, form.Section{ID: s.ID, Title: s.Title, Fields: fields[s.ID]})
	}
	return out
}

// formFilterFor is the filter a form modal declares: its form view's filter
// when the catalog's view names the modal (ok), else the filter every form
// declares (catalog/form.json "filter"). One rule for every form modal.
func formFilterFor(v settingsdefaults.FormView, ok bool) *settingsdefaults.FormFilter {
	if ok && v.Filter != nil {
		return v.Filter
	}
	return settingsdefaults.MustLoad().FormFilter()
}

// applyFormFilter declares filter f on form fm while form.filter is on, so
// the form carries the filter trait and its modal registers the form as
// its Filterable (modal.FormModal.Filterable); off, or without a filter, the
// form declares none and drops a query it still holds.
func (a *App) applyFormFilter(fm *form.Model, f *settingsdefaults.FormFilter) {
	fm.FilterSpec = nil
	if f != nil && a.settingBoolOr(SetFormFilter, true) {
		fm.FilterSpec = &ui.FilterSpec{Prefix: f.Prefix, Fields: f.Fields}
	}
	if fm.FilterSpec == nil && fm.IsFiltered() {
		fm.Filter("", "")
	}
}

// formOpened applies the settings to form modal m as it is pushed, starts
// its filter in the app's match mode and moves the cursor off a group header
// to the first field below it.
func (a *App) formOpened(m modal.Modal) {
	fm, ok := m.(formModal)
	if !ok || fm.Model() == nil {
		return
	}
	model := fm.Model()
	a.applyFormSettings(fm.ID(), model)
	if model.FilterSpec != nil {
		model.Filter("", a.matchMode())
	}
	focusFirstField(model)
}

// focusFirstField moves fm's cursor down from a group header to the first
// field row; on a field, the Submit row or an empty form it does nothing.
func focusFirstField(fm *form.Model) {
	for fm.ActiveFieldName() == "" && !fm.OnSubmitRow() {
		before := fm.ActiveIdx
		fm.Down()
		if fm.ActiveIdx == before {
			return
		}
	}
}

// formOpenOnFilter reports whether form modal id starts its filter on open
// (the form view's filterOnOpen setting, while the form declares a filter).
func (a *App) formOpenOnFilter(id string, fm *form.Model) bool {
	v, ok := formViewFor(id)
	return ok && fm != nil && fm.FilterSpec != nil && v.FilterOnOpen != "" && a.settingBoolOr(v.FilterOnOpen, false)
}

// applyOpenFormSettings re-applies the settings to every form modal on the
// stack.
func (a *App) applyOpenFormSettings() {
	if a == nil || a.modals == nil {
		return
	}
	for _, id := range a.modals.IDs() {
		if fm, ok := a.modals.Get(id).(formModal); ok {
			a.applyFormSettings(id, fm.Model())
		}
	}
}
