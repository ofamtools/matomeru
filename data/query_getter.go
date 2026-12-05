package data

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/query"
)

// The record getter answers ochazuke query values for records of any noun,
// so one compiled query runs over records of many kinds at once. Every
// property reads the same way, whatever stores it:
//
//   - a field the record carries (declared by its schema or not), with its
//     local override laid over it;
//   - a property every record has (universal_fields.json: id, recordKind,
//     star, archive, pin, mark, snooze, the times, the revision), and the
//     names query_search.json aliases to one ("kind");
//   - a relation, by relation kind: the other ends of the record's relations
//     of that kind, in the directions its schema declares (both when the
//     schema declares none), as "kind:id", the id and the target's title;
//   - a dotted path ("about.priority"), which walks references and relations
//     to the related records and reads the rest of the path on them
//     (query_paths.go).
//
// A field the record's schema declares wins over a universal property of the
// same name (Registry.PropertySpec reads them in that order). A name the
// record has nothing for is empty, so a clause on a field one noun lacks does
// not match it and is never an error.
//
// A multi-valued property (a list, a relation) reads as a number too: how
// many values it has, so "about>3" compares counts.
type recordQuery struct {
	s       *Store
	reg     *Registry
	pres    *PresentationRegistry
	depth   int
	aliases map[string]string

	records   map[core.Ref]Record // loaded targets of references and relations
	missing   map[core.Ref]bool   // asked for and not found
	relations map[string]relationIndex
	statuses  map[string]map[core.Ref]bool // workspace status field -> refs it is on for
	served    map[string]bool              // kinds a record source serves
	dirs      map[string]map[string]string // noun -> relation kind -> direction
	// labels makes a reference read as one label (its target's title, else
	// its ID), the value a group row shows; a query reads every form
	// (kind:id, id, title) so a clause matches any of them.
	labels bool
}

// relationIndex is every relation of one kind, by each end.
type relationIndex struct {
	out map[core.Ref][]core.Ref // from -> to
	in  map[core.Ref][]core.Ref // to -> from
}

func newRecordQuery(s *Store, depth int, aliases map[string]string) *recordQuery {
	return &recordQuery{
		s: s, reg: s.reg, pres: s.Presentations(), depth: depth, aliases: aliases,
		records: map[core.Ref]Record{}, missing: map[core.Ref]bool{},
		relations: map[string]relationIndex{}, served: map[string]bool{},
		dirs: map[string]map[string]string{},
	}
}

// Getter is rec's query.Getter: query.AnyField answers every property the
// record holds (anyValue), a dotted name walks a path, any other name is
// that property.
func (q *recordQuery) Getter(rec Record) query.Getter {
	var universal map[string]any
	return func(field string) query.Value {
		switch {
		case field == query.AnyField:
			return q.anyValue(rec)
		case strings.Contains(field, ".") && !q.holds(rec, field):
			return q.pathValue(rec, field)
		}
		return q.value(rec, field, &universal)
	}
}

// holds reports whether rec carries a field of exactly this name.
func (q *recordQuery) holds(rec Record, name string) bool {
	v, ok := rec.Value(name)
	return ok && v != nil
}

// value is rec's property name: its own field, else the universal property
// the name (or its alias) names, joined by the other ends of its relations of
// that kind. universal caches rec's universal values between calls.
func (q *recordQuery) value(rec Record, name string, universal *map[string]any) query.Value {
	var b valueBuilder
	switch {
	case q.holds(rec, name) && (q.declares(rec.Kind, name) || !q.isUniversal(name)):
		own, _ := rec.Value(name)
		q.addAny(&b, own)
	case q.isUniversal(name):
		if *universal == nil {
			*universal = UniversalValues(rec, q.statusesOf(rec.Ref()))
		}
		q.addUniversal(&b, q.universalName(name), (*universal)[q.universalName(name)])
	}
	if name == QueryRootField {
		if root, ok := q.root(rec); ok {
			b.addRef(q, root)
		}
	}
	for _, ref := range q.related(rec, name) {
		b.multi = true
		b.count++
		b.addRef(q, ref)
	}
	return b.value()
}

// anyValue is every property text rec holds: its id and kind, each of its
// fields (local overrides laid over), and every universal property. The
// other ends of references and relations (their titles) are read through
// clauses (tag:x, task:auth, about.title~y), so a record matches plain
// words by what it holds itself.
func (q *recordQuery) anyValue(rec Record) query.Value {
	b := valueBuilder{ownOnly: true}
	b.addText(rec.ID)
	b.addText(rec.Kind)
	merged := rec.MergedFields()
	names := make([]string, 0, len(merged))
	for name := range merged {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		q.addAny(&b, merged[name])
	}
	for name, v := range UniversalValues(rec, q.statusesOf(rec.Ref())) {
		if !q.holds(rec, name) {
			q.addUniversal(&b, name, v)
		}
	}
	return query.Value{Texts: b.texts}
}

// declares reports whether kind's schema declares the field name.
func (q *recordQuery) declares(kind, name string) bool {
	schema, ok := q.reg.Get(kind)
	return ok && slices.ContainsFunc(schema.Fields, func(f FieldSpec) bool { return f.Name == name })
}

// universalName is the universal property name means: itself, or what
// query_search.json aliases it to.
func (q *recordQuery) universalName(name string) string {
	if to, ok := q.aliases[name]; ok {
		return to
	}
	return name
}

func (q *recordQuery) isUniversal(name string) bool { return IsUniversalField(q.universalName(name)) }

// addUniversal adds a universal property's value: a time property as a time.
func (q *recordQuery) addUniversal(b *valueBuilder, name string, v any) {
	if f, ok := universalFieldNamed(name); ok && f.isTime() {
		if t, err := time.Parse(TimeFormat, Text(v)); err == nil {
			b.addTime(t)
		}
		return
	}
	q.addAny(b, v)
}

// addAny adds one stored value: a list element by element (a multi-valued
// property), a reference as its kind:id, id and title, a scalar as its text
// with its number or time.
func (q *recordQuery) addAny(b *valueBuilder, v any) {
	switch x := v.(type) {
	case nil:
	case []any:
		b.multi = true
		for _, e := range x {
			b.count++
			q.addElement(b, e)
		}
	case []string:
		b.multi = true
		for _, e := range x {
			b.count++
			b.addText(e)
		}
	default:
		if ref, ok := AsRef(x); ok {
			b.addRef(q, ref)
			return
		}
		b.addScalar(x)
	}
}

func (q *recordQuery) addElement(b *valueBuilder, e any) {
	if ref, ok := AsRef(e); ok {
		b.addRef(q, ref)
		return
	}
	b.addText(Text(e))
}

// title is the title of the record ref names (its presentation's title
// fields), or "" when there is none.
func (q *recordQuery) title(ref core.Ref) string {
	rec, ok := q.record(ref)
	if !ok {
		return ""
	}
	return RecordTitle(rec, q.reg, q.pres)
}

// RecordTitle is rec's title as its noun presents it: the first of its
// presentation's title fields that has text, unclipped.
func RecordTitle(rec Record, reg *Registry, pres *PresentationRegistry) string {
	if pres == nil {
		pres = defaultPresentations()
	}
	if reg == nil {
		reg = NewRegistry()
	}
	return firstFieldText(rec, pres.Spec(reg.schemaOrBare(rec.Kind), FormDetail).TitleFields)
}

// valueBuilder collects one property's texts, number and time.
type valueBuilder struct {
	texts  []string
	num    float64
	hasNum bool
	at     time.Time
	multi  bool
	count  int
	// ownOnly leaves out a reference's title: only what the record holds.
	ownOnly bool
}

func (b *valueBuilder) addText(s string) {
	if s = strings.TrimSpace(s); s != "" && !slices.Contains(b.texts, s) {
		b.texts = append(b.texts, s)
	}
}

func (b *valueBuilder) addTime(t time.Time) {
	if t.IsZero() {
		return
	}
	b.addText(t.UTC().Format(TimeFormat))
	b.addText(t.UTC().Format(query.DateLayout))
	if b.at.IsZero() {
		b.at = t
	}
}

func (b *valueBuilder) addRef(q *recordQuery, ref core.Ref) {
	if q.labels {
		b.addText(cmp.Or(q.title(ref), ref.ID))
		return
	}
	b.addText(RefText(ref))
	b.addText(ref.ID)
	if !b.ownOnly {
		b.addText(q.title(ref))
	}
}

// addScalar adds a scalar's text, and its number or time when it reads as one.
func (b *valueBuilder) addScalar(x any) {
	s := strings.TrimSpace(Text(x))
	b.addText(s)
	if n, ok := number(x); ok {
		b.num, b.hasNum = n, true
		return
	}
	if str, ok := x.(string); ok {
		if n, err := strconv.ParseFloat(strings.TrimSpace(str), 64); err == nil {
			b.num, b.hasNum = n, true
		} else if t, ok := scalarTime(str); ok && b.at.IsZero() {
			b.at = t
		}
	}
}

// scalarTime reads a stored text as a time when it is written as one.
func scalarTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) < len(query.DateLayout) || s[4] != '-' {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, query.DateLayout} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func (b valueBuilder) value() query.Value {
	v := query.Value{Texts: b.texts, Num: b.num, HasNum: b.hasNum, Time: b.at}
	if b.multi {
		v.Num, v.HasNum = float64(b.count), true
	}
	if len(v.Texts) == 0 {
		return query.Value{}
	}
	return v
}

// related is the other ends of rec's relations of kind relKind, in the
// directions rec's schema declares for it (both when it declares none),
// stored and served.
func (q *recordQuery) related(rec Record, relKind string) []core.Ref {
	if relKind == "" || q.isUniversal(relKind) {
		return nil
	}
	idx := q.relationIndex(relKind)
	ref := rec.Ref()
	dir := q.direction(rec.Kind, relKind)
	var out []core.Ref
	if dir != DirectionIncoming {
		out = append(out, idx.out[ref]...)
	}
	if dir != DirectionOutgoing {
		out = append(out, idx.in[ref]...)
	}
	if q.served[rec.Kind] {
		rd := map[string]RelationDir{DirectionOutgoing: Outgoing, DirectionIncoming: Incoming}[dir]
		if dir == DirectionBoth {
			rd = Both
		}
		for _, rel := range q.s.servedRelations(ref, relKind, rd) {
			out = append(out, rel.Other(ref))
		}
	}
	return compactRefs(out)
}

func compactRefs(refs []core.Ref) []core.Ref {
	seen := make(map[core.Ref]bool, len(refs))
	out := refs[:0]
	for _, r := range refs {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

// relationIndex reads every relation of kind once.
func (q *recordQuery) relationIndex(kind string) relationIndex {
	if idx, ok := q.relations[kind]; ok {
		return idx
	}
	idx := relationIndex{out: map[core.Ref][]core.Ref{}, in: map[core.Ref][]core.Ref{}}
	rels, err := q.s.RelationsOfKinds(kind)
	if err == nil {
		for _, r := range rels {
			idx.out[r.From] = append(idx.out[r.From], r.To)
			idx.in[r.To] = append(idx.in[r.To], r.From)
		}
	}
	q.relations[kind] = idx
	return idx
}

// direction is how kind's schema declares relKind: outgoing, incoming, or
// both (declared both ways, declared "both", or not declared at all).
func (q *recordQuery) direction(kind, relKind string) string {
	m, ok := q.dirs[kind]
	if !ok {
		m = map[string]string{}
		if schema, found := q.reg.Get(kind); found {
			for _, r := range schema.Relations {
				d := cmpOr(r.Direction, DirectionOutgoing)
				if have, dup := m[r.Kind]; dup && have != d {
					d = DirectionBoth
				}
				m[r.Kind] = d
			}
		}
		q.dirs[kind] = m
	}
	if d, ok := m[relKind]; ok {
		return d
	}
	return DirectionBoth
}

// statusesOf is ref's workspace statuses (pin, mark), read for every record
// in one relation read on first use.
func (q *recordQuery) statusesOf(ref core.Ref) map[string]any {
	if q.statuses == nil {
		q.statuses = map[string]map[core.Ref]bool{}
		for _, st := range WorkspaceStatuses {
			on := map[core.Ref]bool{}
			for to, froms := range q.relationIndex(st.Rel).in {
				if slices.Contains(froms, WorkspaceRef) {
					on[to] = true
				}
			}
			q.statuses[st.Field] = on
		}
	}
	out := make(map[string]any, len(WorkspaceStatuses))
	for _, st := range WorkspaceStatuses {
		out[st.Field] = st.Off
		if q.statuses[st.Field][ref] {
			out[st.Field] = st.On
		}
	}
	return out
}
