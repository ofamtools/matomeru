package search

import "strings"

// FuzzyMatcher matches a case-insensitive ordered sequence of runes.
type FuzzyMatcher struct {
	query  string
	term   string
	runes  []rune
	engine engine
}

func newMatcher(query string, e engine) FuzzyMatcher {
	term := strings.ToLower(strings.TrimSpace(query))
	return FuzzyMatcher{query: query, term: term, runes: []rune(term), engine: e}
}

// Empty reports whether the query has no text after trimming whitespace.
func (m FuzzyMatcher) Empty() bool { return m.term == "" }

// Query returns the original query.
func (m FuzzyMatcher) Query() string { return m.query }

// Matches reports whether text contains the query's runes in order.
func (m FuzzyMatcher) Matches(text string) bool { return m.Score(text) > 0 }

// Score returns zero for a miss. Exact matches score above prefixes, then
// substrings, then subsequences. Shorter gaps improve subsequence scores.
func (m FuzzyMatcher) Score(text string) int { return m.engine.score(m.term, m.runes, text) }

// Rank returns matching candidates by descending score, preserving input order
// among ties and leaving candidates unchanged.
func (m FuzzyMatcher) Rank(candidates []string) []string { return m.engine.rank(candidates, m.Score) }
