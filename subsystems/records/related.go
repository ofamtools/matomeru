package records

import (
	"fmt"
	"slices"
	"sort"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext/sqlite"
	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// Related returns the records one hop from from that hop names. A hop is a
// noun kind or an edge name, and three kinds of edge are walked, in order:
//
//   - graph relations in both directions, where the other end's kind or the
//     relation's kind is hop;
//   - from's own reference fields, where the field's name or the kind it
//     points at is hop;
//   - reference fields of hop's records that point at from.
//
// Each record is returned once, archived ones included (their
// archiveStatus says so).
func (e *engine) Related(from values.Ref, hop string) ([]values.Record, error) {
	at := coreRef(from)
	walk := relatedWalk{engine: e, at: at, hop: hop, seen: map[core.Ref]bool{at: true}}
	for _, step := range []func() error{walk.relations, walk.ownRefs, walk.referrers} {
		if err := step(); err != nil {
			return nil, fmt.Errorf("records: related %s %s: %w", from, hop, err)
		}
	}
	return e.projector().records(walk.found), nil
}

// relatedWalk gathers the records of one Related call.
type relatedWalk struct {
	engine *engine
	at     core.Ref
	hop    string
	seen   map[core.Ref]bool
	found  []data.Record
}

// add loads ref as it is now and keeps it; an end that is no record (a
// tag, the workspace) is left out.
func (w *relatedWalk) add(ref core.Ref) error {
	if w.seen[ref] {
		return nil
	}
	w.seen[ref] = true
	rec, err := w.engine.store.GetCurrent(ref)
	if notFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	w.found = append(w.found, *rec)
	return nil
}

func (w *relatedWalk) relations() error {
	rels, err := w.engine.store.Related(w.at, "", data.Both)
	if err != nil {
		return err
	}
	for _, rel := range rels {
		other := rel.Other(w.at)
		if other.Kind != w.hop && rel.Kind != w.hop {
			continue
		}
		if err := w.add(other); err != nil {
			return err
		}
	}
	return nil
}

func (w *relatedWalk) ownRefs() error {
	rec, err := w.engine.store.GetCurrent(w.at)
	if notFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	fields := rec.MergedFields()
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		target, ok := data.AsRef(fields[name])
		if !ok || (target.Kind != w.hop && name != w.hop) {
			continue
		}
		if err := w.add(target); err != nil {
			return err
		}
	}
	return nil
}

func (w *relatedWalk) referrers() error {
	schema, _ := w.engine.store.Registry().Get(w.hop)
	kindFieldQueried := false
	for _, field := range schema.Fields {
		if field.Type != core.ParamRef || (len(field.RefKinds) > 0 && !slices.Contains(field.RefKinds, w.at.Kind)) {
			continue
		}
		if err := w.referrersIn(field.Name); err != nil {
			return err
		}
		kindFieldQueried = kindFieldQueried || field.Name == w.at.Kind
	}
	// Kind-named reference properties can be supplied on records as extra data.
	if !kindFieldQueried {
		return w.referrersIn(w.at.Kind)
	}
	return nil
}

func (w *relatedWalk) referrersIn(field string) error {
	res, err := w.engine.store.QueryCurrent(sqlite.Query{Kind: w.hop, Parent: &w.at, ParentField: field, IncludeArchived: true})
	if err != nil {
		return err
	}
	for _, rec := range res.Items {
		if !w.seen[rec.Ref()] {
			w.seen[rec.Ref()] = true
			w.found = append(w.found, rec)
		}
	}
	return nil
}
