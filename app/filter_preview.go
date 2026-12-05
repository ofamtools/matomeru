package app

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
)

// Filter typing settings.
const (
	// SetFilterPreviewOnType: typing a filter marks the matches and narrows
	// the list on enter (off: every keystroke narrows the list).
	SetFilterPreviewOnType = "filter.previewOnType"
	// SetFilterBackspaceLeavesEmpty: backspace on an empty filter line
	// leaves filter mode.
	SetFilterBackspaceLeavesEmpty = "filter.backspaceLeavesEmpty"
)

func (a *App) filterPreviewOnTypeEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetFilterPreviewOnType, true)
}

func (a *App) filterBackspaceLeavesEmptyEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetFilterBackspaceLeavesEmpty, true)
}

// filterPreview is the filter being typed for one surface while
// filter.previewOnType is on: the query and match mode on the filter line,
// which the surface takes only on enter.
type filterPreview struct {
	id    string
	query string
	mode  traits.MatchMode
}

// previewFilterable is a surface's Filterable while its filter is typed as a
// preview: Filter, the query, the mode and the error are the typed line's;
// the surface keeps the filter it had until Apply.
type previewFilterable struct {
	inner traits.Filterable
	p     *filterPreview
}

var _ traits.Filterable = previewFilterable{}

func (f previewFilterable) Filter(query string, mode traits.MatchMode) bool {
	f.p.query = query
	if mode != "" {
		f.p.mode = mode
	}
	return true
}

func (f previewFilterable) FilterQuery() string          { return f.p.query }
func (f previewFilterable) FilterMode() traits.MatchMode { return f.p.mode }
func (f previewFilterable) IsFiltered() bool             { return strings.TrimSpace(f.p.query) != "" }

func (f previewFilterable) FilterError() string {
	_, errMsg := traits.CompileMultiTerm(f.p.query, f.p.mode, traits.FilterConfig{})
	return errMsg
}

// Apply gives the surface the typed query and mode.
func (f previewFilterable) Apply() bool { return f.inner.Filter(f.p.query, f.p.mode) }

// previewFieldFilterable is previewFilterable over a surface that filters by
// field: the field is the surface's own and changes at once.
type previewFieldFilterable struct {
	previewFilterable
	fields traits.FieldFilterable
}

var _ traits.FieldFilterable = previewFieldFilterable{}

func (f previewFieldFilterable) FilterFieldName() string  { return f.fields.FilterFieldName() }
func (f previewFieldFilterable) CycleFilterField() string { return f.fields.CycleFilterField() }

// beginFilterPreview starts the preview of surface id's filter from the
// filter it has. There is none when filter.previewOnType is off, or when
// the surface draws no list the matches can be marked in (a form, a
// picker): its filter narrows as it is typed.
func (a *App) beginFilterPreview(s core.State, id string, f traits.Filterable) {
	a.nav.filterPreview = nil
	if f == nil || id == "" || !a.filterPreviewOnTypeEnabled() || !views.MatchHighlightable(a.View(s), id) {
		return
	}
	a.nav.filterPreview = &filterPreview{id: id, query: f.FilterQuery(), mode: f.FilterMode()}
}

// endFilterPreview drops the preview; with apply, the surface takes the
// typed filter first.
func (a *App) endFilterPreview(f traits.Filterable, apply bool) {
	if apply {
		if pf, ok := f.(interface{ Apply() bool }); ok {
			pf.Apply()
		}
	}
	a.nav.filterPreview = nil
}

// filterPreviewing reports whether surface id's filter is typed as a preview
// in state s.
func (a *App) filterPreviewing(s core.State, id string) bool {
	return a != nil && a.nav != nil && a.nav.filterPreview != nil && a.nav.filterPreview.id == id && a.Engine.Mode(s) == ModeFilter
}

// previewOf returns f as the filter commands and the filter bar see it: the
// typed line while surface id is previewed, else f itself.
func (a *App) previewOf(s core.State, f traits.Filterable, id string) traits.Filterable {
	if f == nil || !a.filterPreviewing(s, id) {
		return f
	}
	pf := previewFilterable{inner: f, p: a.nav.filterPreview}
	if ff, ok := f.(traits.FieldFilterable); ok {
		return previewFieldFilterable{previewFilterable: pf, fields: ff}
	}
	return pf
}

// withFilterTypingFacts adds the facts filter.json's backspace rows read:
// filterQueryEmpty (the filter line is empty), filterPreview (it is typed as
// a preview) and filterBackspaceLeaves (backspace may leave it).
func (a *App) withFilterTypingFacts(s core.State, facts map[string]any) map[string]any {
	var empty, preview bool
	if a.Engine.Mode(s) == ModeFilter {
		if f, id := a.activeFilterableNoBuild(s); f != nil {
			empty, preview = f.FilterQuery() == "", a.filterPreviewing(s, id)
		}
	}
	facts["filterQueryEmpty"] = empty
	facts["filterPreview"] = preview
	facts["filterBackspaceLeaves"] = a.filterBackspaceLeavesEmptyEnabled()
	return facts
}

// emptyFilterPreview empties the typed line with the filter (ctrl+x).
func (a *App) emptyFilterPreview() {
	if a.nav.filterPreview != nil {
		a.nav.filterPreview.query = ""
	}
}

// finishFilterTyping ends one edit of the filter line. A previewed line
// narrows nothing, so there is no rebuild and no focus repair.
func (a *App) finishFilterTyping(s core.State, id string) core.StepResult {
	if a.filterPreviewing(s, id) {
		a.viewMemo.skipNextGen, a.viewMemo.skipPostHandle = true, true
		return core.Next(s)
	}
	return a.finishFilterEdit(s, id)
}

// applyFilterPreviewHighlights marks what the typed filter matches in the
// surface it will narrow, hiding nothing.
func (a *App) applyFilterPreviewHighlights(s core.State, root *ui.ViewNode) {
	if a == nil || a.nav == nil || a.nav.filterPreview == nil || a.Engine.Mode(s) != ModeFilter {
		return
	}
	p := a.nav.filterPreview
	rows := 0
	if a.Shell != nil {
		rows = a.Shell.H
	}
	if h, ok := views.NewMatchHighlight(p.id, p.query, p.mode, rows); ok {
		views.HighlightMatches(root, h)
	}
}

// appliedFilterable returns the surface's own Filterable under a preview
// (and whether f was one): the filter the list is drawn with.
func appliedFilterable(f traits.Filterable) (traits.Filterable, bool) {
	switch pf := f.(type) {
	case previewFilterable:
		return pf.inner, true
	case previewFieldFilterable:
		return pf.inner, true
	}
	return f, false
}

// filterPreviewViewKey is the previewed filter's part of the view key: the
// typed line redraws the filter bar and the marks, not the page.
func (a *App) filterPreviewViewKey(s core.State) string {
	if a == nil || a.nav == nil || a.nav.filterPreview == nil || a.Engine.Mode(s) != ModeFilter {
		return ""
	}
	p := a.nav.filterPreview
	return fmt.Sprintf("fp:%s:%q:%s:%d:%t|", p.id, p.query, p.mode, a.nav.filterLine.Cursor, a.filterBarBottomLeftEnabled())
}
