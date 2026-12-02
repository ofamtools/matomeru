package data

import (
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// ProjectPRRecords are the pr records related to the project: through a
// pr relation of its tasks, panes, lanes or context records, or a repo
// relation to one of its repos (the given ones and its lanes' and tasks').
// Latest GitHub activity first; archived ones only with includeArchived.
func (s *Store) ProjectPRRecords(scope ProjectScope, lanes, context, repos []Record, includeArchived bool) ([]Record, error) {
	from := refSet(scope.Tasks, scope.Panes, lanes, context)
	repoSet, err := s.projectRepoSet(repos, scope.Tasks, lanes)
	if err != nil {
		return nil, err
	}
	rels, err := queryRelations(s.db, "(kind = ? AND (from_kind = ? OR to_kind = ?)) OR (kind = ? AND from_kind = ?)", RelPR, KindPR, KindPR, RelRepo, KindPR)
	if err != nil {
		return nil, err
	}
	seen := map[core.Ref]bool{}
	var out []Record
	for _, rel := range rels {
		pr, ok := projectPROf(rel, from, repoSet)
		if !ok || seen[pr] {
			continue
		}
		seen[pr] = true
		if rec, err := s.Get(pr); err == nil && (includeArchived || !rec.IsArchived()) {
			out = append(out, *rec)
		}
	}
	slices.SortStableFunc(out, func(a, b Record) int { return strings.Compare(b.Text("lastActivityAt"), a.Text("lastActivityAt")) })
	return out, nil
}

// projectPROf is the pr a relation ties to the project: a pr relation
// between a pr and one of from, or a pr's repo relation to one of repos.
func projectPROf(rel Relation, from, repos map[core.Ref]bool) (core.Ref, bool) {
	switch {
	case rel.Kind == RelRepo:
		return rel.From, repos[rel.To]
	case rel.To.Kind == KindPR:
		return rel.To, from[rel.From]
	default:
		return rel.From, from[rel.To]
	}
}

// projectRepoSet is the given repos plus the repos the records relate to.
func (s *Store) projectRepoSet(repos []Record, linked ...[]Record) (map[core.Ref]bool, error) {
	out := refSet(repos)
	for _, list := range linked {
		for _, rec := range list {
			recs, err := s.RelatedRecords(rec.Ref(), RelRepo, Outgoing)
			if err != nil {
				return nil, err
			}
			for _, r := range recs {
				out[r.Ref()] = true
			}
		}
	}
	return out, nil
}

// refSet is the set of the records' refs.
func refSet(lists ...[]Record) map[core.Ref]bool {
	out := map[core.Ref]bool{}
	for _, list := range lists {
		for _, rec := range list {
			out[rec.Ref()] = true
		}
	}
	return out
}
