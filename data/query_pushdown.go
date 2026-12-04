package data

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"ofam.dev/ochazuke/query"
)

// What a search pushes down to SQL. Every pushed condition only narrows
// which stored rows are read: Go evaluates the whole query on each row read
// all the same, so a condition must keep every row Go could match (a
// superset), never decide a match. Pushed:
//
//   - the nouns: SearchOptions.Kinds, and a top-level kind:/recordKind:
//     clause (kind IN ...); a noun a record source serves is read from its
//     source, not from SQL;
//   - archived records are left out unless asked for or the query names the
//     archive status or archive time;
//   - a top-level clause on a universal property kept in a column of the
//     records table (universal_fields.json "column"): an enum's values
//     (column IN ...), a time's range (within, >, >=, <, <=, between);
//   - each plain term of the text clause (substring mode, any field) as a
//     LIKE over the row's id, kind and fields, when the term cannot match a
//     universal property's value and its spelling is the same in the stored
//     JSON (ASCII letters, digits, space and - _ . @ # /, with a letter).
//     A row with local overrides is always read for the text.
//
// A clause is top-level when no OR sits at the top of the expression and
// it is not negated; anything else (relations, paths, other fields, OR, NOT,
// regex, fuzzy) runs in Go. A noun that declares a field of a universal
// property's name reads its own field, so its rows are never narrowed by
// that property's column.
type pushdown struct {
	where           []string
	args            []any
	kinds           map[string]bool // nil: every noun
	includeArchived bool
	notes           []string
}

// wantsKind reports whether the plan reads records of kind.
func (p pushdown) wantsKind(kind string) bool { return p.kinds == nil || p.kinds[kind] }

func (p *pushdown) add(note, cond string, args ...any) {
	p.where = append(p.where, cond)
	p.args = append(p.args, args...)
	p.notes = append(p.notes, note)
}

// restrictKinds narrows the plan's nouns to kinds.
func (p *pushdown) restrictKinds(kinds []string) {
	next := map[string]bool{}
	for _, k := range kinds {
		if p.kinds == nil || p.kinds[k] {
			next[k] = true
		}
	}
	p.kinds = next
}

// planPushdown decides what the store narrows for spec and opt.
func (s *Store) planPushdown(spec query.Spec, opt SearchOptions) pushdown {
	p := pushdown{includeArchived: opt.IncludeArchived}
	if len(opt.Kinds) > 0 {
		p.restrictKinds(s.matchKinds(opt.Kinds))
		p.notes = append(p.notes, "kinds from options")
	}
	aliases := loadSearchDefaults().Aliases
	names := specFieldNames(spec)
	for _, name := range names {
		if to := cmpOr(aliases[name], name); to == ColArchiveStatus || to == ColArchivedAt {
			p.includeArchived = true
		}
	}
	for _, tok := range topLevelClauses(spec.Tokens) {
		s.pushClause(&p, tok, cmpOr(aliases[tok.Field], tok.Field), opt.Now)
	}
	s.pushText(&p, spec.Text)
	return p
}

// matchKinds is each wanted kind as given plus every registered noun whose
// kind equals it ignoring case (clauses compare that way).
func (s *Store) matchKinds(want []string) []string {
	out := slices.Clone(want)
	for _, schema := range s.reg.List() {
		if slices.ContainsFunc(want, func(w string) bool { return strings.EqualFold(w, schema.Kind) }) {
			out = append(out, schema.Kind)
		}
	}
	return out
}

// topLevelClauses are the clauses every match must pass: none when an OR
// sits at the top level, else each top-level clause that is not negated.
func topLevelClauses(toks []query.Token) []query.Token {
	depths := tokenDepths(toks)
	for i, tok := range toks {
		if depths[i] == 0 && isOp(tok, query.OpOr) {
			return nil
		}
	}
	var out []query.Token
	negated := false
	for i, tok := range toks {
		if depths[i] > 0 {
			negated = false
			continue
		}
		switch {
		case isOp(tok, query.OpNot):
			negated = !negated
		case tok.Kind == query.TokenClause:
			if !negated && !tok.Invert && tok.Active() {
				out = append(out, tok)
			}
			negated = false
		}
	}
	return out
}

// tokenDepths is each token's parenthesis depth; a ")" that closes nothing
// is skipped, as Compile skips it.
func tokenDepths(toks []query.Token) []int {
	out := make([]int, len(toks))
	depth := 0
	for i, tok := range toks {
		if tok.Kind == query.TokenRParen {
			depth = max(depth-1, 0)
		}
		out[i] = depth
		if tok.Kind == query.TokenLParen {
			depth++
		}
	}
	return out
}

func isOp(tok query.Token, op string) bool {
	return tok.Kind == query.TokenOp && strings.EqualFold(strings.TrimSpace(tok.Op), op)
}

// declaringKinds are the nouns that declare a field called name.
func (s *Store) declaringKinds(name string) []string {
	var out []string
	for _, schema := range s.reg.List() {
		if slices.ContainsFunc(schema.Fields, func(f FieldSpec) bool { return f.Name == name }) {
			out = append(out, schema.Kind)
		}
	}
	return out
}

// pushClause pushes one top-level clause on a universal property kept in a
// column: field is the name as typed, target the universal property.
func (s *Store) pushClause(p *pushdown, tok query.Token, target string, now time.Time) {
	f, ok := universalFieldNamed(target)
	if !ok || f.Column == "" {
		return
	}
	own := slices.Concat(s.declaringKinds(tok.Field), s.declaringKinds(target))
	op := tok.ClauseOp()
	switch {
	case f.EnumFrom == "nouns" && (op == query.ClauseIn || op == query.ClauseEq):
		p.restrictKinds(append(s.matchKinds(tok.Values), own...))
		p.notes = append(p.notes, fmt.Sprintf("%s from %s:%s", f.Column, tok.Field, strings.Join(tok.Values, ",")))
	case len(f.Enum) > 0 && (op == query.ClauseIn || op == query.ClauseEq):
		cond, args := inList(f.Column, withChoices(tok.Values, f.Enum))
		p.add(fmt.Sprintf("%s IN %v", f.Column, tok.Values), withOwn(cond, own), append(args, anySlice(own)...)...)
	case f.isTime():
		if cond, args, ok := timeCondition(f.Column, op, tok.Values, now); ok {
			p.add(fmt.Sprintf("%s %s %v", f.Column, op, tok.Values), withOwn(cond, own), append(args, anySlice(own)...)...)
		}
	}
}

// withChoices is vals plus each enum choice one of them equals ignoring
// case (clauses compare that way; the column holds the choice).
func withChoices(vals, choices []string) []string {
	out := slices.Clone(vals)
	for _, choice := range choices {
		if slices.ContainsFunc(vals, func(v string) bool { return strings.EqualFold(v, choice) }) {
			out = append(out, choice)
		}
	}
	return out
}

func inList(column string, vals []string) (string, []any) {
	return column + " IN (?" + strings.Repeat(",?", len(vals)-1) + ")", anySlice(vals)
}

// withOwn widens cond to the nouns that read their own field of the name.
func withOwn(cond string, own []string) string {
	if len(own) == 0 {
		return cond
	}
	return "(" + cond + " OR kind IN (?" + strings.Repeat(",?", len(own)-1) + "))"
}

func anySlice(vals []string) []any {
	out := make([]any, len(vals))
	for i, v := range vals {
		out[i] = v
	}
	return out
}

// timeCondition is the SQL for a time clause on a column of nanoseconds, the
// way ochazuke compares it: within a relative window (half open), or against
// an RFC 3339 time or a date (UTC midnight). Values that read as neither
// are not pushed.
func timeCondition(column, op string, values []string, now time.Time) (string, []any, bool) {
	if len(values) == 0 {
		return "", nil, false
	}
	if op == query.ClauseWithin {
		return withinCondition(column, values, now)
	}
	if op == query.ClauseBetween && len(values) >= 2 {
		lo, okLo := searchTime(values[0])
		hi, okHi := searchTime(values[1])
		return column + " BETWEEN ? AND ?", []any{lo.UnixNano(), hi.UnixNano()}, okLo && okHi
	}
	cmp, ok := comparisonSQL[op]
	t, okTime := searchTime(values[0])
	return column + " " + cmp + " ?", []any{t.UnixNano()}, ok && okTime
}

// comparisonSQL is the SQL operator of each comparing clause operator (a
// between with one value compares as >=, as ochazuke does).
var comparisonSQL = map[string]string{
	query.ClauseGt: ">", query.ClauseGte: ">=", query.ClauseLt: "<", query.ClauseLte: "<=", query.ClauseBetween: ">=",
}

// withinCondition is any of the relative windows values name (half open).
func withinCondition(column string, values []string, now time.Time) (string, []any, bool) {
	var conds []string
	var args []any
	for _, v := range values {
		if w, ok := query.Window(v, now); ok {
			conds = append(conds, "("+column+" >= ? AND "+column+" < ?)")
			args = append(args, w[0].UnixNano(), w[1].UnixNano())
		}
	}
	return "(" + strings.Join(conds, " OR ") + ")", args, len(conds) > 0
}

// searchTime reads a time the way ochazuke's comparisons do.
func searchTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339, query.DateLayout} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// pushText pushes the text clause's plain terms (see pushdown).
func (s *Store) pushText(p *pushdown, text query.TextClause) {
	mode := cmpOr(string(text.Mode), string(MatchSubstring))
	if strings.TrimSpace(text.Query) == "" || text.Field != "" || mode != string(MatchSubstring) {
		return
	}
	values := universalTexts()
	for _, term := range searchTerms(text.Query) {
		if !pushableTerm(term, values) {
			continue
		}
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(term)
		p.add("text "+term, `((id || ' ' || kind || ' ' || fields) LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM local_overrides lo WHERE lo.kind = records.kind AND lo.id = records.id))`, "%"+esc+"%")
	}
}

// universalTexts are the texts a universal enum property can hold: a term
// inside one of them matches records by that property, so it is not pushed.
func universalTexts() []string {
	var out []string
	for _, f := range universalFields() {
		out = append(out, f.Enum...)
		out = append(out, Text(f.Default))
	}
	return out
}

// pushableTerm reports whether term reads the same in stored JSON and as
// text, and cannot match a universal property's value (an enum choice, a
// time, a revision).
func pushableTerm(term string, universal []string) bool {
	letter, timeish := false, true
	for _, r := range term {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			letter = true
			if !strings.ContainsRune("tTzZ", r) {
				timeish = false
			}
		case r >= '0' && r <= '9', strings.ContainsRune("-.:+", r):
		case strings.ContainsRune(" _@#/", r):
			timeish = false
		default:
			return false
		}
	}
	if !letter || timeish {
		return false
	}
	low := strings.ToLower(term)
	return !slices.ContainsFunc(universal, func(v string) bool { return strings.Contains(strings.ToLower(v), low) })
}

// storedCandidates reads the stored records the plan narrows to, leaving out
// the nouns read from their sources (served), with local overrides laid
// over them.
func (s *Store) storedCandidates(p pushdown, served []string) ([]Record, error) {
	where, args := slices.Clone(p.where), slices.Clone(p.args)
	if !p.includeArchived {
		where, args = append(where, "archive_status = ?"), append(args, ArchiveActive)
	}
	if p.kinds != nil {
		kinds := slices.Sorted(maps.Keys(p.kinds))
		if len(kinds) == 0 {
			return nil, nil
		}
		cond, a := inList("kind", kinds)
		where, args = append(where, cond), append(args, a...)
	}
	if len(served) > 0 {
		slices.Sort(served)
		cond, a := inList("kind", served)
		where, args = append(where, "NOT "+cond), append(args, a...)
	}
	sqlText := "SELECT " + recordCols + " FROM records"
	if len(where) > 0 {
		sqlText += " WHERE " + strings.Join(where, " AND ")
	}
	rows, err := s.db.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	var recs []Record
	for rows.Next() {
		rec, err := scanRecord(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		recs = append(recs, rec)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	local, err := loadLocal(s.db, "", "")
	if err != nil {
		return nil, err
	}
	for i := range recs {
		recs[i].Local = local[recs[i].Ref()]
		s.coerce(&recs[i])
	}
	return recs, nil
}
