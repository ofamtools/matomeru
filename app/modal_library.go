package app

import (
	"fmt"
	"slices"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// libraryBindingSources are the ochazuke packages that ship their own
// default binding rows; a manifest step {"library": [...]} names them.
var libraryBindingSources = map[string]func() []core.Binding{
	"form":  form.BindingRows,
	"modal": modal.BindingRows,
}

// libraryBindingRows returns the default rows of the named ochazuke
// packages, in the order named.
func libraryBindingRows(names []string) ([]core.Binding, error) {
	var out []core.Binding
	for _, name := range names {
		rows, ok := libraryBindingSources[name]
		if !ok {
			return nil, fmt.Errorf("unknown library %q", name)
		}
		out = append(out, rows()...)
	}
	return out, nil
}

// traitBindingRows returns the ochazuke default rows of the named traits,
// scoped to trait.<name>; a row that names no mode is installed in
// defaultMode.
func traitBindingRows(names []string, defaultMode string) ([]core.Binding, error) {
	all := traits.TraitBindingRows()
	var out []core.Binding
	for _, name := range names {
		rows, ok := all[name]
		if !ok {
			return nil, fmt.Errorf("unknown trait %q", name)
		}
		for _, b := range rows {
			b.Scope = traits.TraitScope(name)
			if b.Mode == "" {
				b.Mode = defaultMode
			}
			b.Keys = slices.Clone(b.Keys)
			out = append(out, b)
		}
	}
	return out, nil
}

// libraryCommandSpecs are the commands ochazuke's modal widgets handle that
// the app registers: the nested picker's drill/back and the ref picker's
// remove/clear (modal.CommandSpecs).
func libraryCommandSpecs() []core.CommandSpec {
	return modal.CommandSpecs()
}

// commandAliases maps a kept verb to the verb it now runs (Keep actions:
// the old name stays for one release; see CHANGELOG).
var commandAliases = map[string]string{
	CmdProjectSectionPickDrill: picker.CmdDrill,
	CmdProjectSectionPickBack:  picker.CmdBack,
}

// registerLibraryModalHandlers routes the library modal commands, and the
// aliases of them, to the top modal.
func (a *App) registerLibraryModalHandlers() {
	for _, spec := range libraryCommandSpecs() {
		a.handle(spec.ID, a.handleModal)
	}
	for alias, target := range commandAliases {
		a.handle(alias, func(s core.State, c core.Command) core.StepResult {
			c.ID = target
			return a.handleModal(s, c)
		})
	}
	a.registerModalStackVerbs() // modal_verbs.go
}

// applyFormStyles sets how fm draws its fields from the settings:
// form.boolBadge draws bool fields as on/off badges (off: checkboxes).
// Every form in the modal stack gets it when drawn; a form drawn outside a
// modal (a record page) calls it when built.
func (a *App) applyFormStyles(fm *form.Model) {
	if fm == nil {
		return
	}
	fm.BoolStyle = form.BoolStyleCheckbox
	if a.settingBoolOr(SetFormBoolBadge, true) {
		fm.BoolStyle = form.BoolStyleBadge
	}
}

// stackUnder is how the modals under the top one are drawn
// (modal.stackUnder: overlap, hidden or visible).
func (a *App) stackUnder() string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return modal.StackUnderVisible
	}
	return a.cfg.Settings.String(SetModalStackUnder, modal.StackUnderVisible)
}

// refPickerCloseOnPick is refPicker.closeOnPick: a pick in a ref picker
// closes it (off: it stays open until esc).
func (a *App) refPickerCloseOnPick() bool {
	return a.settingBoolOr(SetRefPickerCloseOnPick, false)
}

func (a *App) settingBoolOr(name string, def bool) bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return def
	}
	return a.cfg.Settings.Bool(name, def)
}

// stackOverlays returns the overlay of every open modal, bottom to top.
// When the modal stack holds exactly the state's modals, the stack draws
// them as modal.stackUnder says; otherwise each frame is drawn on its own.
// Every modal that filters mounts its Filterable as it is drawn.
func (a *App) stackOverlays(s core.State) []ui.ViewNode {
	out := a.stackOverlayViews(s)
	for i := range out {
		a.applyDynamicViewFilters(&out[i]) // a filter narrows a modal's lists as it does the page's
	}
	return out
}

func (a *App) stackOverlayViews(s core.State) []ui.ViewNode {
	ids := make([]string, len(s.Modals))
	for i, m := range s.Modals {
		ids[i] = m.ID
		mod := a.modals.Get(m.ID)
		if fm, ok := mod.(interface{ Model() *form.Model }); ok {
			a.applyFormStyles(fm.Model())
		}
		a.mountModalFilter(mod)
	}
	if a.modals == nil || !slices.Equal(a.modals.IDs(), ids) {
		out := make([]ui.ViewNode, 0, len(s.Modals))
		for _, m := range s.Modals {
			out = append(out, a.modal(m))
		}
		return out
	}
	w, h := 0, 0
	if a.Shell != nil {
		w, h = a.Shell.W, a.Shell.H
	}
	return a.modals.Views(w, h, a.stackUnder())
}
