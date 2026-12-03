package data

import (
	"slices"

	"ofam.dev/ochazuke/core"
)

// Field groups: the kinds of field the record page (Show tab, index pane,
// record page modal) and the edit form gather together, in the order the
// show.fieldGroups setting lists them. A field's group follows from its
// type and presentation (FieldGroupOf), never from its name.
const (
	// FieldGroupSummary is the noun's summary field (its title), so the
	// title can lead (or go anywhere else the list puts it).
	FieldGroupSummary = "summary"
	// FieldGroupToggle is a two-state field: a bool or a field styled as a
	// two-state badge (pin, star, archive, mark).
	FieldGroupToggle = "toggle"
	// FieldGroupChoice is a field with a fixed set of values (an enum:
	// status, priority, ...).
	FieldGroupChoice = "choice"
	// FieldGroupValue is a number, a duration or a timestamp (show format
	// time: created, updated, archived at, snoozed until).
	FieldGroupValue = "value"
	// FieldGroupText is short text (one line): a string or a path.
	FieldGroupText = "text"
	// FieldGroupLong is long text: a body, a field with another show format
	// (markdown, code), an object or a plain list.
	FieldGroupLong = "long"
	// FieldGroupRef is a reference or a list of references.
	FieldGroupRef = "ref"
)

// DefaultFieldGroups is show.fieldGroups' default: the title, toggles,
// choices, values, short then long text, references last (just above the
// relation sections).
var DefaultFieldGroups = []string{FieldGroupSummary, FieldGroupToggle, FieldGroupChoice, FieldGroupValue, FieldGroupText, FieldGroupLong, FieldGroupRef}

// FieldGroupOf is the group of the property name, from its spec when
// declared (spec.Name != ""), else from its value v.
func FieldGroupOf(name string, spec FieldSpec, v any) string {
	if spec.Name == "" {
		return valueFieldGroup(v)
	}
	switch {
	case spec.Type == core.ParamBool, spec.isTwoStateBadge():
		return FieldGroupToggle
	case len(spec.Enum) > 0:
		return FieldGroupChoice
	case spec.Type == core.ParamList && len(spec.RefKinds) > 0:
		return FieldGroupRef
	case spec.ShowFormat == ShowFormatTime:
		return FieldGroupValue
	case spec.Role == FieldRoleBody, spec.ShowFormat != "":
		return FieldGroupLong
	}
	if group, ok := typeFieldGroups[spec.Type]; ok {
		return group
	}
	return FieldGroupText
}

// typeFieldGroups is the group of a declared field by its type, when its
// style, choices and show format say nothing more.
var typeFieldGroups = map[core.ParamType]string{
	core.ParamInt:      FieldGroupValue,
	core.ParamFloat:    FieldGroupValue,
	core.ParamDuration: FieldGroupValue,
	core.ParamRef:      FieldGroupRef,
	core.ParamObject:   FieldGroupLong,
	core.ParamList:     FieldGroupLong,
}

// isTwoStateBadge reports whether the field is styled as a two-state badge.
func (f FieldSpec) isTwoStateBadge() bool {
	return f.Style != nil && f.Style.Display == FieldDisplayBadge && f.Style.On != ""
}

// valueFieldGroup is the group of an undeclared property, from its value.
func valueFieldGroup(v any) string {
	if _, ok := AsRef(v); ok {
		return FieldGroupRef
	}
	switch x := v.(type) {
	case bool:
		return FieldGroupToggle
	case int, int64, float64, float32:
		return FieldGroupValue
	case string:
		if len([]rune(x)) > 80 || containsNewline(x) {
			return FieldGroupLong
		}
	case map[string]any, []any:
		return FieldGroupLong
	}
	return FieldGroupText
}

// FieldGroup is the group of the field name of s holding v: the summary
// group for s.SummaryField, else FieldGroupOf its declared spec (or of v
// when s does not declare it).
func (s Schema) FieldGroup(name string, v any) string {
	if name != "" && name == s.SummaryField {
		return FieldGroupSummary
	}
	spec, _ := s.Field(name)
	return FieldGroupOf(name, spec, v)
}

// GroupFieldNames orders names by group (groups lists the order; a group it
// does not name follows the named ones), keeping the given order inside a
// group. groupOf names each name's group. nil groups keeps names as given.
func GroupFieldNames(names []string, groups []string, groupOf func(string) string) []string {
	out := slices.Clone(names)
	if len(groups) == 0 {
		return out
	}
	rank := func(name string) int {
		if i := slices.Index(groups, groupOf(name)); i >= 0 {
			return i
		}
		return len(groups)
	}
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out
}

func containsNewline(s string) bool {
	return slices.Contains([]rune(s), '\n')
}
