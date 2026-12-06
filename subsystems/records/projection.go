package records

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// universalPrefix is the full-key prefix of a universal property, used for
// one whose bare name a record's own field already takes (a database row's
// "id" column): both values stay on the record, none is dropped.
const universalPrefix = "*."

// projector turns data.Records into values.Records for one read. It reads
// each kind's schema and each workspace status's holders once.
type projector struct {
	engine    *engine
	schemas   map[string]values.Schema
	universal []data.FieldSpec
	holders   map[string]map[core.Ref]bool // workspace status field -> records that hold it
}

func (e *engine) projector() *projector {
	return &projector{engine: e, schemas: map[string]values.Schema{}}
}

func (p *projector) records(recs []data.Record) []values.Record {
	out := make([]values.Record, len(recs))
	for i, rec := range recs {
		out[i] = p.record(rec)
	}
	return out
}

// record projects one stored record: every field it carries (source values
// with local overrides laid over them) and every universal property.
func (p *projector) record(rec data.Record) values.Record {
	schema, _ := p.schemaOf(rec.Kind)
	raw := values.Map{}
	for name, v := range rec.MergedFields() {
		raw[name] = liveValue(v)
	}
	for name, v := range data.UniversalValues(rec, p.statuses(rec.Ref())) {
		if _, own := raw[name]; own {
			name = universalPrefix + name
		}
		raw[name] = v
	}
	return values.NewRecord(valueRef(rec.Ref()), schema, raw, p.engine, p.engine)
}

// liveValue turns a stored reference into a values.Ref; every other value
// is kept as stored.
func liveValue(v any) any {
	if ref, ok := data.AsRef(v); ok {
		if m, isMap := v.(map[string]any); !isMap || len(m) == 2 {
			return valueRef(ref)
		}
	}
	return v
}

// statuses returns ref's workspace statuses (pin, mark) by field name.
func (p *projector) statuses(ref core.Ref) map[string]any {
	if p.holders == nil {
		p.holders = map[string]map[core.Ref]bool{}
		for _, st := range data.WorkspaceStatuses {
			p.holders[st.Field] = p.holdersOf(st.Rel)
		}
	}
	out := map[string]any{}
	for _, st := range data.WorkspaceStatuses {
		out[st.Field] = st.Off
		if p.holders[st.Field][ref] {
			out[st.Field] = st.On
		}
	}
	return out
}

func (p *projector) holdersOf(rel string) map[core.Ref]bool {
	out := map[core.Ref]bool{}
	rels, err := p.engine.store.Related(data.WorkspaceRef, rel, data.Outgoing)
	if err != nil {
		return out
	}
	for _, r := range rels {
		out[r.To] = true
	}
	return out
}

// schemaOf returns kind's schema as a values.Schema. A kind no noun
// declares still has the universal properties, and reports false.
func (p *projector) schemaOf(kind string) (values.Schema, bool) {
	if s, ok := p.schemas[kind]; ok {
		return s, true
	}
	reg := p.engine.store.Registry()
	src, found := reg.Get(kind)
	if p.universal == nil {
		p.universal = reg.UniversalFields()
	}
	out := values.Schema{
		Kind: src.Kind, Title: src.Title, Plural: src.Plural, Icon: src.Icon,
		SummaryField: src.SummaryField, DefaultColumns: append([]string(nil), src.DefaultColumns...),
	}
	if !found {
		out.Kind, out.Title, out.Plural = kind, kind, kind
	}
	place := p.engine.graph.spec(kind)
	out.Parent, out.Refs, out.Paths = place.Parent, place.Refs, place.Paths
	own := map[string]bool{}
	for _, f := range src.Fields {
		own[f.Name] = true
		out.Fields = append(out.Fields, fieldDef(src, f, f.Name, f.Name))
	}
	for _, f := range p.universal {
		name := f.Name
		if own[name] {
			name = universalPrefix + name
		}
		out.Fields = append(out.Fields, fieldDef(src, f, name, data.UniversalFieldTitle(f.Name)))
	}
	if found {
		p.schemas[kind] = out
	}
	return out, found
}

// fieldDef is the values.Field definition of spec under name.
func fieldDef(schema data.Schema, spec data.FieldSpec, name, label string) values.Field {
	def := values.Field{Name: name, Label: label, Kind: fieldKind(spec), Choices: choices(schema, spec)}
	if len(spec.RefKinds) > 0 && spec.Type == core.ParamRef {
		def.RefKind = spec.RefKinds[0]
	}
	return def
}

// kindsByType maps a stored parameter type to its field kind; a type not
// listed is text.
var kindsByType = map[core.ParamType]values.FieldKind{
	core.ParamBool:  values.FieldBool,
	core.ParamRef:   values.FieldRef,
	core.ParamInt:   values.FieldNumber,
	core.ParamFloat: values.FieldNumber,
	core.ParamList:  values.FieldList,
}

func fieldKind(spec data.FieldSpec) values.FieldKind {
	if len(spec.Enum) > 0 {
		return values.FieldChoice
	}
	if spec.ShowFormat == data.ShowFormatTime {
		return values.FieldTime
	}
	if kind, ok := kindsByType[spec.Type]; ok {
		return kind
	}
	return values.FieldText
}

// choices are spec's declared values, each with the label and tone its
// status column gives it.
func choices(schema data.Schema, spec data.FieldSpec) []values.ChoiceOption {
	if len(spec.Enum) == 0 {
		return nil
	}
	col, _ := schema.StatusColumn(spec.Name)
	out := make([]values.ChoiceOption, len(spec.Enum))
	for i, name := range spec.Enum {
		out[i] = values.ChoiceOption{Value: name, Label: name}
		if sv, ok := col.Value(name); ok {
			out[i].Tone = sv.Tone
			if sv.Label != "" {
				out[i].Label = sv.Label
			}
		}
	}
	return out
}
