package views

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// ToggleState reports whether a field is drawn as a two-state badge (a bool
// field, or a field whose style is a badge with an On value) and whether v
// is its on state.
func ToggleState(spec data.FieldSpec, v any) (on, ok bool) {
	if spec.Style != nil && spec.Style.Display == data.FieldDisplayBadge && spec.Style.On != "" {
		return data.Text(v) == spec.Style.On, true
	}
	if spec.Type == core.ParamBool {
		b, _ := v.(bool)
		return b || data.Text(v) == "true", true
	}
	return false, false
}

// ColumnToggleState reports whether the record column name is a two-state
// column (data.TwoStateColumns) and whether v is its on value.
func ColumnToggleState(name string, v any) (on, ok bool) {
	col, ok := data.TwoStateColumnNamed(name)
	if !ok {
		return false, false
	}
	return data.Text(v) == col.On, true
}

// ToggleText is a two-state row's value: the badge text (● on / ○ off, or
// the style's labels or the enum value).
func ToggleText(spec data.FieldSpec, on bool, value string) string {
	onLabel, offLabel := "", ""
	if spec.Style != nil {
		onLabel, offLabel = spec.Style.OnLabel, spec.Style.OffLabel
	}
	isBool := spec.Type == core.ParamBool || spec.Style == nil || spec.Style.On == ""
	return ui.ToggleBadge(ui.ToggleLabel(onLabel, offLabel, isBool, on, value), on).Text
}

// toggleTone is the text tone of a two-state value: success when on,
// muted when off (the row's badge carries badge.on / badge.off).
func toggleTone(on bool) string {
	if on {
		return "success"
	}
	return "muted"
}

// fieldEditFacts adds a field row's edit facts (fieldType, enum, toggle,
// on), so binding rows pick the field's editor, and returns the row's
// shown value and tone: the badge text for a two-state field, else shown
// and tone unchanged.
func fieldEditFacts(facts map[string]any, spec data.FieldSpec, v any, shown, tone string) (string, string) {
	facts["fieldType"] = string(spec.Type)
	facts["enum"] = len(spec.Enum) > 0
	on, ok := ToggleState(spec, v)
	if !ok {
		return shown, tone
	}
	facts["toggle"], facts["on"] = true, on
	return ToggleText(spec, on, data.Text(v)), toggleTone(on)
}

// plainRowEditFacts is fieldEditFacts for a row with no token of its own: a
// two-state record column toggles; another column has no field facts.
func plainRowEditFacts(facts map[string]any, row ShowPropRow, shown, tone string) (string, string) {
	if on, ok := ColumnToggleState(row.Name, row.Value); ok {
		facts["toggle"], facts["on"] = true, on
		return ToggleText(data.FieldSpec{}, on, data.Text(row.Value)), toggleTone(on)
	}
	if row.Column {
		return shown, tone
	}
	return fieldEditFacts(facts, row.Spec, row.Value, shown, tone)
}
