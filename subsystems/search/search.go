// Package search plans record queries and ranks fuzzy text matches.
package search

import "ofam.dev/matomeru/subsystems/values"

// Search constructs query planners and fuzzy matchers.
type Search struct {
	engine engine
}

// New builds the search entry point.
func New() *Search { return &Search{} }

// Plan initializes a query plan for spec.
func (s *Search) Plan(spec values.QuerySpec) QueryPlan { return newPlan(spec, s.engine) }

// Matcher initializes a fuzzy matcher for query.
func (s *Search) Matcher(query string) FuzzyMatcher { return newMatcher(query, s.engine) }

// NewPlan initializes a query plan for spec.
func NewPlan(spec values.QuerySpec) QueryPlan { return New().Plan(spec) }

// NewMatcher initializes a fuzzy matcher for query.
func NewMatcher(query string) FuzzyMatcher { return New().Matcher(query) }

// CanStorePage reports whether the store can page the result before refinement.
func CanStorePage(spec values.QuerySpec) bool { return NewPlan(spec).CanStorePage() }

type (
	spec = values.QuerySpec
	set  = values.RecordSet
)

// Refine filters, optionally sorts, limits, and walks relations on rows.
func Refine(q spec, in set, sorted bool, limit int) set { return NewPlan(q).Refine(in, sorted, limit) }

// Matches reports whether text matches query.
func Matches(query, text string) bool { return NewMatcher(query).Matches(text) }

// Rank returns matching candidates from best to worst.
func Rank(query string, items []string) []string { return NewMatcher(query).Rank(items) }
