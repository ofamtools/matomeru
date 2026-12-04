package data

import (
	"slices"
	"strings"
	"sync"

	"ofam.dev/ochazuke/core"
)

// resolveChunkSize bounds the IDs of one IN (...) query.
const resolveChunkSize = 500

// defaultPresentations parses the embedded defaults once.
var defaultPresentations = sync.OnceValue(DefaultPresentations)

// SetPresentations sets the presentation registry the store's snapshots
// resolve references with. nil restores the embedded defaults.
func (s *Store) SetPresentations(p *PresentationRegistry) { s.pres = p }

// Presentations returns the store's presentation registry.
func (s *Store) Presentations() *PresentationRegistry {
	if s.pres == nil {
		return defaultPresentations()
	}
	return s.pres
}

// ResolveRefs loads the records refs point at, one query per kind (and per
// 500 IDs), with their local overrides. A kind a record source serves is
// also read through the store's ExternalReader, whose current fields win
// over the shadow's copy. A reference with no stored or served record is
// left out of the map; a read error leaves out the stored records of the
// kind it hit.
func (s *Store) ResolveRefs(refs []core.Ref) map[core.Ref]Record {
	byKind := map[string][]string{}
	seen := map[core.Ref]bool{}
	for _, ref := range refs {
		if ref.Kind == "" || ref.ID == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		byKind[ref.Kind] = append(byKind[ref.Kind], ref.ID)
	}
	out := make(map[core.Ref]Record, len(seen))
	for kind, ids := range byKind {
		if local, err := loadLocal(s.db, kind, ""); err == nil {
			for chunk := range slices.Chunk(ids, resolveChunkSize) {
				s.resolveChunk(kind, chunk, local, out)
			}
		}
		for ref, served := range s.servedRecords(kind, ids) {
			var shadow *Record
			if have, ok := out[ref]; ok {
				shadow = &have
			}
			out[ref] = withSourceFields(served, shadow)
		}
	}
	return out
}

// resolveChunk reads the records of one kind with the given IDs into out.
func (s *Store) resolveChunk(kind string, ids []string, local map[core.Ref]map[string]any, out map[core.Ref]Record) {
	args := make([]any, 0, len(ids)+1)
	args = append(args, kind)
	for _, id := range ids {
		args = append(args, id)
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	rows, err := s.db.Query("SELECT "+recordCols+" FROM records WHERE kind = ? AND id IN ("+marks+")", args...)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		rec, err := scanRecord(rows)
		if err != nil {
			continue
		}
		rec.Local = local[rec.Ref()]
		s.coerce(&rec)
		out[rec.Ref()] = rec
	}
}

// ResolvedRefs is a batch of referenced records with what presents them:
// the pure value a presenter or a query builder is handed in place of a
// store.
type ResolvedRefs struct {
	Records       map[core.Ref]Record
	Schemas       *Registry
	Presentations *PresentationRegistry
}

// ResolveRefsFor loads refs into a ResolvedRefs with the store's schemas
// and presentations.
func (s *Store) ResolveRefsFor(refs []core.Ref) ResolvedRefs {
	return ResolvedRefs{Records: s.ResolveRefs(refs), Schemas: s.reg, Presentations: s.Presentations()}
}

// Presentation fills form for ref: from its record when one was loaded,
// from the reference alone for a noun titled by its ID, or as missing.
func (r ResolvedRefs) Presentation(ref core.Ref, form string) ResolvedPresentation {
	var rec *Record
	if got, ok := r.Records[ref]; ok {
		rec = &got
	}
	return r.Presentations.ResolveRef(ref, rec, r.Schemas.schemaOrBare(ref.Kind), form)
}

// KindsHoldingID are the kinds among kinds with a stored record whose ID is
// id, in kinds' order: one probe of the (kind, id) index per kind, never a
// read of the records. It tells a bare record ID typed as a value from text.
func (s *Store) KindsHoldingID(id string, kinds []string) ([]string, error) {
	if id == "" || len(kinds) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(kinds)+1)
	args = append(args, id)
	for _, k := range kinds {
		args = append(args, k)
	}
	rows, err := s.db.Query("SELECT kind FROM records WHERE id = ? AND kind IN ("+placeholders(len(kinds))+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := map[string]bool{}
	for rows.Next() {
		var kind string
		if err := rows.Scan(&kind); err != nil {
			return nil, err
		}
		found[kind] = true
	}
	var out []string
	for _, k := range kinds {
		if found[k] {
			out = append(out, k)
		}
	}
	return out, rows.Err()
}
