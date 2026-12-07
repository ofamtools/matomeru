package values

import (
	"regexp"
	"strings"
)

// MatchMode determines how a collection query matches property text.
type MatchMode string

const (
	MatchSubstring MatchMode = "substring"
	MatchFuzzy     MatchMode = "fuzzy"
	MatchRegex     MatchMode = "regex"
)

func (m MatchMode) resolved() MatchMode {
	switch m {
	case MatchFuzzy, MatchRegex:
		return m
	default:
		return MatchSubstring
	}
}

func (m MatchMode) next() MatchMode {
	switch m.resolved() {
	case MatchSubstring:
		return MatchFuzzy
	case MatchFuzzy:
		return MatchRegex
	default:
		return MatchSubstring
	}
}

// FilterSpec describes a literal collection query, optionally scoped to a property.
type FilterSpec struct {
	Query string    `json:"query"`
	Mode  MatchMode `json:"mode,omitempty"`
	Field string    `json:"field,omitempty"`
}

// Active reports whether the filter contains a query.
func (f FilterSpec) Active() bool { return strings.TrimSpace(f.Query) != "" }

func (f FilterSpec) equivalent(other FilterSpec) bool {
	return f == other || (!f.Active() && !other.Active())
}

func (f FilterSpec) matcher() func(Record) bool {
	query := strings.TrimSpace(f.Query)
	match := textMatcher(query, f.Mode)
	return func(rec Record) bool {
		if f.Field != "" {
			return match(rec.Field(f.Field).DisplayText())
		}
		if match(rec.Title()) || match(rec.Ref().String()) {
			return true
		}
		for _, field := range rec.Fields() {
			if match(field.DisplayText()) {
				return true
			}
		}
		return false
	}
}

func textMatcher(query string, mode MatchMode) func(string) bool {
	lower := strings.ToLower(query)
	switch mode {
	case MatchFuzzy:
		needle := []rune(lower)
		return func(text string) bool {
			matched := 0
			for _, r := range strings.ToLower(text) {
				if matched == len(needle) {
					break
				}
				if r == needle[matched] {
					matched++
				}
			}
			return matched == len(needle)
		}
	case MatchRegex:
		if pattern, err := regexp.Compile("(?i)" + query); err == nil {
			return pattern.MatchString
		}
	}
	// An incomplete or invalid regex remains usable as a literal filter.
	return func(text string) bool { return strings.Contains(strings.ToLower(text), lower) }
}
