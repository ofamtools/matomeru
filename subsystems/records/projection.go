package records

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext/sqlite"
	"ofam.dev/matomeru/subsystems/caching"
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
	owner     *engine
	store     *sqlite.Store
	graph     *hierarchy
	schemas   map[string]values.Schema
	universal []data.FieldSpec
	statuses  StatusCache
}

func (e *engine) projector() *projector {
	return &projector{
		owner: e, store: e.store, graph: e.graph, schemas: map[string]values.Schema{},
		statuses: newStatusCache(e.store),
	}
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
	for name, v := range data.UniversalValues(rec, p.statuses.For(rec.Ref())) {
		if _, own := raw[name]; own {
			name = universalPrefix + name
		}
		raw[name] = v
	}
	return values.NewRecord(valueRef(rec.Ref()), schema, raw, p.owner, p.owner)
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

// StatusCache loads each workspace status holder set at most once for a
// projection. Each read creates a fresh cache so subsequent reads see writes.
type StatusCache struct {
	store *sqlite.Store
	cache *caching.Caching
}

func newStatusCache(store *sqlite.Store) StatusCache {
	return StatusCache{store: store, cache: caching.New(caching.Policy{})}
}

// For returns the workspace statuses of ref by property name.
func (s StatusCache) For(ref core.Ref) map[string]any {
	out := map[string]any{}
	for _, st := range data.WorkspaceStatuses {
		out[st.Field] = st.Off
		if s.holders(st.Rel)[ref] {
			out[st.Field] = st.On
		}
	}
	return out
}

func (s StatusCache) holders(rel string) map[core.Ref]bool {
	if holders, ok := s.cache.Get(rel); ok {
		return holders.(map[core.Ref]bool)
	}
	holders := s.loadHolders(rel)
	s.cache.Put(rel, holders)
	return holders
}

func (s StatusCache) loadHolders(rel string) map[core.Ref]bool {
	out := map[core.Ref]bool{}
	rels, err := s.store.Related(data.WorkspaceRef, rel, data.Outgoing)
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
	out, src, found := p.baseSchema(kind)
	out.Fields = p.mergeFields(src)
	if found {
		p.schemas[kind] = out
	}
	return out, found
}

func (p *projector) baseSchema(kind string) (values.Schema, data.Schema, bool) {
	src, found := p.store.Registry().Get(kind)
	place := p.graph.spec(kind)
	out := values.Schema{
		Kind: src.Kind, Title: src.Title, Plural: src.Plural, Icon: src.Icon,
		SummaryField: src.SummaryField, DefaultColumns: append([]string(nil), src.DefaultColumns...),
		Parent: place.Parent, Refs: place.Refs, Paths: place.Paths,
	}
	if !found {
		out.Kind, out.Title, out.Plural = kind, kind, kind
	}
	return out, src, found
}

func (p *projector) mergeFields(src data.Schema) []values.Field {
	if p.universal == nil {
		p.universal = p.store.Registry().UniversalFields()
	}
	var fields []values.Field
	own := map[string]bool{}
	for _, f := range src.Fields {
		own[f.Name] = true
		fields = append(fields, fieldDef(src, f, f.Name, f.Name))
	}
	for _, f := range p.universal {
		name := f.Name
		if own[name] {
			name = universalPrefix + name
		}
		fields = append(fields, fieldDef(src, f, name, data.UniversalFieldTitle(f.Name)))
	}
	return fields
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
