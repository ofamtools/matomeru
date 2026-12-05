package data

import (
	"encoding/json"
	"slices"
	"strings"

	"ofam.dev/ochazuke/query"
)

// GroupKey is one group level of a query: the field it groups by, the
// order of its groups ("asc", "desc", or "" for first-seen) and, when set,
// the values that get a group of their own, in that order (every other
// value goes to the level's "other" group). It is ochazuke's query.Key, so
// a level passes to the library as it is.
type GroupKey = query.Key

// UnmarshalJSON reads a query, taking the old single group (groupBy and
// groupSortDir) as the first group level when the query has no groups, so
// presets saved before group levels still load.
func (q *QuerySpec) UnmarshalJSON(b []byte) error {
	type plain QuerySpec
	var raw struct {
		plain
		GroupBy      string `json:"groupBy"`
		GroupSortDir string `json:"groupSortDir"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*q = QuerySpec(raw.plain)
	if len(q.Groups) == 0 && raw.GroupBy != "" {
		q.Groups = []GroupKey{{Field: raw.GroupBy, Dir: raw.GroupSortDir}}
	}
	return nil
}

func cloneGroups(gs []GroupKey) []GroupKey {
	if len(gs) == 0 {
		return nil
	}
	out := make([]GroupKey, len(gs))
	for i, g := range gs {
		g.Values = slices.Clone(g.Values)
		out[i] = g
	}
	return out
}

// GroupField is the field of the outermost group level, "" when the query
// does not group. A table groups by this one level.
func (q QuerySpec) GroupField() string {
	if len(q.Groups) == 0 {
		return ""
	}
	return q.Groups[0].Field
}

// GroupIndex is the 1-based level that groups by field, 0 when none does.
func (q QuerySpec) GroupIndex(field string) int {
	return slices.IndexFunc(q.Groups, func(g GroupKey) bool { return g.Field == field }) + 1
}

// GroupText names the group levels outermost first, each with its listed
// values: "kind › tag[A|C|G]". Empty when the query does not group.
func (q QuerySpec) GroupText() string {
	parts := make([]string, 0, len(q.Groups))
	for _, g := range q.Groups {
		part := g.Field
		if len(g.Values) > 0 {
			part += "[" + strings.Join(g.Values, "|") + "]"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, " › ")
}

// QuerySpecFromLibrary is the matomeru form of an ochazuke query spec: its
// clause tokens, its group levels and its first sort key. The text clause
// has no place in QuerySpec; the caller keeps it.
func QuerySpecFromLibrary(spec query.Spec) QuerySpec {
	var q QuerySpec
	for _, tok := range spec.Tokens {
		q.Tokens = append(q.Tokens, ExprToken{
			Kind: ExprTokenKind(tok.Kind), Field: tok.Field, Values: slices.Clone(tok.Values),
			All: tok.All, Invert: tok.Invert, Op: tok.Op,
		})
	}
	q.Groups = cloneGroups(spec.Group)
	if len(spec.Sort) > 0 {
		q.SortBy, q.SortDir = spec.Sort[0].Field, spec.Sort[0].Dir
	}
	return q
}
