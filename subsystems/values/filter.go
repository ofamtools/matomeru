package values

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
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

// PropertyPredicate is a scalar value describing one property comparison.
// Builders copy these values; no predicate shares mutable state.
type PropertyPredicate struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value,omitempty"`
}

// FilterSpec combines text and property predicates with AND semantics.
type FilterSpec struct {
	Query      string    `json:"query"`
	Mode       MatchMode `json:"mode,omitempty"`
	Field      string    `json:"field,omitempty"`
	predicates []PropertyPredicate
	all        []FilterSpec
}

// Predicates returns an independent copy of the structured predicates.
func (f FilterSpec) Predicates() []PropertyPredicate { return slices.Clone(f.predicates) }

// WithPredicate returns a filter containing p once.
func (f FilterSpec) WithPredicate(p PropertyPredicate) FilterSpec {
	if !slices.Contains(f.predicates, p) {
		f.predicates = append(f.Predicates(), p)
	}
	return f
}

// TogglePredicate adds p or removes the identical comparison.
func (f FilterSpec) TogglePredicate(p PropertyPredicate) FilterSpec {
	if slices.Contains(f.predicates, p) {
		return f.RemovePredicate(p)
	}
	return f.WithPredicate(p)
}

// RemovePredicate removes the identical comparison without changing other filters.
func (f FilterSpec) RemovePredicate(p PropertyPredicate) FilterSpec {
	f.predicates = slices.DeleteFunc(f.Predicates(), func(current PropertyPredicate) bool { return current == p })
	return f
}

// ClearPredicates leaves the text query intact.
func (f FilterSpec) ClearPredicates() FilterSpec { f.predicates = nil; return f }

// And preserves each query's own text semantics while requiring both filters.
func (f FilterSpec) And(other FilterSpec) FilterSpec {
	if !other.Active() {
		return f
	}
	if !f.Active() {
		return other
	}
	f.all = append(slices.Clone(f.all), other)
	return f
}

// ReferencesField reports whether a structured or inline predicate names field.
func (f FilterSpec) ReferencesField(field string) bool {
	for _, p := range f.PropertyPredicates([]Field{{Name: field}}) {
		if strings.EqualFold(p.Field, field) {
			return true
		}
	}
	return false
}

// withoutField removes a facet's comparisons while keeping the other query context.
func (f FilterSpec) withoutField(field string) FilterSpec {
	f.predicates = slices.DeleteFunc(f.Predicates(), func(p PropertyPredicate) bool { return strings.EqualFold(p.Field, field) })
	var terms []string
	removed := false
	for _, token := range queryTokens(f.Query) {
		predicate, ok := inlinePredicate(token)
		if ok && strings.EqualFold(predicate.Field, field) {
			removed = true
		} else {
			terms = append(terms, token)
		}
	}
	if removed {
		f.Query = strings.Join(terms, " ")
	}
	f.all = slices.Clone(f.all)
	for i, filter := range f.all {
		f.all[i] = filter.withoutField(field)
	}
	return f
}

// filterJSON exposes the complete filter vocabulary through its JSON schema.
type filterJSON struct {
	Query      string              `json:"query"`
	Mode       MatchMode           `json:"mode,omitempty"`
	Field      string              `json:"field,omitempty"`
	Predicates []PropertyPredicate `json:"predicates,omitempty"`
	All        []FilterSpec        `json:"all,omitempty"`
}

func (f FilterSpec) MarshalJSON() ([]byte, error) {
	return json.Marshal(filterJSON{f.Query, f.Mode, f.Field, f.Predicates(), slices.Clone(f.all)})
}

func (f *FilterSpec) UnmarshalJSON(raw []byte) error {
	var value filterJSON
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	*f = FilterSpec{Query: value.Query, Mode: value.Mode, Field: value.Field, predicates: slices.Clone(value.Predicates), all: slices.Clone(value.All)}
	return nil
}

// Active reports whether any text or structured comparison is present.
func (f FilterSpec) Active() bool {
	return strings.TrimSpace(f.Query) != "" || len(f.predicates) != 0 || len(f.all) != 0
}

func (f FilterSpec) equivalent(other FilterSpec) bool {
	return (f.Query == other.Query && f.Mode == other.Mode && f.Field == other.Field && slices.Equal(f.predicates, other.predicates) && slices.EqualFunc(f.all, other.all, FilterSpec.equivalent)) || (!f.Active() && !other.Active())
}

// PropertyPredicates includes recognized inline comparisons alongside structured ones.
// The complete collection's fields distinguish a property from a literal kind:id.
func (f FilterSpec) PropertyPredicates(fields []Field) []PropertyPredicate {
	predicates, _ := f.parse(fields)
	for _, filter := range f.all {
		predicates = append(predicates, filter.PropertyPredicates(fields)...)
	}
	return predicates
}

func (f FilterSpec) parse(fields []Field) ([]PropertyPredicate, []string) {
	names := make(map[string]string, len(fields))
	for _, field := range fields {
		names[strings.ToLower(field.Name)] = field.Name
	}
	predicates := f.Predicates()
	var terms []string
	for _, token := range queryTokens(f.Query) {
		p, ok := inlinePredicate(token)
		name, known := names[strings.ToLower(p.Field)]
		if ok && known {
			p.Field = name
			predicates = append(predicates, p)
		} else {
			terms = append(terms, token)
		}
	}
	return predicates, terms
}

// resolved binds inline property names against a shared collection vocabulary
// before separate source queries are evaluated (including empty sibling groups).
func (f FilterSpec) resolved(fields []Field) FilterSpec {
	predicates, terms := f.parse(fields)
	f.all = slices.Clone(f.all)
	for i, filter := range f.all {
		f.all[i] = filter.resolved(fields)
	}
	if len(predicates) == len(f.predicates) {
		return f
	}
	f.Query, f.predicates = "", predicates
	for _, term := range terms {
		f.all = append(f.all, FilterSpec{Query: term, Mode: f.Mode, Field: f.Field})
	}
	return f
}

func (f FilterSpec) matcher(fields ...Field) func(Record) bool {
	predicates, terms := f.parse(fields)
	// Preserve literal phrase and regex semantics for ordinary text queries.
	if len(predicates) == len(f.predicates) {
		terms = []string{strings.TrimSpace(f.Query)}
	}
	matches := make([]func(string) bool, len(terms))
	for i, term := range terms {
		matches[i] = textMatcher(term, f.Mode)
	}
	all := make([]func(Record) bool, len(f.all))
	for i, filter := range f.all {
		all[i] = filter.matcher(fields...)
	}
	return func(rec Record) bool {
		for _, match := range all {
			if !match(rec) {
				return false
			}
		}
		for _, p := range predicates {
			if !p.matches(rec.Field(p.Field)) {
				return false
			}
		}
		for _, match := range matches {
			if !recordTextMatches(rec, f.Field, match) {
				return false
			}
		}
		return true
	}
}

func recordTextMatches(rec Record, field string, match func(string) bool) bool {
	if field != "" {
		return match(rec.Field(field).DisplayText())
	}
	if match(rec.Title()) || match(rec.Ref().String()) {
		return true
	}
	for _, f := range rec.Fields() {
		if match(f.DisplayText()) {
			return true
		}
	}
	return false
}

func (p PropertyPredicate) matches(field Field) bool {
	empty := field.IsZero() || strings.TrimSpace(field.DisplayText()) == ""
	equal := strings.EqualFold(field.DisplayText(), p.Value) || (field.Value != nil && strings.EqualFold(fmt.Sprint(field.Value), p.Value))
	switch p.Op {
	case "eq":
		return equal
	case "neq":
		return !equal
	case "empty":
		return empty
	case "nonempty":
		return !empty
	}
	return false
}

func inlinePredicate(token string) (PropertyPredicate, bool) {
	at := strings.IndexAny(token, ":=")
	if at <= 0 {
		return PropertyPredicate{}, false
	}
	field, value := token[:at], token[at+1:]
	op := "eq"
	if strings.HasSuffix(field, "!") && token[at] == '=' {
		field = strings.TrimSuffix(field, "!")
		op = "neq"
	}
	if strings.HasPrefix(field, "-") {
		field = strings.TrimPrefix(field, "-")
		op = "neq"
	}
	nonempty := strings.HasPrefix(field, "+")
	field = strings.TrimPrefix(field, "+")
	if field == "" {
		return PropertyPredicate{}, false
	}
	quoted := len(value) > 0 && (value[0] == '"' || value[0] == '\'')
	value = unquoteQueryValue(value)
	if nonempty {
		op = "nonempty"
	} else if !quoted && op == "eq" {
		switch strings.ToLower(value) {
		case "", "empty", "none":
			op = "empty"
		case "*":
			op = "nonempty"
		}
	}
	return PropertyPredicate{Field: field, Op: op, Value: value}, true
}

// queryTokens splits outside quotes and preserves escapes for regex text.
func queryTokens(query string) []string {
	var tokens []string
	start, quote, escaped := -1, rune(0), false
	for i, r := range query {
		if start < 0 {
			if unicode.IsSpace(r) {
				continue
			}
			start = i
		}
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && quote != 0 {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			continue
		}
		if r == '"' || r == '\'' {
			quote = r
			continue
		}
		if unicode.IsSpace(r) {
			tokens = append(tokens, query[start:i])
			start = -1
		}
	}
	if start >= 0 {
		tokens = append(tokens, query[start:])
	}
	return tokens
}

func unquoteQueryValue(value string) string {
	if len(value) == 0 || (value[0] != '"' && value[0] != '\'') {
		return value
	}
	quote := value[0]
	value = value[1:]
	if len(value) > 0 && value[len(value)-1] == quote {
		value = value[:len(value)-1]
	}
	value = strings.ReplaceAll(value, "\\"+string(quote), string(quote))
	return strings.ReplaceAll(value, `\\`, `\`)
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
