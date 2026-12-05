package data

import "ofam.dev/ochazuke/query"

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
