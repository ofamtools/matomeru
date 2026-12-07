package aitools

import (
	"fmt"
	"maps"
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

var (
	_ values.GraphReader  = (*engine)(nil)
	_ values.RecordWriter = (*engine)(nil)
)

// Schema returns the schema of one of this subsystem's nouns.
func (e *engine) Schema(kind string) (values.Schema, bool) {
	schema, ok := schemas[kind]
	schema.DefaultColumns = slices.Clone(schema.DefaultColumns)
	schema.Fields = slices.Clone(schema.Fields)
	for i := range schema.Fields {
		schema.Fields[i].Choices = slices.Clone(schema.Fields[i].Choices)
	}
	return schema, ok
}

// ensureDiscovered scans the tools on their first read.
func (e *engine) ensureDiscovered(kind string) error {
	if kind != ToolKind {
		return nil
	}
	e.scanMu.Lock()
	defer e.scanMu.Unlock()
	if e.discovered {
		return nil
	}
	_, err := e.scanTools()
	return err
}

func (e *engine) all(kind string) ([]values.Record, error) {
	if err := e.ensureDiscovered(kind); err != nil {
		return nil, err
	}
	return e.stored(kind), nil
}

// Load returns the record ref names.
func (e *engine) Load(ref values.Ref) (values.Record, error) {
	if _, ok := schemas[ref.Kind]; !ok {
		return values.Record{}, fmt.Errorf("aitools: load %s: not an aitools noun", ref)
	}
	if err := e.ensureDiscovered(ref.Kind); err != nil {
		return values.Record{}, err
	}
	fields, ok := e.row(ref)
	if !ok {
		return values.Record{}, fmt.Errorf("aitools: load %s: not found", ref)
	}
	return e.record(ref, fields), nil
}

// Query reads the records of spec.Kind, then applies its Query, Where,
// SortBy, Limit and Page.
func (e *engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
	if _, ok := schemas[spec.Kind]; !ok {
		return values.RecordSet{}, fmt.Errorf("aitools: query %q: not an aitools noun", spec.Kind)
	}
	rows, err := e.all(spec.Kind)
	if err != nil {
		return values.RecordSet{}, err
	}
	items := refine(values.NewRecordSet(rows, e), spec).Items()
	if spec.Page == nil {
		return values.NewQueriedRecordSet(items, e, spec), nil
	}
	start := min(spec.Page.Offset(), len(items))
	return values.NewPagedRecordSet(items[start:min(start+spec.Page.MaxSize(), len(items))], e, spec, *spec.Page, len(items)), nil
}

func refine(set values.RecordSet, spec values.QuerySpec) values.RecordSet {
	if spec.Filter != nil {
		set = set.Filter(*spec.Filter)
	}
	set = set.Filter(values.FilterSpec{Query: spec.Query})
	for _, field := range slices.Sorted(maps.Keys(spec.Where)) {
		set = set.Where(field, spec.Where[field])
	}
	if spec.SortBy != "" {
		set = set.SortBy(spec.SortBy, spec.Desc)
	}
	return set.Limit(spec.Limit)
}

// Related returns the records of targetKind linked to from: those whose
// reference fields name from, those from's reference fields name, and
// those explicitly related either way.
func (e *engine) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	if _, ok := schemas[targetKind]; !ok {
		return nil, nil
	}
	var outgoing []values.Ref
	if rec, err := e.Load(from); err == nil {
		outgoing = refFields(rec)
	}
	outgoing = append(outgoing, e.linked(from)...)
	rows, err := e.all(targetKind)
	if err != nil {
		return nil, err
	}
	var out []values.Record
	for _, rec := range rows {
		if slices.Contains(outgoing, rec.Ref()) || slices.Contains(refFields(rec), from) {
			out = append(out, rec)
		}
	}
	return out, nil
}

// refFields lists the references rec's fields hold.
func refFields(rec values.Record) []values.Ref {
	var out []values.Ref
	for _, v := range rec.Raw() {
		if ref, ok := v.(values.Ref); ok {
			out = append(out, ref)
		}
	}
	return out
}
