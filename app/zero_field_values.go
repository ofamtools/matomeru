package app

import (
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/input"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// The value search of Zero-Field: a field with more distinct values than
// one-key chips (query.zeroFieldValueChipLimit) offers every value through a
// search input with live suggestions instead. Its mode, keys and verb
// arguments are data: app/modes.json, app/bindings/zero_field.json and
// defaults/verbs/query.json.
const (
	ModeZeroFieldInput = "zero-field-input"

	// SetZeroFieldValueChipLimit is the most distinct values a filter field
	// shows as chips; a field with more gets the value search.
	SetZeroFieldValueChipLimit     = "query.zeroFieldValueChipLimit"
	defaultZeroFieldValueChipLimit = 8

	zfInputFocus    = "focus"
	zfInputToggle   = "toggle"
	zfInputComplete = "complete"
	zfInputClose    = "close"
)

// zeroFieldValueSearch is the value search of one field: a multi-select
// picker over every value of the field, whose marks are the values the
// filter holds.
type zeroFieldValueSearch struct {
	field  string
	pm     *picker.Model
	active bool // the input is focused: typed keys edit the query
	asked  bool // opened with "/" on a field that would otherwise show chips
}

// zeroFieldValueChipLimit is the setting, kept between zero (always the
// search) and the number of value hint keys (a chip needs a key).
func (a *App) zeroFieldValueChipLimit() int {
	limit := defaultZeroFieldValueChipLimit
	if a != nil && a.cfg != nil && a.cfg.Settings != nil {
		limit = a.cfg.Settings.Int(SetZeroFieldValueChipLimit, defaultZeroFieldValueChipLimit)
	}
	return min(max(limit, 0), len(zfValueHints))
}

func (m *zeroFieldModal) Mode() string {
	if m.search.active {
		return ModeZeroFieldInput
	}
	return ModeZeroField
}

func (m *zeroFieldModal) FocusID() string {
	if m.search.active {
		return views.ZeroFieldValuesID
	}
	return views.ZeroFieldID
}

// valueOptions is every distinct value of the draft's value field: the
// selected filter field, or the focused group level's field.
func (m *zeroFieldModal) valueOptions() []data.QueryOption {
	if !m.draft.ShowsValues() {
		return nil
	}
	return data.FieldOptionsResolved(m.schema, m.draft.ValueField(), m.records, m.labels.Refs(), 0)
}

// valueSearch is the selected field's value search, or nil when its values
// are chips: a field has one when it holds more values than the chip limit,
// or when "/" asked for it. Its marks always mirror the draft.
func (m *zeroFieldModal) valueSearch() *picker.Model {
	field, opts := m.draft.ValueField(), m.valueOptions()
	vs := &m.search
	if vs.field != field {
		*vs = zeroFieldValueSearch{field: field}
	}
	if len(opts) == 0 || (len(opts) <= m.a.zeroFieldValueChipLimit() && !vs.asked) {
		vs.pm, vs.active = nil, false
		return nil
	}
	if vs.pm == nil {
		vs.pm = newValueSearchPicker(opts)
	}
	vs.pm.Marked = m.draft.ActiveValues(field)
	return vs.pm
}

// newValueSearchPicker lists every option: its presentation is the title and
// its stored value the subtitle (when they differ), so typing matches either.
// Matching is fuzzy, with the values that contain the query first.
func newValueSearchPicker(opts []data.QueryOption) *picker.Model {
	items := make([]picker.Item, 0, len(opts))
	for _, opt := range opts {
		it := picker.Item{ID: opt.Value, Title: opt.Presentation.Display(), Ref: opt.Ref}
		if it.Title != opt.Value {
			it.Subtitle = opt.Value
		}
		items = append(items, it)
	}
	pm := picker.New("", items)
	pm.MultiSelect = true
	pm.Filtering = true // the prompt is always an input; the modal's mode says who has the keys
	pm.MatchMode = picker.MatchFuzzy
	pm.PageSize = views.ZeroFieldSearchRows
	pm.Scope = views.ScopeZeroField
	pm.Placeholder = "type to search every value"
	pm.Rank = func(it picker.Item, lowerQuery string) int {
		exact, _ := traits.CompileFilter(lowerQuery, traits.MatchSubstring, traits.FilterConfig{})
		if exact.MatchAny(it.Title, it.Subtitle) {
			return 0
		}
		return 1
	}
	return pm
}

// searchView is the value search's node and its count line ("3 of 42
// values"), or nil when the selected field shows chips.
func (m *zeroFieldModal) searchView() (*ui.ViewNode, string) {
	pm := m.valueSearch()
	if pm == nil {
		return nil, ""
	}
	node := pm.View(views.ZeroFieldValuesID)
	info := fmt.Sprintf("%d of %d values", len(pm.Filtered()), len(pm.Items))
	if n := len(pm.Marked); n > 0 {
		info += fmt.Sprintf(" · %d in %s", n, m.draft.Mode)
	}
	return &node, info
}

// actionChips is the action row: the draft's own actions and the keys of the
// modal's mode. While the search is focused only its keys run, so only they
// are drawn.
func (m *zeroFieldModal) actionChips(rows []zeroFieldAction) []views.ZeroFieldChip {
	if m.search.active {
		return boundChips(ModeZeroFieldInput)
	}
	return append(chips(rows, zfRowAction), boundChips(ModeZeroField)...)
}

// key runs one query.zerofield.key command: a value search action, text
// typed into the focused search, or a hint key of the chips.
func (m *zeroFieldModal) key(c core.Command) modal.Result {
	if op, ok := zeroFieldInputOps[c.Arg("input")]; ok {
		return op(m)
	}
	if m.search.active {
		return m.searchCommand(core.Command{ID: input.CmdInsert, Args: map[string]any{"text": c.Arg("text")}})
	}
	return m.press(c.Arg("text"))
}

// searchCommand gives the focused search a command of its picker: a motion
// over the suggestions or an edit of the query.
func (m *zeroFieldModal) searchCommand(c core.Command) modal.Result {
	if !m.search.active {
		return modal.Result{}
	}
	pm := m.valueSearch()
	if pm == nil {
		return modal.Result{}
	}
	if _, ok := pm.HandleCommand(c); !ok {
		return modal.Result{}
	}
	return handled()
}

// focusSearchAfter focuses the value search when the action just run
// selected a filter field that has one. A group level's values wait for
// "/", so picking levels one after another never lands in the search.
func (m *zeroFieldModal) focusSearchAfter(c zeroFieldCommand) {
	if c.Verb == zfVerbField && m.draft.Mode == data.QueryModeFilter && m.draft.SelectedField == c.Arg && m.valueSearch() != nil {
		m.search.active = true
		m.flash = fmt.Sprintf("%s: type to search %d values · enter toggles · esc back to chips", c.Arg, len(m.search.pm.Items))
	}
}

// zeroFieldInputOps are the value search actions query.zerofield.key runs
// by its input argument.
var zeroFieldInputOps = map[string]func(m *zeroFieldModal) modal.Result{
	zfInputFocus:    (*zeroFieldModal).searchFocus,
	zfInputToggle:   (*zeroFieldModal).searchToggle,
	zfInputComplete: (*zeroFieldModal).searchComplete,
	zfInputClose:    (*zeroFieldModal).searchClose,
}

// searchFocus opens the search on the selected field, whatever its count.
func (m *zeroFieldModal) searchFocus() modal.Result {
	m.pending = ""
	if !m.draft.ShowsValues() {
		m.flash = "select a filter field or a group level first, then / searches its values"
		return handled()
	}
	m.valueSearch() // settle the search on the selected field
	m.search.asked = true
	if m.valueSearch() == nil {
		m.search.asked = false
		m.flash = m.draft.ValueField() + " has no values to search"
		return handled()
	}
	m.search.active = true
	m.flash = "type to search · enter toggles · esc back to chips"
	return handled()
}

// searchToggle adds the highlighted value to the filter clause, or removes
// it; the query stays so more values can be picked.
func (m *zeroFieldModal) searchToggle() modal.Result {
	pm := m.valueSearch()
	if pm == nil {
		return handled()
	}
	it, ok := pm.Focused()
	if !ok {
		m.flash = "no value matches " + pm.Query
		return handled()
	}
	m.draft.ToggleValue(it.ID)
	m.flash = it.Title
	return handled()
}

// searchComplete fills the query with the highlighted value.
func (m *zeroFieldModal) searchComplete() modal.Result {
	if pm := m.valueSearch(); pm != nil {
		if it, ok := pm.Focused(); ok {
			pm.SetQuery(it.Title)
		}
	}
	return handled()
}

// searchClose leaves the input for the chips; the next esc applies.
func (m *zeroFieldModal) searchClose() modal.Result {
	m.search.active, m.search.asked = false, false
	m.flash = "esc applies & closes · / searches values"
	return handled()
}
