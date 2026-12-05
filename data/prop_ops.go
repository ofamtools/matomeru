package data

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/ochazuke/core"
)

// The generic property operations: one write of one property, named by an
// argument, on any record of any noun, universal properties included. Every
// value list comes from the record's schema, so a verb written for one
// property runs on any other by naming it (record.prop.set, .toggle,
// .cycle; mtm <noun> prop ...; MCP data.prop.*). Each run writes through
// ApplyProps' boundary in one change set, which one undo takes back.
const (
	PropSet    = "set"    // write Value (nil clears)
	PropToggle = "toggle" // flip a two-state property (style on/off, a bool); any other steps like cycle
	PropCycle  = "cycle"  // step to the next of the property's values (Dir -1: the previous)
)

// PropOp is one generic property operation.
type PropOp struct {
	Op string
	// Prop is the property; empty is each record's primary status
	// (Schema.PrimaryStatusField).
	Prop  string
	Value any
	// Values are the values cycle steps through, in order; empty reads the
	// property's own (PropValues).
	Values []any
	Dir    int
	// Action names the change set (the verb that ran); empty is "prop.<op>".
	Action string
}

// PropChange is one record's write of a PropOp.
type PropChange struct {
	From, Ref core.Ref // Ref differs from From when the write re-keyed or retyped the record
	Prop      string
	Old, New  any
}

// ErrNoPropValues reports a cycle on a property whose schema gives no values
// to step through (no enum, status column, two-state style or bool type).
var ErrNoPropValues = errors.New("data: the property has no values to step through: set it with a value")

// PropValues is the values a cycle steps prop of kind through, in order,
// read from the schema: the status column's values in position order, else
// the field's enum (with "" last when the field is neither required nor
// defaulted, so a cycle can clear it), else a two-state style's on and off,
// else true and false for a bool. Empty prop is the noun's primary status.
func (r *Registry) PropValues(kind, prop string) (string, []any) {
	schema, _ := r.Get(kind)
	if prop == "" {
		name, values, _ := schema.PrimaryStatusField()
		return name, anyList(values)
	}
	for _, c := range schema.AllStatusColumns() {
		if c.Name == strings.TrimPrefix(prop, universalPrefix) && len(c.Values) > 0 {
			return prop, anyList(c.Names())
		}
	}
	spec := r.PropertySpec(kind, prop)
	switch {
	case len(spec.Enum) > 0:
		out := anyList(spec.Enum)
		if !spec.Required && spec.Default == nil {
			out = append(out, "")
		}
		return prop, out
	case spec.Style != nil && spec.Style.On != "":
		return prop, []any{spec.Style.On, spec.Style.Off}
	case spec.Type == core.ParamBool:
		return prop, []any{true, false}
	}
	return prop, nil
}

// PropertyValue is the current value of the property name on rec: its
// field, or a universal property (a "*." name is always the universal one).
func (s *Store) PropertyValue(rec Record, name string) any {
	if !strings.HasPrefix(name, universalPrefix) {
		if v, ok := rec.MergedFields()[name]; ok {
			return v
		}
	}
	statuses, _ := s.WorkspaceStatusValues(rec.Ref())
	return UniversalValues(rec, statuses)[strings.TrimPrefix(name, universalPrefix)]
}

// PropNext is the value op gives the property on rec, and the property's
// name (the primary status when op.Prop is empty).
func (s *Store) PropNext(rec Record, op PropOp) (string, any, error) {
	prop, values := s.Registry().PropValues(rec.Kind, op.Prop)
	if prop == "" {
		return "", nil, fmt.Errorf("%w: %s has no status property", ErrNoPropValues, rec.Kind)
	}
	spec := s.Registry().PropertySpec(rec.Kind, prop)
	cur := s.PropertyValue(rec, prop)
	switch op.Op {
	case PropSet:
		return prop, TypedValue(spec, op.Value), nil
	case PropToggle:
		if next, ok := toggled(spec, cur); ok {
			return prop, next, nil
		}
	case PropCycle:
	default:
		return "", nil, fmt.Errorf("data: unknown property operation %q (set, toggle, cycle)", op.Op)
	}
	if len(op.Values) > 0 {
		values = op.Values
	}
	if len(values) == 0 {
		return "", nil, fmt.Errorf("%w: %s.%s", ErrNoPropValues, rec.Kind, prop)
	}
	return prop, TypedValue(spec, nilIfBlank(stepValue(values, cur, op.Dir))), nil
}

// toggled is a two-state property's other state: a style's on and off, or a
// bool's; ok is false for any other property.
func toggled(spec FieldSpec, cur any) (any, bool) {
	if st := spec.Style; st != nil && st.On != "" {
		if Text(cur) == st.On {
			return nilIfBlank(st.Off), true
		}
		return st.On, true
	}
	if spec.Type == core.ParamBool {
		on, _ := strconv.ParseBool(Text(cur))
		return !on, true
	}
	return nil, false
}

// stepValue is the value after cur in values (before it for a negative
// dir), wrapping round; a value outside the list starts at the first (or,
// stepping back, the last).
func stepValue(values []any, cur any, dir int) any {
	i := slices.IndexFunc(values, func(v any) bool { return Text(v) == strings.TrimSpace(Text(cur)) })
	step := 1
	if dir < 0 {
		step = -1
	}
	if i < 0 && step < 0 {
		i = 0
	}
	return values[((i+step)%len(values)+len(values))%len(values)]
}

// ApplyPropOp runs op on each record of refs in one change set. A record
// whose property has nothing to step through is left out; the run fails
// only when no record could take it.
func (s *Store) ApplyPropOp(refs []core.Ref, op PropOp, actor core.Actor) (*ChangeSet, []PropChange, error) {
	var (
		patches  []PatchInput
		changes  []PropChange
		firstErr error
	)
	for _, ref := range refs {
		ch, err := s.propChange(ref, op)
		if err != nil {
			firstErr = firstError(firstErr, err)
			continue
		}
		patches = append(patches, PatchInput{Ref: ref, Fields: map[string]any{ch.Prop: ch.New}})
		changes = append(changes, ch)
	}
	if len(patches) == 0 {
		if firstErr == nil {
			firstErr = ErrNotFound
		}
		return nil, nil, firstErr
	}
	action := op.Action
	if action == "" {
		action = "prop." + op.Op
	}
	summary := fmt.Sprintf("%s %s on %d records", op.Op, changes[0].Prop, len(changes))
	if len(changes) == 1 {
		summary = fmt.Sprintf("%s %s → %s", RefText(changes[0].Ref), changes[0].Prop, PropLabel(changes[0].New))
	}
	cs, err := s.PatchMany(patches, action, summary, actor)
	if err != nil {
		return nil, nil, err
	}
	for i, ch := range changes { // a write of id or recordKind moved the record
		if to, err := identityTarget(ch.From, map[string]any{universalPrefix + strings.TrimPrefix(ch.Prop, universalPrefix): ch.New}); err == nil {
			changes[i].Ref = to
		}
	}
	return cs, changes, nil
}

// propChange is the change op makes on the record at ref.
func (s *Store) propChange(ref core.Ref, op PropOp) (PropChange, error) {
	rec, err := s.GetCurrent(ref)
	if err == nil && rec == nil {
		err = ErrNotFound
	}
	if err != nil {
		return PropChange{}, err
	}
	prop, next, err := s.PropNext(*rec, op)
	if err != nil {
		return PropChange{}, err
	}
	return PropChange{From: ref, Ref: ref, Prop: prop, Old: s.PropertyValue(*rec, prop), New: next}, nil
}

// firstError is the first non-nil error.
func firstError(first, next error) error {
	if first != nil {
		return first
	}
	return next
}

// TypedValue reads v as spec's type when it is text a person or a tool
// typed (a CLI flag, a palette field): a number, a bool, a date, a
// reference, a list, through the readers record.prop.add uses
// (ReadPropValue). Text that does not read as the type, and every non-text
// value, is kept as given; blank text clears.
func TypedValue(spec FieldSpec, v any) any {
	text, ok := v.(string)
	if !ok {
		return v
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	typ := string(spec.Type)
	if spec.ShowFormat == ShowFormatTime {
		typ = PropTypeDate
	}
	if _, known := propReaders[typ]; !known {
		return text
	}
	read, err := ReadPropValue(text, typ, func(t string) (core.Ref, bool) {
		if kind, id, ok := strings.Cut(t, ":"); ok && kind != "" && id != "" {
			return core.Ref{Kind: kind, ID: id}, true
		}
		if len(spec.RefKinds) == 1 {
			return core.Ref{Kind: spec.RefKinds[0], ID: t}, true
		}
		return core.Ref{}, false
	})
	if err != nil {
		return text
	}
	return read.Value
}

// PropLabel is how a status line names a property value: "unset" for none.
func PropLabel(v any) string {
	if t := Text(v); t != "" {
		return t
	}
	return "unset"
}

func anyList(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func nilIfBlank(v any) any {
	if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
		return nil
	}
	return v
}
