package data

import (
	"fmt"
	"strings"

	"ofam.dev/ochazuke/core"
)

// CollectionSpec makes each record of a noun a collection of other records
// (Schema.Collection). Relation names the outgoing relation whose rows are
// the members, in position order, so adding, removing, reordering and
// clearing members are the relation verbs. SourceField and
// SourceRelationField, when the noun names them and a record sets both,
// make that record's members another record's relation instead: the
// record's own Relation rows are read from, and written to, the source
// record's relation of that name. The built-in Pinned and Marked lists are
// the workspace's pinned and marked relations this way, so pinning a record
// adds it to Pinned and adding a record to Pinned pins it.
//
// QueryField, when the noun names it and a record sets it, makes that
// record's members the results of the query text it holds (SavedSearch):
// its Relation rows are the hits, read fresh, so a saved query is a
// collection every verb runs over and its Show page lists the results.
// QueryOptions names the fields that hold the query's options, by the
// option's name: kinds, includeArchived, project, sort, limit.
type CollectionSpec struct {
	Relation            string            `json:"relation"`
	SourceField         string            `json:"sourceField,omitempty"`
	SourceRelationField string            `json:"sourceRelationField,omitempty"`
	QueryField          string            `json:"queryField,omitempty"`
	QueryOptions        map[string]string `json:"queryOptions,omitempty"`
}

// CollectionOf returns the collection declaration of ref's noun.
func (s *Store) CollectionOf(ref core.Ref) (CollectionSpec, bool) {
	schema, ok := s.reg.Get(ref.Kind)
	if !ok || schema.Collection == nil || strings.TrimSpace(schema.Collection.Relation) == "" {
		return CollectionSpec{}, false
	}
	return *schema.Collection, true
}

// memberEdge is where the members of collection from are stored when kind
// is its member relation and from names a source (CollectionSpec): the
// source record and its relation. ok is false for every other relation,
// which is stored as it is named.
func (s *Store) memberEdge(from core.Ref, kind string) (core.Ref, string, bool) {
	spec, ok := s.CollectionOf(from)
	if !ok || kind != spec.Relation || spec.SourceField == "" || spec.SourceRelationField == "" {
		return core.Ref{}, "", false
	}
	rec, err := s.Get(from)
	if err != nil {
		return core.Ref{}, "", false
	}
	src, hasSrc := rec.RefField(spec.SourceField)
	rel := strings.TrimSpace(rec.Text(spec.SourceRelationField))
	if !hasSrc || rel == "" || (src == from && rel == kind) {
		return core.Ref{}, "", false
	}
	return src, rel, true
}

// storedEdge is where relations from -kind-> are stored: memberEdge's
// source for a sourced collection's member relation, else from and kind.
func (s *Store) storedEdge(from core.Ref, kind string) (core.Ref, string) {
	if src, srcKind, ok := s.memberEdge(from, kind); ok {
		return src, srcKind
	}
	return from, kind
}

// relatedVia reads the members of a sourced collection: the source's
// relations, each named as the collection's own (From the collection, Kind
// its member relation; ID, position and meta are the stored row's), so a
// reader and a writer of the collection see one relation either way.
func (s *Store) relatedVia(from core.Ref, kind string, src core.Ref, srcKind string) ([]Relation, error) {
	rels, err := relationsOf(s.db, src, srcKind, Outgoing)
	if err != nil {
		return nil, err
	}
	for i := range rels {
		rels[i].From, rels[i].Kind = from, kind
	}
	return rels, nil
}

// sourcedRelated is Related for the outgoing member relation of a sourced
// collection; ok is false for every other read.
func (s *Store) sourcedRelated(ref core.Ref, relKind string, dir RelationDir) ([]Relation, bool, error) {
	if dir != Outgoing {
		return nil, false, nil
	}
	if rels, ok, err := s.queryRelated(ref, relKind); ok {
		return rels, true, err
	}
	src, srcKind, ok := s.memberEdge(ref, relKind)
	if !ok {
		return nil, false, nil
	}
	rels, err := s.relatedVia(ref, relKind, src, srcKind)
	return rels, true, err
}

// sourcedMemberMatches are a sourced collection's members as relation
// matches of its own member relation (RecordRelationMatches), so its Show
// page lists them in its members section, in their order, and the section's
// keys move, add and remove them.
func (s *Store) sourcedMemberMatches(ref core.Ref) []RelationMatch {
	spec, ok := s.CollectionOf(ref)
	if !ok {
		return nil
	}
	rels, sourced, err := s.sourcedRelated(ref, spec.Relation, Outgoing)
	if !sourced || err != nil {
		return nil
	}
	out := make([]RelationMatch, 0, len(rels))
	for _, rel := range rels {
		out = append(out, RelationMatch{Kind: rel.Kind, Direction: Outgoing, Ref: rel.To, From: rel.From, To: rel.To, ID: rel.ID})
	}
	return out
}

// Members returns the members of collection ref in position order. depth
// 1 is the direct members: a member that is itself a collection is one
// member. A larger depth opens nested collections down to that many levels
// (their members take their place), and 0 opens every level. A collection
// reached twice (a cycle, or a list in two nested lists) is opened once,
// and a member reached twice is listed once. A ref that is no collection
// has no members.
func (s *Store) Members(ref core.Ref, depth int) ([]core.Ref, error) {
	var out []core.Ref
	seen := map[core.Ref]bool{}
	opened := map[core.Ref]bool{ref: true}
	var walk func(core.Ref, int) error
	walk = func(col core.Ref, level int) error {
		spec, ok := s.CollectionOf(col)
		if !ok {
			return nil
		}
		rels, err := s.Related(col, spec.Relation, Outgoing)
		if err != nil {
			return err
		}
		for _, rel := range rels {
			m := rel.To
			if _, nested := s.CollectionOf(m); nested && (depth <= 0 || level < depth) {
				if !opened[m] {
					opened[m] = true
					if err := walk(m, level+1); err != nil {
						return err
					}
				}
				continue
			}
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
		return nil
	}
	return out, walk(ref, 1)
}

// isRefList reports whether v is a list value (refs given one by one).
func isRefList(v any) bool {
	switch v.(type) {
	case []any, []string, []core.Ref:
		return true
	}
	return false
}

// ParseRefs reads the refs a value names: a ref ({kind, id}, core.Ref),
// "kind:id" text (several separated by commas or spaces), or a list of
// those.
func ParseRefs(v any) ([]core.Ref, error) {
	if ref, ok := AsRef(v); ok {
		return []core.Ref{ref}, nil
	}
	var items []any
	switch x := v.(type) {
	case []any:
		items = x
	case []string:
		for _, e := range x {
			items = append(items, e)
		}
	case []core.Ref:
		return x, nil
	default:
		return refsInText(Text(v))
	}
	var out []core.Ref
	for _, e := range items {
		refs, err := ParseRefs(e)
		if err != nil {
			return nil, err
		}
		out = append(out, refs...)
	}
	return out, nil
}

// refsInText reads "kind:id" words separated by commas or spaces.
func refsInText(text string) ([]core.Ref, error) {
	var out []core.Ref
	for _, word := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' }) {
		kind, id, ok := strings.Cut(word, ":")
		if !ok || kind == "" || id == "" {
			return nil, fmt.Errorf("data: %q is not a ref (want kind:id)", word)
		}
		out = append(out, core.Ref{Kind: kind, ID: id})
	}
	return out, nil
}

// OverRefs is what a verb's over argument runs on. One ref of a collection
// (a list), given alone and not in a JSON list, is its members (Members at
// depth); a JSON list of refs, or several, are those records as they are,
// a list among them included (so adding a list to another list adds the
// list), each once, in order.
func (s *Store) OverRefs(over any, depth int) ([]core.Ref, error) {
	refs, err := ParseRefs(over)
	if err != nil {
		return nil, err
	}
	if len(refs) == 1 && !isRefList(over) {
		if _, ok := s.CollectionOf(refs[0]); ok {
			return s.Members(refs[0], depth)
		}
	}
	out := make([]core.Ref, 0, len(refs))
	seen := map[core.Ref]bool{}
	for _, ref := range refs {
		if !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	return out, nil
}
