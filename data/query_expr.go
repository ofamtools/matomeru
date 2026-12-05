package data

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// QueryMode selects which section of a unified Zero-Field query is being edited.
const (
	QueryModeFilter = "filter"
	QueryModeGroup  = "group"
	QueryModeSort   = "sort"
)

// ExprTokenKind identifies one token in a boolean Zero-Field filter expression.
type ExprTokenKind string

const (
	ExprTokenClause ExprTokenKind = "clause"
	ExprTokenOp     ExprTokenKind = "op"
	ExprTokenLParen ExprTokenKind = "lparen"
	ExprTokenRParen ExprTokenKind = "rparen"
)

// Boolean operators of a filter expression. NOT is a prefix operator that
// negates the operand after it; a clause's own Invert flag is the same thing
// written on the clause.
const (
	ExprOpAnd = "AND"
	ExprOpOr  = "OR"
	ExprOpNot = "NOT"
)

// ExprToken is one clause, boolean operator (AND/OR/NOT), or parenthesis in QuerySpec.
type ExprToken struct {
	Kind   ExprTokenKind `json:"kind"`
	Field  string        `json:"field,omitempty"`
	Values []string      `json:"values,omitempty"`
	All    bool          `json:"all,omitempty"` // false = any/in, true = all
	Invert bool          `json:"invert,omitempty"`
	// Op is the operator of an op token ("AND", "OR" or "NOT"). On a "("
	// token it is the join its quantifier implies: OR for any(, AND for
	// all(, empty for a plain group.
	Op string `json:"op,omitempty"`
}

// QuerySpec is the pure serializable data representation of a unified
// Filter + Group + Sort query for any noun.
type QuerySpec struct {
	Tokens []ExprToken `json:"tokens,omitempty"`
	// Groups are the group levels, outermost first (query_groups.go). A
	// level's Dir orders its groups ("asc" | "desc", "" first-seen) ahead of
	// the record order SortBy gives inside each; its Values, when set, are
	// the values that get a group of their own, in that order. The old
	// single groupBy / groupSortDir still load as the first level.
	Groups  []GroupKey `json:"groups,omitempty"`
	SortBy  string     `json:"sortBy,omitempty"`
	SortDir string     `json:"sortDir,omitempty"` // "asc" | "desc"
}

// Clone is a deep copy of q: editing it never reaches q's tokens.
func (q QuerySpec) Clone() QuerySpec {
	out := q
	out.Tokens = make([]ExprToken, len(q.Tokens))
	for i, tok := range q.Tokens {
		tok.Values = slices.Clone(tok.Values)
		out.Tokens[i] = tok
	}
	if len(out.Tokens) == 0 {
		out.Tokens = nil
	}
	out.Groups = cloneGroups(q.Groups)
	return out
}

// QuerySortKey is one ordering key of a query.
type QuerySortKey struct {
	Field string
	Desc  bool
}

// SortKeys is the query's ordering, outermost first: each group level's
// order (when set) and then the records' order.
func (q QuerySpec) SortKeys() []QuerySortKey {
	var keys []QuerySortKey
	for _, g := range q.Groups {
		if g.Field != "" && g.Dir != "" {
			keys = append(keys, QuerySortKey{Field: g.Field, Desc: g.Dir == "desc"})
		}
	}
	if q.SortBy != "" {
		keys = append(keys, QuerySortKey{Field: q.SortBy, Desc: q.SortDir == "desc"})
	}
	return keys
}

// QueryFieldDef describes one queryable field derived automatically from a noun's Schema.
type QueryFieldDef struct {
	Name      string
	Label     string
	Type      string
	Options   []string
	Substring bool
	Multi     bool // a list value (relation targets): matches when any element does
}

// Groupable reports whether records fall into a useful number of groups by
// the field: not the ID and not free text (a date groups by its day).
func (fd QueryFieldDef) Groupable() bool {
	return fd.Name != "id" && (!fd.Substring || fd.Type == "time")
}

// SchemaFieldDefs enumerates every queryable data point of a Schema in stable
// order: id, kind, all declared schema fields, then the record envelope
// (EnvelopeFieldDefs). It is the one field list Filter, Group and Sort offer:
// no field is dropped for its type or for how many values it has.
func SchemaFieldDefs(s Schema) []QueryFieldDef {
	defs := []QueryFieldDef{
		{Name: "id", Label: "id", Type: "string", Substring: true},
		{Name: "kind", Label: "kind", Type: "string"},
	}
	seen := map[string]bool{"id": true, "kind": true}
	for _, f := range s.Fields {
		if f.Name == "" || seen[f.Name] {
			continue
		}
		seen[f.Name] = true
		fd := QueryFieldDef{
			Name:  f.Name,
			Label: f.Name,
			Type:  string(f.Type),
		}
		switch {
		case len(f.Enum) > 0:
			fd.Options = slices.Clone(f.Enum)
		case f.Type == core.ParamBool:
			fd.Options = []string{"true", "false"}
		case f.Type == core.ParamString:
			fd.Substring = true
		}
		defs = append(defs, fd)
	}
	for _, extra := range EnvelopeFieldDefs() {
		if !seen[extra.Name] {
			defs = append(defs, extra)
		}
	}
	return defs
}

// EnvelopeFieldDefs are the fields every record carries whatever its noun:
// the common features (star, pin, mark, archive, snooze), the timestamps and
// the revision. They come from the Record envelope (pin and mark from the
// workspace's relations), not from a schema.
func EnvelopeFieldDefs() []QueryFieldDef {
	return []QueryFieldDef{
		{Name: ColStarStatus, Label: ColStarStatus, Type: "enum", Options: []string{StarStarred, "unstarred"}},
		{Name: ColPinStatus, Label: ColPinStatus, Type: "enum", Options: []string{PinPinned, PinUnpinned}},
		{Name: ColMarkStatus, Label: ColMarkStatus, Type: "enum", Options: []string{MarkMarked, MarkUnmarked}},
		{Name: ColArchiveStatus, Label: ColArchiveStatus, Type: "enum", Options: []string{ArchiveActive, ArchiveArchived}},
		{Name: ColSnoozedUntil, Label: ColSnoozedUntil, Type: "time", Substring: true},
		{Name: "createdAt", Label: "createdAt", Type: "time", Substring: true},
		{Name: "updatedAt", Label: "updatedAt", Type: "time", Substring: true},
		{Name: "archivedAt", Label: "archivedAt", Type: "time", Substring: true},
		{Name: "changeSetNumber", Label: "changeSetNumber", Type: "int"},
	}
}

// FieldOptions returns candidate values for a field: declared enum/bool options
// first, supplemented by sorted distinct live values from records. A limit of
// zero or less returns every distinct value; a positive limit keeps the first
// limit of them.
func FieldOptions(s Schema, field string, records []Record, limit int) []string {
	if limit <= 0 {
		limit = math.MaxInt
	}
	var out []string
	seen := map[string]bool{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] || len(out) >= limit {
			return
		}
		seen[v] = true
		out = append(out, v)
	}
	for _, fd := range QueryFieldSet(s) {
		if fd.Name == field {
			for _, opt := range fd.Options {
				add(opt)
			}
			break
		}
	}
	var live []string
	liveSeen := map[string]bool{}
	for _, rec := range records {
		for _, v := range RecordFieldTexts(rec, field) {
			if !seen[v] && !liveSeen[v] {
				liveSeen[v] = true
				live = append(live, v)
			}
		}
	}
	sort.Strings(live)
	for _, v := range live {
		add(v)
	}
	return out
}

// envelopeFieldText reads the fields every record carries from the Record
// envelope, by name: a table of readers, not a switch.
var envelopeFieldText = map[string]func(Record) string{
	"id":   func(r Record) string { return r.ID },
	"kind": func(r Record) string { return r.Kind },
	ColStarStatus: func(r Record) string {
		return cmpOr(r.StarStatus, "unstarred")
	},
	ColArchiveStatus: func(r Record) string {
		return cmpOr(r.ArchiveStatus, ArchiveActive)
	},
	"createdAt":     func(r Record) string { return dayText(&r.CreatedAt) },
	"updatedAt":     func(r Record) string { return dayText(&r.UpdatedAt) },
	"archivedAt":    func(r Record) string { return dayText(r.ArchivedAt) },
	ColSnoozedUntil: func(r Record) string { return dayText(r.SnoozedUntil) },
	"changeSetNumber": func(r Record) string {
		if r.ChangeSetNumber == 0 {
			return ""
		}
		return strconv.FormatInt(r.ChangeSetNumber, 10)
	},
}

// RecordFieldText extracts the string value of any schema or metadata field from rec.
func RecordFieldText(rec Record, field string) string {
	if read, ok := envelopeFieldText[field]; ok {
		return read(rec)
	}
	if v, ok := rec.Fields[field]; ok && v != nil {
		if b, isBool := v.(bool); isBool {
			if b {
				return "true"
			}
			return "false"
		}
		return strings.TrimSpace(Text(v))
	}
	return ""
}

func dayText(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

// FormatClause returns a concise human-readable label for a clause token.
func FormatClause(tok ExprToken) string { return ClauseLabels{}.Clause(tok) }

// FilterSummary returns a readable boolean expression string for the query's filter clauses.
func (q QuerySpec) FilterSummary() string { return ClauseLabels{}.Summary(q) }

// HasFilter reports whether q contains at least one active filter clause.
func (q QuerySpec) HasFilter() bool {
	for _, tok := range q.Tokens {
		if tok.Kind == ExprTokenClause && len(tok.Values) > 0 {
			return true
		}
	}
	return false
}

// Matches evaluates q's filter against one record. A caller that tests many
// records compiles once (Compile) and asks the CompiledQuery instead.
func (q QuerySpec) Matches(rec Record, s Schema) bool {
	return q.Compile(s).Matches(rec)
}

// recordPredicate is one compiled node of a filter expression.
type recordPredicate func(Record) bool

// CompiledQuery is a QuerySpec's filter parsed once against a Schema. It is
// the one predicate the Zero-Field preview, an applied table and a replayed
// preset all ask, so the three always agree on which records match.
//
// Precedence is NOT > AND > OR, and parentheses group. Compiling never fails,
// because the spec is edited one token at a time: a clause without values is
// ignored, an operator with a missing operand is dropped, two operands with
// no operator between them are joined by AND, an unclosed "(" is closed at
// the end, and a ")" that closes nothing is skipped.
type CompiledQuery struct {
	spec  QuerySpec
	match recordPredicate // nil: no active clause, every record matches
}

// Compile parses q's filter tokens against s's field definitions.
func (q QuerySpec) Compile(s Schema) CompiledQuery {
	fields := map[string]QueryFieldDef{}
	for _, fd := range QueryFieldSet(s) {
		fields[fd.Name] = fd
	}
	p := exprParser{fields: fields}
	for _, tok := range q.Tokens {
		if tok.Kind != ExprTokenClause || len(tok.Values) > 0 {
			p.toks = append(p.toks, tok)
		}
	}
	return CompiledQuery{spec: q, match: p.expression()}
}

// Spec returns the query this was compiled from.
func (c CompiledQuery) Spec() QuerySpec { return c.spec }

// HasFilter reports whether the compiled filter can exclude a record.
func (c CompiledQuery) HasFilter() bool { return c.match != nil }

// Matches reports whether rec passes the filter. It parses nothing.
func (c CompiledQuery) Matches(rec Record) bool {
	return c.match == nil || c.match(rec)
}

// Filter returns the records that match, in their given order.
func (c CompiledQuery) Filter(recs []Record) []Record {
	if c.match == nil {
		return recs
	}
	out := make([]Record, 0, len(recs))
	for _, rec := range recs {
		if c.match(rec) {
			out = append(out, rec)
		}
	}
	return out
}

// exprParser is a recursive-descent parser over filter tokens. Every parse
// step returns nil for "no operand here", which its caller skips.
type exprParser struct {
	toks   []ExprToken
	pos    int
	fields map[string]QueryFieldDef
}

func (p *exprParser) peek() (ExprToken, bool) {
	if p.pos >= len(p.toks) {
		return ExprToken{}, false
	}
	return p.toks[p.pos], true
}

func (p *exprParser) atOp(op string) bool {
	tok, ok := p.peek()
	return ok && tok.Kind == ExprTokenOp && strings.EqualFold(strings.TrimSpace(tok.Op), op)
}

// startsOperand reports whether the next token can begin an operand, which is
// what makes two adjacent operands an implicit AND.
func (p *exprParser) startsOperand() bool {
	tok, ok := p.peek()
	return ok && (tok.Kind == ExprTokenClause || tok.Kind == ExprTokenLParen || p.atOp(ExprOpNot))
}

// expression parses the whole token list. A ")" that closes nothing is
// skipped, and what follows it is joined by AND.
func (p *exprParser) expression() recordPredicate {
	var out recordPredicate
	for p.pos < len(p.toks) {
		before := p.pos
		out = allOf(out, p.or())
		if p.pos == before {
			p.pos++
		}
	}
	return out
}

func (p *exprParser) or() recordPredicate {
	left := p.and()
	for p.atOp(ExprOpOr) {
		p.pos++
		left = anyOf(left, p.and())
	}
	return left
}

func (p *exprParser) and() recordPredicate {
	left := p.not()
	for {
		switch {
		case p.atOp(ExprOpAnd):
			p.pos++
		case !p.startsOperand():
			return left
		}
		left = allOf(left, p.not())
	}
}

func (p *exprParser) not() recordPredicate {
	negate := false
	for p.atOp(ExprOpNot) {
		p.pos++
		negate = !negate
	}
	operand := p.atom()
	if !negate || operand == nil {
		return operand
	}
	return func(r Record) bool { return !operand(r) }
}

func (p *exprParser) atom() recordPredicate {
	tok, ok := p.peek()
	if !ok {
		return nil
	}
	switch tok.Kind {
	case ExprTokenClause:
		p.pos++
		return clausePredicate(tok, p.fields[tok.Field])
	case ExprTokenLParen:
		p.pos++
		inner := p.or()
		if next, ok := p.peek(); ok && next.Kind == ExprTokenRParen {
			p.pos++
		}
		return inner
	case ExprTokenOp:
		if !p.atOp(ExprOpAnd) && !p.atOp(ExprOpOr) {
			p.pos++ // an operator nobody knows: skip it
			return p.atom()
		}
	}
	return nil // ")" or a binary operator: no operand here
}

// allOf is left AND right; a missing side leaves the other.
func allOf(left, right recordPredicate) recordPredicate {
	if left == nil {
		return right
	}
	if right == nil {
		return left
	}
	return func(r Record) bool { return left(r) && right(r) }
}

// anyOf is left OR right; a missing side leaves the other.
func anyOf(left, right recordPredicate) recordPredicate {
	if left == nil {
		return right
	}
	if right == nil {
		return left
	}
	return func(r Record) bool { return left(r) || right(r) }
}

// clausePredicate compiles one clause: any (or all) of its values match the
// record's field, by substring for free-text fields and by equality otherwise.
func clausePredicate(tok ExprToken, fd QueryFieldDef) recordPredicate {
	field, substring, all, invert := tok.Field, fd.Substring, tok.All, tok.Invert
	values := make([]string, len(tok.Values))
	for i, v := range tok.Values {
		values[i] = strings.ToLower(v)
	}
	return func(rec Record) bool {
		texts := RecordFieldTexts(rec, field)
		if len(texts) == 0 {
			texts = []string{""}
		}
		matchOne := func(v string) bool {
			return slices.ContainsFunc(texts, func(t string) bool {
				t = strings.ToLower(t)
				if substring {
					return strings.Contains(t, v)
				}
				return t == v
			})
		}
		matched := slices.ContainsFunc(values, matchOne)
		if all {
			matched = !slices.ContainsFunc(values, func(v string) bool { return !matchOne(v) })
		}
		return matched != invert
	}
}
