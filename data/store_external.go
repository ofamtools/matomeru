package data

import (
	"errors"
	"maps"

	"ofam.dev/ochazuke/core"
)

// ExternalReader reads the records of nouns a record source serves from
// outside the store: a config file (harnesses.json), an extension, a log, a
// registry. The app installs one (SetExternalReader). Show pages, reference
// chips and back-reference sections read a sourced kind through it, so they
// present what the source serves now, with the store's shadow (local
// overrides, star, archive, notes) laid over it, instead of the frozen copy
// of the fields the shadow took when it was made.
type ExternalReader interface {
	// ExternalRecords returns the records of kind that keep accepts (nil
	// keeps every one), each with its shadow laid over it, and whether the
	// reader holds kind's records. keep sees a record as its source served
	// it, so a large source is filtered before the store is read. false means
	// no source serves kind or it was not read yet: the store answers then.
	// It is called from any goroutine.
	ExternalRecords(kind string, keep func(Record) bool) ([]Record, bool)
}

// ExternalRelationReader is an ExternalReader that also serves relations: the
// ones a record source derives from what it serves (a noun declares its
// fields), never stored. The store lays them beside the stored relations of
// a ref whose kind a source serves, so Related, relation filters and Show
// page sections present them as any other relation. Writes (relate,
// unrelate) never see them.
type ExternalRelationReader interface {
	// ExternalRelations returns every served relation with ref at either
	// end. It is called from any goroutine.
	ExternalRelations(ref core.Ref) []Relation
}

// externalReaderBox holds the installed reader, so it can be swapped
// atomically while other goroutines read the store.
type externalReaderBox struct{ reader ExternalReader }

// SetExternalReader installs r. nil reads every kind from the store alone.
func (s *Store) SetExternalReader(r ExternalReader) {
	if r == nil {
		s.external.Store(nil)
		return
	}
	s.external.Store(&externalReaderBox{reader: r})
}

// externalRecords asks the installed reader for kind's records that keep
// accepts; false when there is no reader or it does not hold kind.
func (s *Store) externalRecords(kind string, keep func(Record) bool) ([]Record, bool) {
	box := s.external.Load()
	if box == nil || kind == "" {
		return nil, false
	}
	return box.reader.ExternalRecords(kind, keep)
}

// servedRelations returns the relations the installed reader serves on ref
// of relKind ("" for every kind) in dir.
func (s *Store) servedRelations(ref core.Ref, relKind string, dir RelationDir) []Relation {
	box := s.external.Load()
	if box == nil || ref.Kind == "" {
		return nil
	}
	rr, ok := box.reader.(ExternalRelationReader)
	if !ok {
		return nil
	}
	var out []Relation
	for _, rel := range rr.ExternalRelations(ref) {
		if relKind != "" && rel.Kind != relKind {
			continue
		}
		if (rel.From == ref && dir != Incoming) || (rel.To == ref && dir != Outgoing) {
			out = append(out, rel)
		}
	}
	return out
}

// servedRecords returns the records of kind with the given IDs that the
// reader holds, by ref; nil when it does not hold kind.
func (s *Store) servedRecords(kind string, ids []string) map[core.Ref]Record {
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	recs, ok := s.externalRecords(kind, func(r Record) bool { return want[r.ID] })
	if !ok {
		return nil
	}
	out := make(map[core.Ref]Record, len(recs))
	for _, rec := range recs {
		out[rec.Ref()] = rec
	}
	return out
}

// withSourceFields is what a Show page or a reference presents of a served
// record: the source owns its fields, the store's shadow owns the rest
// (overrides, star, archive, timestamps). Without a shadow it is the served
// record as the reader laid it out.
func withSourceFields(served Record, shadow *Record) Record {
	if shadow == nil {
		return served
	}
	rec := *shadow
	rec.Fields = served.Fields
	if len(served.Local) > 0 {
		local := maps.Clone(served.Local)
		maps.Copy(local, shadow.Local)
		rec.Local = local
	}
	return rec
}

// GetCurrent returns ref's record as it is now, for a Show page or a title:
// when a source serves ref's kind, its current record with the shadow laid
// over it (withSourceFields), else the stored record as Get returns it. A
// served record is found even when the store keeps no shadow of it, and a
// shadow is still found after its source dropped the record.
func (s *Store) GetCurrent(ref core.Ref) (*Record, error) {
	shadow, err := s.Get(ref)
	if served, ok := s.servedRecords(ref.Kind, []string{ref.ID})[ref]; ok {
		if err != nil && !errors.Is(err, ErrNotFound) {
			shadow = nil
		}
		rec := withSourceFields(served, shadow)
		return &rec, nil
	}
	return shadow, err
}

// servedReferrers returns the records of the served kind whose field points
// at target, and whether the reader holds kind. Local overrides of field
// decide as they do for a stored record; archived records are left out
// unless includeArchived.
func (s *Store) servedReferrers(kind, field string, target core.Ref, includeArchived bool) ([]Record, bool) {
	local, err := loadLocal(s.db, kind, "")
	if err != nil {
		local = nil
	}
	recs, ok := s.externalRecords(kind, func(r Record) bool {
		if over := local[r.Ref()]; len(over) > 0 {
			merged := maps.Clone(r.Local)
			if merged == nil {
				merged = map[string]any{}
			}
			maps.Copy(merged, over)
			r.Local = merged
		}
		ref, ok := r.RefField(field)
		return ok && ref == target
	})
	if !ok {
		return nil, false
	}
	out := recs[:0]
	for _, rec := range recs {
		if includeArchived || !rec.IsArchived() {
			out = append(out, rec)
		}
	}
	return out, true
}

// QueryCurrent is Query for a list read by the CLI or MCP: when a source
// serves q.Kind, the records it serves now, each with its shadow laid over
// it (as GetCurrent reads one), filtered, sorted and paged as Query does;
// else Query. A served kind with no reader, or one the reader has not read
// yet, is answered by Query from the shadows the store keeps.
func (s *Store) QueryCurrent(q Query) (QueryResult, error) {
	recs, ok := s.externalRecords(q.Kind, nil)
	if !ok {
		return s.Query(q)
	}
	kept := make([]Record, 0, len(recs))
	for _, rec := range recs {
		if !q.IncludeArchived && rec.IsArchived() {
			continue
		}
		if q.StarredOnly && rec.StarStatus != StarStarred {
			continue
		}
		kept = append(kept, rec)
	}
	return s.refine(q, s.resolveParentField(q), kept)
}
