package data

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// Tags are universal: any record of any noun carries them as outgoing RelTag
// relations to tag:<slug> (References One Way: the tag never lists its
// records, they are read back through the relation). Every tag is also a
// stored record of the tag noun, so it lists under Tags and has a Show page.

// TagSummary is one known tag and how many records carry it.
type TagSummary struct {
	Name  string
	Count int
}

// NormalizeTagName turns what was typed into a tag's slug: trimmed, without
// leading "#", lowercase, with each run of whitespace as one "-".
func NormalizeTagName(raw string) string {
	name := strings.TrimSpace(raw)
	for strings.HasPrefix(name, "#") {
		name = strings.TrimSpace(strings.TrimPrefix(name, "#"))
	}
	return strings.Join(strings.Fields(strings.ToLower(name)), "-")
}

// SplitTagNames reads a comma-separated list of tags ("ux, p0") into distinct
// slugs, in the order typed.
func SplitTagNames(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if name := NormalizeTagName(part); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// EnsureTag returns the tag record of name, creating it when it is missing.
func (s *Store) EnsureTag(name string, actor core.Actor) (Record, error) {
	slug := NormalizeTagName(name)
	if slug == "" {
		return Record{}, errors.New("tag name is empty")
	}
	ref := core.Ref{Kind: KindTag, ID: slug}
	rec, err := s.Get(ref)
	if errors.Is(err, ErrNotFound) {
		rec, _, err = s.Create(CreateInput{Kind: KindTag, ID: slug, Fields: map[string]any{"name": slug}}, actor)
	}
	if err != nil {
		return Record{}, err
	}
	return *rec, nil
}

// AllTags returns every known tag: each tag record and each tag a record
// carries, with the number of records carrying it, most used first.
func (s *Store) AllTags() ([]TagSummary, error) {
	rows, err := s.db.Query(`
		SELECT name, SUM(n) FROM (
			SELECT id AS name, 0 AS n FROM records WHERE kind = ?
			UNION ALL
			SELECT to_id AS name, 1 AS n FROM relations WHERE kind = ? AND to_kind = ?
		) GROUP BY name`, KindTag, RelTag, KindTag)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TagSummary
	for rows.Next() {
		var t TagSummary
		if err := rows.Scan(&t.Name, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b TagSummary) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Name, b.Name))
	})
	return out, rows.Err()
}

// TagsByRef returns the tags of each of refs, in the order they were added,
// read in one query. A ref without tags has no entry.
func (s *Store) TagsByRef(refs []core.Ref) (map[core.Ref][]string, error) {
	out := map[core.Ref][]string{}
	if len(refs) == 0 {
		return out, nil
	}
	want := make(map[core.Ref]bool, len(refs))
	var kinds []any
	for _, ref := range refs {
		want[ref] = true
		if !slices.Contains(kinds, any(ref.Kind)) {
			kinds = append(kinds, ref.Kind)
		}
	}
	// Narrowed by kind in SQL (a table has one kind, so one placeholder) and
	// by ref here, so the number of refs never meets the placeholder limit.
	args := append([]any{RelTag, KindTag}, kinds...)
	rows, err := s.db.Query(`SELECT from_kind, from_id, to_id FROM relations
		WHERE kind = ? AND to_kind = ? AND from_kind IN (?`+strings.Repeat(",?", len(kinds)-1)+`)
		ORDER BY position, created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref core.Ref
		var tag string
		if err := rows.Scan(&ref.Kind, &ref.ID, &tag); err != nil {
			return nil, err
		}
		if want[ref] {
			out[ref] = append(out[ref], tag)
		}
	}
	return out, rows.Err()
}

// Tag tags any record (a "tag" relation from the record to the tag). The tag
// is stored as its slug, and its tag record is created when it is missing.
func (s *Store) Tag(ref core.Ref, tag string, actor core.Actor) (*ChangeSet, error) {
	rec, err := s.EnsureTag(tag, actor)
	if err != nil {
		return nil, err
	}
	_, cs, err := s.Relate(RelateInput{From: ref, Kind: RelTag, To: rec.Ref()}, actor)
	return cs, err
}

// Untag is the opposite of Tag. A tag stored before tags were slugs is
// removed by the name it was stored under.
func (s *Store) Untag(ref core.Ref, tag string, actor core.Actor) (*ChangeSet, error) {
	slug, raw := NormalizeTagName(tag), strings.TrimSpace(tag)
	cs, err := s.Unrelate(ref, RelTag, core.Ref{Kind: KindTag, ID: slug}, actor)
	if err != nil || cs != nil || raw == slug {
		return cs, err
	}
	return s.Unrelate(ref, RelTag, core.Ref{Kind: KindTag, ID: raw}, actor)
}

// Tags returns the tags on ref, in the order they were added.
func (s *Store) Tags(ref core.Ref) ([]string, error) {
	rels, err := s.Related(ref, RelTag, Outgoing)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rels))
	for i, rel := range rels {
		out[i] = rel.To.ID
	}
	return out, nil
}
