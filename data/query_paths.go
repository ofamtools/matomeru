package data

import (
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/query"
)

// Dotted paths: "about.priority" is the priority of the records rec reaches
// through about (a reference field or a relation kind), "parent.parent.title"
// two hops up. Each segment but the last is a hop; a path longer than the
// query's depth (query_search.json pathDepth, or SearchOptions.PathDepth)
// reads empty. A record already reached on the walk is not walked again, so
// a cycle ends.

// pathSegments splits a dotted name; ok is false when a segment is empty.
func pathSegments(name string) ([]string, bool) {
	segs := strings.Split(name, ".")
	return segs, !slices.Contains(segs, "")
}

// pathValue is the value of the last segment of path on every record the
// earlier segments reach from rec, joined: all their texts, and the number
// and time of the first that has one. A multi-valued result reads as how
// many values it has.
func (q *recordQuery) pathValue(rec Record, path string) query.Value {
	segs, ok := pathSegments(path)
	if !ok || len(segs)-1 > q.depth {
		return query.Value{}
	}
	return q.joinValues(q.walk(rec, segs[:len(segs)-1]), segs[len(segs)-1])
}

// walk follows hops from rec, never reaching a record twice.
func (q *recordQuery) walk(rec Record, hops []string) []Record {
	level := []Record{rec}
	seen := map[core.Ref]bool{rec.Ref(): true}
	for _, seg := range hops {
		var next []Record
		for _, r := range level {
			for _, ref := range q.refsOf(r, seg) {
				if seen[ref] {
					continue
				}
				seen[ref] = true
				if target, found := q.record(ref); found {
					next = append(next, target)
				}
			}
		}
		level = next
	}
	return level
}

// joinValues is property last of every record of level, as one value.
func (q *recordQuery) joinValues(level []Record, last string) query.Value {
	var out valueBuilder
	for _, r := range level {
		var universal map[string]any
		v := q.value(r, last, &universal)
		for _, t := range v.Texts {
			out.addText(t)
		}
		switch {
		case v.HasNum && !out.hasNum:
			out.num, out.hasNum = v.Num, true
		case !v.Time.IsZero() && out.at.IsZero():
			out.at = v.Time
		}
	}
	return out.value()
}

// refsOf is every record rec points at through name: the references its own
// field holds (one, or a list) and the other ends of its relations of that
// kind.
func (q *recordQuery) refsOf(rec Record, name string) []core.Ref {
	var out []core.Ref
	if v, ok := rec.Value(name); ok {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				if ref, isRef := AsRef(e); isRef {
					out = append(out, ref)
				}
			}
		default:
			if ref, isRef := AsRef(x); isRef {
				out = append(out, ref)
			}
		}
	}
	if name == QueryRootField {
		if root, ok := q.root(rec); ok {
			out = append(out, root)
		}
	}
	return compactRefs(append(out, q.related(rec, name)...))
}

// record is the record ref names, loaded on first ask (prefetch loads in
// batches first, so this is the fallback for a target it did not foresee).
func (q *recordQuery) record(ref core.Ref) (Record, bool) {
	if rec, ok := q.records[ref]; ok {
		return rec, true
	}
	if q.missing[ref] {
		return Record{}, false
	}
	q.load([]core.Ref{ref})
	rec, ok := q.records[ref]
	return rec, ok
}

// load reads the records refs name that are not loaded yet, in one batch per
// kind (Store.ResolveRefs: stored and served).
func (q *recordQuery) load(refs []core.Ref) {
	var want []core.Ref
	for _, ref := range refs {
		if _, ok := q.records[ref]; !ok && !q.missing[ref] {
			want = append(want, ref)
		}
	}
	if len(want) == 0 {
		return
	}
	got := q.s.ResolveRefs(want)
	for _, ref := range want {
		if rec, ok := got[ref]; ok {
			q.records[ref] = rec
		} else {
			q.missing[ref] = true
		}
	}
}

// prefetch loads, level by level, every record the named properties and
// paths reach from recs, so titles and path values read from memory.
func (q *recordQuery) prefetch(recs []Record, names []string) {
	for _, r := range recs {
		q.records[r.Ref()] = r
	}
	for _, name := range names {
		segs, ok := pathSegments(name)
		if !ok {
			continue
		}
		level := recs
		for i, seg := range segs {
			if i > q.depth {
				break
			}
			var refs []core.Ref
			for _, r := range level {
				refs = append(refs, q.refsOf(r, seg)...)
			}
			refs = compactRefs(refs)
			q.load(refs)
			level = level[:0:0]
			for _, ref := range refs {
				if rec, found := q.records[ref]; found {
					level = append(level, rec)
				}
			}
		}
	}
}

// root is rec's top ancestor through its noun's hierarchy parent field, or
// false for a noun with no hierarchy. A loop of parents ends at the record
// where it closes.
func (q *recordQuery) root(rec Record) (core.Ref, bool) {
	h := q.reg.schemaOrBare(rec.Kind).EffectiveHierarchy()
	if h == nil || h.ParentField == "" {
		return core.Ref{}, false
	}
	cur, seen := rec, map[core.Ref]bool{rec.Ref(): true}
	for {
		parent, ok := cur.RefField(h.ParentField)
		if !ok || seen[parent] {
			return cur.Ref(), true
		}
		seen[parent] = true
		next, found := q.record(parent)
		if !found {
			return parent, true
		}
		cur = next
	}
}
