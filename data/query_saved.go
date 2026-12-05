package data

import (
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/query"
)

// RecordRootProjectID is the project (root task ID) rec belongs to: a
// task's root, else the root of the task its project or task property
// names; "" when it names none. Global search's current-project scope and
// SearchOptions.Project read it.
func (s *Store) RecordRootProjectID(rec Record) string {
	if IsTaskKind(rec.Kind) {
		return s.RootProjectID(rec.ID)
	}
	for _, field := range []string{"project", "task"} {
		if ref, ok := rec.RefField(field); ok && IsTaskRef(ref) {
			return s.RootProjectID(ref.ID)
		}
	}
	return ""
}

// EqClause, InClause and EmptyClause write one clause in the query text
// form (field=value, field:a,b, field:), quoted as the parser reads it, so
// a caller adds a condition to a query text without writing the syntax.
func EqClause(field, value string) string {
	return clauseText(query.Token{Kind: query.TokenClause, Field: field, Op: query.ClauseEq, Values: []string{value}})
}

// InClause is field:a,b (any of the values).
func InClause(field string, values ...string) string {
	return clauseText(query.Token{Kind: query.TokenClause, Field: field, Values: values})
}

// EmptyClause is field: (the property is empty).
func EmptyClause(field string) string {
	return clauseText(query.Token{Kind: query.TokenClause, Field: field, Op: query.ClauseEmpty})
}

func clauseText(tok query.Token) string {
	return query.FormatText(query.Spec{Tokens: []query.Token{tok}})
}

// SavedSearch is the query a record holds when its noun's collection names
// a query field (CollectionSpec.QueryField): the text, with @sort added
// from its sort option when the text names none, and the options its
// fields hold. ok is false when ref is no such record or its text is empty.
func (s *Store) SavedSearch(ref core.Ref) (text string, opt SearchOptions, ok bool) {
	spec, isCollection := s.CollectionOf(ref)
	if !isCollection || spec.QueryField == "" {
		return "", opt, false
	}
	rec, err := s.GetCurrent(ref)
	if err != nil {
		return "", opt, false
	}
	text = strings.TrimSpace(rec.Text(spec.QueryField))
	if text == "" {
		return "", opt, false
	}
	option := func(name string) any {
		v, _ := rec.Value(spec.QueryOptions[name])
		return v
	}
	opt.Kinds = textList(option("kinds"))
	opt.IncludeArchived, _ = option("includeArchived").(bool)
	if proj, isRef := AsRef(option("project")); isRef && IsTaskRef(proj) {
		opt.Project = s.RootProjectID(proj.ID)
	}
	if n, isNum := number(option("limit")); isNum {
		opt.Limit = int(n)
	}
	if sort := strings.TrimSpace(Text(option("sort"))); sort != "" && len(s.ParseSearch(text).Sort) == 0 {
		text += " @sort:" + sort
	}
	return text, opt, true
}

// textList reads a list value, or comma- or space-separated text, as words.
func textList(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			out = append(out, textList(e)...)
		}
	case []string:
		for _, e := range x {
			out = append(out, textList(e)...)
		}
	default:
		out = strings.FieldsFunc(Text(v), func(r rune) bool { return r == ',' || r == ' ' })
	}
	return out
}

// queryRelated is Related for the member relation of a record holding a
// query (SavedSearch): one relation to each hit, in result order, read
// fresh each time (every match unless the query's limit says less). ok is
// false for every other read.
func (s *Store) queryRelated(ref core.Ref, relKind string) ([]Relation, bool, error) {
	spec, isCollection := s.CollectionOf(ref)
	if !isCollection || spec.QueryField == "" || relKind != spec.Relation {
		return nil, false, nil
	}
	text, opt, ok := s.SavedSearch(ref)
	if !ok {
		return nil, true, nil
	}
	if opt.Limit == 0 {
		opt.Limit = -1
	}
	res, err := s.SearchText(text, opt)
	if err != nil {
		return nil, true, err
	}
	rels := make([]Relation, 0, len(res.Hits))
	for _, h := range res.Hits {
		if h.Ref == ref {
			continue // a query that finds itself is not its own member
		}
		rels = append(rels, Relation{From: ref, Kind: relKind, To: h.Ref, Position: len(rels)})
	}
	return rels, true, nil
}

// SavedSearchValue is the text of one more option a saved query's record
// holds, named in its collection's queryOptions (openRoute, title: what the
// search picker opens with); "" when the record or the option has none.
func (s *Store) SavedSearchValue(ref core.Ref, option string) string {
	spec, isCollection := s.CollectionOf(ref)
	if !isCollection || spec.QueryField == "" || spec.QueryOptions[option] == "" {
		return ""
	}
	rec, err := s.GetCurrent(ref)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(rec.Text(spec.QueryOptions[option]))
}
