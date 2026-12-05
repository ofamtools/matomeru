package data

import (
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/query"
)

// QueryRootField is the derived field every hierarchical noun answers: the
// record's top ancestor through its hierarchy's parent field (for a task,
// its project), as a reference.
const QueryRootField = "root"

// QueryFieldSet is the one schema → field set loop: every field Filter,
// Group and Sort offer for a noun, in stable order. It is SchemaFieldDefs
// (id, kind, schema fields, the record envelope), then the hierarchy's
// parent field when the schema does not declare it, then one multi-valued
// reference field per declared relation (named by the relation kind: tag,
// claim, about, ...), then the derived root for a hierarchical noun. A name
// already in the list is not added twice.
func QueryFieldSet(s Schema) []QueryFieldDef {
	defs := SchemaFieldDefs(s)
	has := map[string]bool{}
	for _, fd := range defs {
		has[fd.Name] = true
	}
	add := func(fd QueryFieldDef) {
		if fd.Name != "" && !has[fd.Name] {
			has[fd.Name] = true
			defs = append(defs, fd)
		}
	}
	h := s.EffectiveHierarchy()
	if h != nil && h.ParentField != "" {
		add(QueryFieldDef{Name: h.ParentField, Label: h.ParentField, Type: string(core.ParamRef)})
	}
	for _, r := range s.Relations {
		add(QueryFieldDef{Name: r.Kind, Label: cmpOr(r.Title, r.Kind), Type: string(core.ParamRef), Multi: true})
	}
	if h != nil && h.ParentField != "" {
		add(QueryFieldDef{Name: QueryRootField, Label: QueryRootField, Type: string(core.ParamRef)})
	}
	return defs
}

// isRefDef reports whether fd holds references (kind:id texts).
func isRefDef(fd QueryFieldDef) bool { return fd.Type == string(core.ParamRef) }

// QueryExtras are the values a field set reads beyond a record's own
// fields: the other end of each relation by relation kind, and the root.
// Both are keyed by record ID.
type QueryExtras struct {
	Relations map[string]map[string][]string
	Root      map[string]string
}

// QueryExtrasFor reads the relation and root values of records of schema s:
// one relation read for every declared relation kind, and the root from the
// records' parent references (a record whose parent is not among records is
// its own root).
func (st *Store) QueryExtrasFor(s Schema, records []Record) QueryExtras {
	return QueryExtras{Relations: st.relationValues(s, records), Root: queryRoots(s, records)}
}

// queryRoots maps each record to its top ancestor through the hierarchy's
// parent field, as kind:id (empty for a noun with no hierarchy).
func queryRoots(s Schema, records []Record) map[string]string {
	out := map[string]string{}
	h := s.EffectiveHierarchy()
	if h == nil || h.ParentField == "" {
		return out
	}
	parent := make(map[string]string, len(records))
	for _, rec := range records {
		if ref, ok := AsRef(rec.Fields[h.ParentField]); ok && ref.ID != "" {
			parent[rec.ID] = ref.ID
		}
	}
	for _, rec := range records {
		out[rec.ID] = RefText(core.Ref{Kind: rec.Kind, ID: topAncestor(rec.ID, parent)})
	}
	return out
}

// topAncestor follows parent from id to the top, stopping on a cycle.
func topAncestor(id string, parent map[string]string) string {
	seen := map[string]bool{}
	for {
		p, ok := parent[id]
		if !ok || seen[p] {
			return id
		}
		seen[id] = true
		id = p
	}
}

// relationDirections maps each relation kind s declares to its direction
// (outgoing when unset), in declaration order.
func relationDirections(s Schema) ([]string, map[string]string) {
	dirs := map[string]string{}
	var kinds []string
	for _, r := range s.Relations {
		dir := cmpOr(r.Direction, "outgoing")
		prev, dup := dirs[r.Kind]
		switch {
		case !dup:
			kinds = append(kinds, r.Kind)
		case prev != dir:
			dir = "both" // declared both ways (note "about" and "Notes"): read both ends
		}
		dirs[r.Kind] = dir
	}
	return kinds, dirs
}

// relationValues maps each record to the other ends of its declared
// relations, by relation kind, as kind:id; one relation read.
func (st *Store) relationValues(s Schema, records []Record) map[string]map[string][]string {
	out := map[string]map[string][]string{}
	if st == nil || len(s.Relations) == 0 || len(records) == 0 {
		return out
	}
	kinds, dirs := relationDirections(s)
	rels, err := st.RelationsOfKinds(kinds...)
	if err != nil {
		return out
	}
	ids := make(map[core.Ref]bool, len(records))
	for _, rec := range records {
		ids[core.Ref{Kind: rec.Kind, ID: rec.ID}] = true
	}
	for _, r := range rels {
		dir := dirs[r.Kind]
		if dir != "incoming" && ids[r.From] {
			addRelationValue(out, r.From.ID, r.Kind, r.To)
		}
		if dir != "outgoing" && ids[r.To] {
			addRelationValue(out, r.To.ID, r.Kind, r.From)
		}
	}
	return out
}

func addRelationValue(out map[string]map[string][]string, id, kind string, other core.Ref) {
	m := out[id]
	if m == nil {
		m = map[string][]string{}
		out[id] = m
	}
	if t := RefText(other); !slices.Contains(m[kind], t) {
		m[kind] = append(m[kind], t)
	}
}

// WithQueryExtras returns copies of records whose Fields also hold their
// relation values (a list of kind:id per relation kind) and their root, so
// every reader of a record's fields (RecordFieldTexts, clause matching,
// value options, labels) answers the whole field set. A record's own field
// of the same name wins.
func WithQueryExtras(records []Record, ex QueryExtras) []Record {
	out := make([]Record, len(records))
	for i, rec := range records {
		fields := make(map[string]any, len(rec.Fields)+4)
		for kind, vals := range ex.Relations[rec.ID] {
			fields[kind] = slices.Clone(vals)
		}
		if root, ok := ex.Root[rec.ID]; ok {
			fields[QueryRootField] = root
		}
		for k, v := range rec.Fields {
			fields[k] = v
		}
		rec.Fields = fields
		out[i] = rec
	}
	return out
}

// RecordFieldTexts is RecordFieldText for a field that may hold a list:
// each non-blank element, or the one value. Empty means no value.
func RecordFieldTexts(rec Record, field string) []string {
	var items []any
	switch v := rec.Fields[field].(type) {
	case []string:
		for _, x := range v {
			items = append(items, x)
		}
	case []any:
		items = v
	default:
		if t := RecordFieldText(rec, field); t != "" {
			return []string{t}
		}
		return nil
	}
	var out []string
	for _, x := range items {
		if t := strings.TrimSpace(fieldItemText(x)); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// fieldItemText is one list element's text (a reference as kind:id).
func fieldItemText(x any) string {
	if ref, ok := AsRef(x); ok {
		return RefText(ref)
	}
	return Text(x)
}

// QueryFieldValues are rec's values for every field of defs, as a tree
// node's or picker item's Fields: a list for a multi-valued field, else the
// text (absent when empty).
func QueryFieldValues(rec Record, defs []QueryFieldDef) map[string]any {
	out := make(map[string]any, len(defs))
	for _, fd := range defs {
		texts := RecordFieldTexts(rec, fd.Name)
		switch {
		case len(texts) == 0:
		case fd.Multi || len(texts) > 1:
			out[fd.Name] = texts
		default:
			out[fd.Name] = texts[0]
		}
	}
	return out
}

// libraryTypes are the field types ochazuke's query types.json knows that
// a schema type can name directly.
var libraryTypes = map[string]bool{"string": true, "text": true, "enum": true, "bool": true, "int": true, "float": true, "time": true, "path": true, "duration": true}

// LibraryFieldDefs turns defs into ochazuke query field definitions for
// records: a field with options is an enum (bool stays bool); a reference
// field is ref (refs when multi-valued) with one option per value records
// hold, labelled by label; a type ochazuke knows passes through; anything
// else is a string. Substring is kept as the field's match override.
func LibraryFieldDefs(defs []QueryFieldDef, records []Record, label func(field, value string) string) []query.FieldDef {
	out := make([]query.FieldDef, 0, len(defs))
	for _, fd := range defs {
		lf := query.FieldDef{Name: fd.Name, Label: fd.Label, Multi: fd.Multi}
		switch {
		case isRefDef(fd):
			lf.Type = "ref"
			if fd.Multi {
				lf.Type = "refs"
			}
			lf.Options = refOptions(fd.Name, records, label)
		case fd.Type == string(core.ParamBool):
			lf.Type = "bool"
		case len(fd.Options) > 0:
			lf.Type = "enum"
			for _, o := range fd.Options {
				lf.Options = append(lf.Options, query.Option{Value: o})
			}
		case libraryTypes[fd.Type]:
			lf.Type = fd.Type
		default:
			lf.Type = "string"
		}
		if fd.Substring {
			lf.Substring = query.Bool(true)
		}
		out = append(out, lf)
	}
	return out
}

func refOptions(field string, records []Record, label func(field, value string) string) []query.Option {
	var out []query.Option
	seen := map[string]bool{}
	for _, rec := range records {
		for _, v := range RecordFieldTexts(rec, field) {
			if seen[v] {
				continue
			}
			seen[v] = true
			o := query.Option{Value: v}
			if label != nil {
				if l := label(field, v); l != "" && l != v {
					o.Label = l
				}
			}
			out = append(out, o)
		}
	}
	return out
}

// Library is q as an ochazuke query spec: the same clause tokens, every
// group level (field, direction and listed values) and its sort as the one
// sort key.
func (q QuerySpec) Library() query.Spec {
	var out query.Spec
	for _, tok := range q.Tokens {
		out.Tokens = append(out.Tokens, query.Token{
			Kind: query.TokenKind(tok.Kind), Field: tok.Field, Values: slices.Clone(tok.Values),
			All: tok.All, Invert: tok.Invert, Op: tok.Op,
		})
	}
	for _, g := range q.Groups {
		if g.Field != "" {
			out.Group = append(out.Group, query.Key{Field: g.Field, Dir: g.Dir, Values: slices.Clone(g.Values)})
		}
	}
	if q.SortBy != "" {
		out.Sort = []query.Key{{Field: q.SortBy, Dir: cmpOr(q.SortDir, query.DirAsc)}}
	}
	return out
}

// FilterWith returns the records that match when each also answers its
// extras (relations, root), in their given order and as given.
func (c CompiledQuery) FilterWith(recs []Record, ex QueryExtras) []Record {
	if c.match == nil {
		return recs
	}
	aug := WithQueryExtras(recs, ex)
	out := make([]Record, 0, len(recs))
	for i, rec := range aug {
		if c.match(rec) {
			out = append(out, recs[i])
		}
	}
	return out
}
