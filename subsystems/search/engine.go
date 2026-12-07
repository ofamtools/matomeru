package search

import (
	"cmp"
	"slices"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

type engine struct{}

func (engine) refine(spec values.QuerySpec, fields []string, set values.RecordSet, sorted bool, limit int) values.RecordSet {
	if spec.Filter != nil {
		set = set.Filter(*spec.Filter)
	}
	for _, field := range fields {
		set = set.Where(field, spec.Where[field])
	}
	if spec.SortBy != "" && !sorted {
		set = set.SortBy(spec.SortBy, spec.Desc)
	}
	set = set.Limit(limit)
	if len(spec.Hops) > 0 {
		set = set.Related(spec.Hops...)
	}
	return set
}

func (engine) cutPage(items []values.Record, page *values.Pagination) []values.Record {
	if page == nil {
		return slices.Clone(items)
	}
	size := page.MaxSize()
	index := page.PageNumber() - 1
	start := len(items)
	if index <= len(items)/size {
		start = index * size
	}
	end := start + min(size, len(items)-start)
	return slices.Clone(items[start:end])
}

func (engine) score(term string, runes []rune, text string) int {
	if term == "" {
		return 1
	}
	text = strings.ToLower(text)
	switch {
	case text == term:
		return 3000
	case strings.HasPrefix(text, term):
		return 2000
	case strings.Contains(text, term):
		return 1000
	}

	matched, gaps := 0, 0
	for _, r := range text {
		if r == runes[matched] {
			matched++
			if matched == len(runes) {
				return 999 - min(gaps, 998)
			}
		} else if matched > 0 {
			gaps++
		}
	}
	return 0
}

func (engine) rank(candidates []string, score func(string) int) []string {
	ranked := make([]string, 0, len(candidates))
	scores := make(map[string]int, len(candidates))
	for _, candidate := range candidates {
		value, ok := scores[candidate]
		if !ok {
			value = score(candidate)
			scores[candidate] = value
		}
		if value > 0 {
			ranked = append(ranked, candidate)
		}
	}
	slices.SortStableFunc(ranked, func(a, b string) int { return cmp.Compare(scores[b], scores[a]) })
	return ranked
}
