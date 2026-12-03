package data

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// RelationChange describes the outgoing relations of Kind to add and remove
// when a FormSubmission commits.
type RelationChange struct {
	Kind   string
	Add    []core.Ref
	Remove []core.Ref
}

// FormSubmission is one explicit submit of a record form, held as a value:
// the record as it stood (Before, nil for a new record), its schema, what the
// form submitted, the hidden defaults laid under it, and the fields the form
// showed. A visible field missing from Submitted is cleared; a field the form
// did not show is never touched. SnoozeUntil is the parsed snoozedUntil the
// form submitted, nil when it submitted none.
//
// Its methods only read it: PatchInput is the one write an edit becomes,
// CreateInput is the one write a new record becomes (both carry every
// property the form showed, a noun's field or a universal one alike), and
// RelationDiff holds any outgoing InForm relation additions or removals.
type FormSubmission struct {
	Before          *Record
	BeforeRelations map[string][]core.Ref
	// BeforeStatuses are the record's workspace statuses (pinStatus,
	// markStatus) before the edit, keyed by field.
	BeforeStatuses map[string]any
	Schema         Schema
	Submitted      map[string]any
	Defaults       map[string]any
	VisibleFields  []core.ParamSpec
	SnoozeUntil    *time.Time
	// ResolveRef optionally resolves a plain text entry (such as a repo name or
	// bare record ID) typed into a repeatable relation form row to a core.Ref.
	ResolveRef func(kind, raw string) (core.Ref, bool)
}

// IsRelationFormField reports whether name is the form field for a declarative
// InForm relation on schema rather than a stored record field.
func IsRelationFormField(schema Schema, name string) bool {
	for _, rel := range schema.FormRelations() {
		if rel.FormField == name {
			return true
		}
	}
	return false
}

// values returns Submitted laid over Defaults, as a new map.
func (f FormSubmission) values() map[string]any {
	out := maps.Clone(f.Defaults)
	if out == nil {
		out = map[string]any{}
	}
	maps.Copy(out, f.Submitted)
	return out
}

// visible reports whether the form showed the field named name.
func (f FormSubmission) visible(name string) bool {
	for _, sp := range f.VisibleFields {
		if sp.Name == name {
			return true
		}
	}
	return false
}

// FieldDiff returns the properties the submit changes: a changed value, or
// nil for a visible one the form cleared. A noun's field and a universal
// property (star, pin, the ID, the kind, a timestamp) are diffed alike. A
// new record has no diff.
func (f FormSubmission) FieldDiff() map[string]any {
	diff := map[string]any{}
	if f.Before == nil {
		return diff
	}
	vals := f.values()
	universal := UniversalValues(*f.Before, f.BeforeStatuses)
	for _, sp := range f.VisibleFields {
		if IsRelationFormField(f.Schema, sp.Name) {
			continue
		}
		newVal, hasNew := vals[sp.Name]
		if uv, ok := universal[sp.Name]; ok {
			if sp.Name == ColSnoozedUntil {
				newVal, hasNew = f.snoozeText(), true // the form's parsed time is its value
			}
			if nv, changed := universalChange(sp.Name, uv, newVal); hasNew && changed {
				diff[sp.Name] = nv
			}
			continue
		}
		if nv, changed := f.fieldChange(sp, newVal, hasNew); changed {
			diff[sp.Name] = nv
		}
	}
	return diff
}

// fieldChange is the value the submit gives the noun's field sp (nil clears
// it) and whether that differs from the record's.
func (f FormSubmission) fieldChange(sp core.ParamSpec, newVal any, hasNew bool) (any, bool) {
	oldVal, hasOld := f.Before.Value(sp.Name)
	switch {
	case !hasNew:
		return nil, hasOld && oldVal != nil && oldVal != ""
	case !hasOld || oldVal == nil:
		if b, ok := newVal.(bool); ok && sp.Type == core.ParamBool && !b && sp.Default == nil {
			return nil, false
		}
		return newVal, true
	}
	return newVal, !FormValuesEqual(oldVal, newVal)
}

// snoozeText is the snooze time the form submitted, "" for none.
func (f FormSubmission) snoozeText() string {
	if f.SnoozeUntil == nil {
		return ""
	}
	return f.SnoozeUntil.UTC().Format(TimeFormat)
}

// universalChange is the value a submit gives the universal property name
// (nil clears it) and whether that differs from old, the record's value. A
// blank is the property's default, and two spellings of one time are the
// same value.
func universalChange(name string, old, submitted any) (any, bool) {
	nv, ov := strings.TrimSpace(Text(submitted)), Text(old)
	if f, _ := universalFieldNamed(name); nv == "" && f.Default != nil {
		nv = Text(f.Default)
	}
	if nv == ov {
		return nil, false
	}
	if a, err := ParseTime(nv); err == nil {
		if b, err := ParseTime(ov); err == nil && a.Equal(b) {
			return nil, false
		}
	}
	if nv == "" {
		return nil, true
	}
	return nv, true
}

// RelationDiff returns the outgoing InForm relation additions and removals for
// this submission. On create (Before == nil), any submitted/default refs are
// returned as additions; on edit, only visible relation fields are diffed
// against BeforeRelations.
func (f FormSubmission) RelationDiff() []RelationChange {
	rels := f.Schema.FormRelations()
	if len(rels) == 0 {
		return nil
	}
	vals := f.values()
	var changes []RelationChange
	for _, rel := range rels {
		if f.Before != nil && !f.visible(rel.FormField) {
			continue
		}
		var before []core.Ref
		if f.Before != nil {
			before = dedupeRefs(f.BeforeRelations[rel.Kind])
		}
		after := parseSubmittedRefs(vals[rel.FormField], rel.TargetKinds, f.ResolveRef)
		add, remove := diffRefSlices(before, after)
		if len(add) > 0 || len(remove) > 0 {
			changes = append(changes, RelationChange{
				Kind:   rel.Kind,
				Add:    add,
				Remove: remove,
			})
		}
	}
	return changes
}

func diffRefSlices(before, after []core.Ref) (add, remove []core.Ref) {
	beforeSet := make(map[core.Ref]bool, len(before))
	for _, r := range before {
		beforeSet[r] = true
	}
	afterSet := make(map[core.Ref]bool, len(after))
	for _, r := range after {
		afterSet[r] = true
	}
	for _, r := range after {
		if !beforeSet[r] {
			add = append(add, r)
		}
	}
	for _, r := range before {
		if !afterSet[r] {
			remove = append(remove, r)
		}
	}
	return add, remove
}

func dedupeRefs(refs []core.Ref) []core.Ref {
	if len(refs) == 0 {
		return nil
	}
	seen := make(map[core.Ref]bool, len(refs))
	out := make([]core.Ref, 0, len(refs))
	for _, r := range refs {
		if r.Kind == "" || r.ID == "" || seen[r] {
			continue
		}
		seen[r] = true
		out = append(out, r)
	}
	return out
}

func validTargetRef(r core.Ref, targetKinds []string) bool {
	if r.Kind == "" || r.ID == "" {
		return false
	}
	return len(targetKinds) == 0 || slices.Contains(targetKinds, r.Kind)
}

func expandSubmittedItems(raw any) []any {
	switch x := raw.(type) {
	case []core.Ref:
		out := make([]any, 0, len(x))
		for _, r := range x {
			out = append(out, r)
		}
		return out
	case []string:
		out := make([]any, 0, len(x))
		for _, s := range x {
			out = append(out, s)
		}
		return out
	case []any:
		return x
	case string:
		parts := strings.Split(x, ",")
		out := make([]any, 0, len(parts))
		for _, part := range parts {
			out = append(out, part)
		}
		return out
	default:
		return []any{x}
	}
}

func parseOneSubmittedRef(item any, targetKinds []string, resolve func(kind, raw string) (core.Ref, bool)) (core.Ref, bool) {
	if ref, ok := AsRef(item); ok {
		return ref, true
	}
	s := strings.TrimSpace(Text(item))
	if s == "" {
		return core.Ref{}, false
	}
	if kind, id, ok := strings.Cut(s, ":"); ok && kind != "" && id != "" {
		if len(targetKinds) == 0 || slices.Contains(targetKinds, kind) {
			return core.Ref{Kind: kind, ID: id}, true
		}
	}
	if resolve != nil {
		for _, kind := range targetKinds {
			if ref, ok := resolve(kind, s); ok {
				return ref, true
			}
		}
	}
	return core.Ref{}, false
}

func parseSubmittedRefs(raw any, targetKinds []string, resolve func(kind, raw string) (core.Ref, bool)) []core.Ref {
	if raw == nil {
		return nil
	}
	var out []core.Ref
	seen := map[core.Ref]bool{}
	for _, item := range expandSubmittedItems(raw) {
		ref, ok := parseOneSubmittedRef(item, targetKinds, resolve)
		if !ok || !validTargetRef(ref, targetKinds) || seen[ref] {
			continue
		}
		seen[ref] = true
		out = append(out, ref)
	}
	return out
}

// HasChanges reports whether the submit writes anything. A new record is
// always a change.
func (f FormSubmission) HasChanges() bool {
	return f.Before == nil || len(f.FieldDiff()) > 0 || len(f.RelationDiff()) > 0
}

// PatchInput returns the one patch an edit submit becomes: every changed
// property, guarded by the revision the form saw, so the whole submit is
// one change set and one undo.
func (f FormSubmission) PatchInput() PatchInput {
	if f.Before == nil {
		return PatchInput{}
	}
	return PatchInput{Ref: f.Before.Ref(), Fields: f.FieldDiff(), IfRevision: f.Before.ChangeSetNumber}
}

// CreateInput returns the create a new-record submit becomes: every
// submitted and default value (the store writes each property where it
// keeps it) except declarative relation form fields, which RelationDiff
// carries.
func (f FormSubmission) CreateInput() CreateInput {
	fields := f.values()
	maps.DeleteFunc(fields, func(k string, _ any) bool { return IsRelationFormField(f.Schema, k) })
	if f.SnoozeUntil != nil {
		fields[ColSnoozedUntil] = f.SnoozeUntil.UTC().Format(TimeFormat)
	}
	return CreateInput{Kind: f.Schema.Kind, Fields: fields}
}

// FormValuesEqual reports whether a record's stored field value equals a
// form's typed value: references, string lists, numbers of any width and
// durations compare by what they mean, not their Go type.
func FormValuesEqual(oldVal, newVal any) bool {
	if oldVal == nil || newVal == nil {
		return oldVal == nil && newVal == nil
	}
	switch nv := newVal.(type) {
	case core.Ref:
		or, ok := AsRef(oldVal)
		return ok && or == nv
	case []string:
		switch ov := oldVal.(type) {
		case []string:
			return reflect.DeepEqual(ov, nv)
		case []any:
			if len(ov) != len(nv) {
				return false
			}
			for i := range nv {
				if Text(ov[i]) != nv[i] {
					return false
				}
			}
			return true
		}
		return false
	case int:
		if of, ok := asFloat(oldVal); ok {
			return of == float64(nv)
		}
	case float64:
		if of, ok := asFloat(oldVal); ok {
			return of == nv
		}
	case time.Duration:
		if ov, ok := oldVal.(string); ok {
			return ov == nv.String()
		}
	}
	return reflect.DeepEqual(oldVal, newVal)
}

// asFloat widens a stored integer or float to float64.
func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}
