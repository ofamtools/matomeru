package data

import (
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/query"
)

// Search runs one ochazuke query over the records of every noun at once:
// the text form a person types (Store.SearchText, through ochazuke's
// query.ParseText), or a parsed query.Spec (Store.Search). Each record
// answers the query through the record getter (query_getter.go) and is
// matched against its own noun's fields; the store narrows what it reads
// first (query_pushdown.go). Global search, the CLI and MCP all call it.

//go:embed query_search.json
var querySearchJSON []byte

// searchDefaults are query_search.json: the path depth and result limit
// used when SearchOptions leaves them zero, names that alias a universal
// property, word prefixes that stand for a field ("#urgent" reads as
// "tag:urgent", ochazuke's query.TextOptions), and the order results keep
// after the query's own sort keys.
type searchDefaults struct {
	PathDepth  int               `json:"pathDepth"`
	Limit      int               `json:"limit"`
	Aliases    map[string]string `json:"aliases"`
	Shorthands map[string]string `json:"shorthands"`
	Order      []query.Key       `json:"order"`
}

var loadSearchDefaults = sync.OnceValue(func() searchDefaults {
	var d searchDefaults
	if err := json.Unmarshal(querySearchJSON, &d); err != nil {
		panic("data: query_search.json: " + err.Error())
	}
	return d
})

// SearchDefaults returns the defaults in query_search.json: the path depth,
// the result limit, the property aliases and the tie-break order.
func SearchDefaults() (pathDepth, limit int, aliases map[string]string, order []query.Key) {
	d := loadSearchDefaults()
	return d.PathDepth, d.Limit, maps.Clone(d.Aliases), slices.Clone(d.Order)
}

// SearchOptions shape one search. The zero value searches every noun's
// active records, stored and served, keeping the default number of results.
type SearchOptions struct {
	// Kinds limits the search to these nouns (empty: every noun). A kind:
	// clause in the query narrows further.
	Kinds []string
	// Limit is how many results to keep: 0 is query_search.json's limit, a
	// negative number keeps every match. Total counts every match.
	Limit int
	// IncludeArchived reads archived records too. A query that names the
	// archive status or archive time reads them whatever this says.
	IncludeArchived bool
	// StoredOnly reads only the records the store keeps; by default the
	// records record sources serve are searched too.
	StoredOnly bool
	// PathDepth is the most hops a dotted path walks: 0 is
	// query_search.json's pathDepth.
	PathDepth int
	// Now is the time relative dates are read at (zero: the current time).
	Now time.Time
	// Project, when set, keeps only the records of that project: the root
	// task ID RecordRootProjectID gives (a project's tasks, and records whose
	// project or task is in it). It narrows before Limit cuts.
	Project string
}

// SearchHit is one matching record with what a row draws: its ref (kind and
// id), its title, the properties that matched (a clause's field, or a
// property the text was found in), and the record.
type SearchHit struct {
	Ref     core.Ref `json:"ref"`
	Title   string   `json:"title"`
	Matched []string `json:"matched,omitempty"`
	Record  Record   `json:"record"`
}

// SearchResult is one search: the query as parsed, the kept hits in order,
// how many records matched in all, what the store narrowed before Go
// evaluated the rest (Pushed, one line each), and the text clause's error
// (an invalid regex, matched as text instead).
type SearchResult struct {
	Spec    query.Spec  `json:"spec"`
	Hits    []SearchHit `json:"hits"`
	Total   int         `json:"total"`
	Scanned int         `json:"scanned"`
	Pushed  []string    `json:"pushed,omitempty"`
	TextErr string      `json:"textErr,omitempty"`
}

// SearchText parses text (Store.ParseSearch) and runs it (Store.Search).
func (s *Store) SearchText(text string, opt SearchOptions) (SearchResult, error) {
	return s.Search(s.ParseSearch(text), opt)
}

// ParseSearch parses the text form of a query against every property any
// record can have: every noun's fields, the universal properties and their
// aliases, every relation kind (declared or stored), the derived root, and
// dotted paths whose first segment is one of those. A word shaped like a
// clause whose field is none of them stays text (ochazuke's rule), so a URL
// still searches as text.
func (s *Store) ParseSearch(text string) query.Spec {
	vocab := s.searchVocabulary()
	opt := query.TextOptions{Shorthands: loadSearchDefaults().Shorthands}
	open := query.ParseTextWith(text, nil, opt)
	for _, name := range specFieldNames(open) {
		segs, ok := pathSegments(name)
		if _, known := vocab[name]; known || !ok || len(segs) < 2 {
			continue
		}
		if _, first := vocab[segs[0]]; first {
			fd := vocab[segs[len(segs)-1]]
			fd.Name, fd.Label = name, ""
			vocab[name] = fd
		}
	}
	defs := slices.Collect(maps.Values(vocab))
	slices.SortFunc(defs, func(a, b query.FieldDef) int { return strings.Compare(a.Name, b.Name) })
	return query.ParseTextWith(text, defs, opt)
}

// specFieldNames is every field a spec's clauses, sort keys and group keys
// name, in first-seen order.
func specFieldNames(spec query.Spec) []string {
	var out []string
	add := func(name string) {
		if name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, tok := range spec.Tokens {
		if tok.Kind == query.TokenClause {
			add(tok.Field)
		}
	}
	for _, k := range slices.Concat(spec.Sort, spec.Group) {
		add(k.Field)
	}
	add(spec.Text.Field)
	return out
}

// searchVocabulary is every property name a query can name, with one field
// definition each: every noun's field set, then the universal properties and
// their aliases, then relation kinds the store holds that no noun declares.
// Where nouns type a name differently, a time type wins (so "7d" reads as a
// relative date), else the first noun's.
func (s *Store) searchVocabulary() map[string]query.FieldDef {
	vocab := map[string]query.FieldDef{}
	put := func(fd query.FieldDef) {
		have, ok := vocab[fd.Name]
		if !ok || (have.Type != "time" && fd.Type == "time") {
			vocab[fd.Name] = fd
		}
	}
	for _, schema := range s.reg.List() {
		for _, fd := range s.kindFieldDefs(schema) {
			put(fd)
		}
	}
	for _, kind := range s.relationKinds() {
		put(query.FieldDef{Name: kind, Type: "refs", Multi: true})
	}
	return vocab
}

// relationKinds is every relation kind the store holds.
func (s *Store) relationKinds() []string {
	rows, err := s.db.Query("SELECT DISTINCT kind FROM relations")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			out = append(out, k)
		}
	}
	return out
}

// universalQueryDefs are the universal properties as query fields, with the
// aliases of query_search.json: a time as time, an enum as enum with its
// choices (recordKind's are the registered nouns), the revision as int.
func (s *Store) universalQueryDefs() []query.FieldDef {
	var out []query.FieldDef
	specs := s.reg.UniversalFields()
	for i, f := range universalFields() {
		fd := query.FieldDef{Name: f.Name, Label: f.Title, Type: "string"}
		switch {
		case f.isTime():
			fd.Type = "time"
		case len(specs[i].Enum) > 0:
			fd.Type = "enum"
			for _, e := range specs[i].Enum {
				fd.Options = append(fd.Options, query.Option{Value: e})
			}
		case f.Type == core.ParamInt:
			fd.Type = "int"
		}
		out = append(out, fd)
	}
	for alias, to := range loadSearchDefaults().Aliases {
		if i := slices.IndexFunc(out, func(fd query.FieldDef) bool { return fd.Name == to }); i >= 0 {
			fd := out[i]
			fd.Name, fd.Label = alias, ""
			out = append(out, fd)
		}
	}
	return out
}

// kindFieldDefs is the query field set of one noun: its fields, relations
// and root (QueryFieldSet), with each universal property and alias read as
// the universal property unless the noun declares a field of that name.
func (s *Store) kindFieldDefs(schema Schema) []query.FieldDef {
	declared := map[string]bool{}
	for _, f := range schema.Fields {
		declared[f.Name] = true
	}
	universal := s.universalQueryDefs()
	isUniversal := map[string]bool{}
	for _, fd := range universal {
		isUniversal[fd.Name] = true
	}
	var out []query.FieldDef
	for _, fd := range LibraryFieldDefs(QueryFieldSet(schema), nil, nil) {
		if !isUniversal[fd.Name] || declared[fd.Name] {
			out = append(out, fd)
		}
	}
	for _, fd := range universal {
		if !declared[fd.Name] {
			out = append(out, fd)
		}
	}
	return out
}

// Search runs spec over the records of every noun (stored and served, as
// opt says): it reads the records the store can narrow to
// (query_pushdown.go), matches each against spec compiled with its own
// noun's fields, orders the matches by spec's sort keys then
// query_search.json's order, and keeps opt.Limit of them.
func (s *Store) Search(spec query.Spec, opt SearchOptions) (SearchResult, error) {
	return s.search(spec, opt, true)
}

// search is Search; push false reads every record in scope and leaves all
// narrowing to Go (what the pushdown must agree with).
func (s *Store) search(spec query.Spec, opt SearchOptions, push bool) (SearchResult, error) {
	d := loadSearchDefaults()
	opt = opt.withDefaults(d)
	res := SearchResult{Spec: spec.Clone()}
	plan := s.planPushdown(spec, opt)
	if !push {
		plan = pushdown{includeArchived: plan.includeArchived}
	}
	res.Pushed = plan.notes
	q := newRecordQuery(s, opt.PathDepth, d.Aliases)
	candidates, err := s.searchCandidates(plan, opt, q)
	if err != nil {
		return res, err
	}
	res.Scanned = len(candidates)
	q.prefetch(candidates, specFieldNames(spec))
	run := searchRun{s: s, spec: spec, now: opt.Now, vocab: s.searchVocabulary(), defs: map[string][]query.FieldDef{}, compiled: map[string]query.Compiled{}}
	matches := run.match(candidates, q, s.matchKinds(opt.Kinds), plan.includeArchived)
	if opt.Project != "" {
		matches = slices.DeleteFunc(matches, func(m searchMatch) bool { return s.RecordRootProjectID(m.rec) != opt.Project })
	}
	sortMatches(matches, slices.Concat(spec.SortKeys(), d.Order))
	res.Total, res.TextErr = len(matches), run.textErr
	if opt.Limit > 0 && len(matches) > opt.Limit {
		matches = matches[:opt.Limit]
	}
	for _, m := range matches {
		res.Hits = append(res.Hits, SearchHit{
			Ref: m.rec.Ref(), Title: RecordTitle(m.rec, s.reg, q.pres), Record: m.rec,
			Matched: matchedFields(spec, m.rec, m.get, run.kindDefs(m.rec.Kind), opt.Now),
		})
	}
	return res, nil
}

// withDefaults fills the zero path depth, limit and time from d and the
// clock.
func (opt SearchOptions) withDefaults(d searchDefaults) SearchOptions {
	if opt.PathDepth <= 0 {
		opt.PathDepth = d.PathDepth
	}
	if opt.Limit == 0 {
		opt.Limit = d.Limit
	}
	if opt.Now.IsZero() {
		opt.Now = time.Now()
	}
	return opt
}

// searchRun compiles one spec once per noun.
type searchRun struct {
	s        *Store
	spec     query.Spec
	now      time.Time
	vocab    map[string]query.FieldDef
	defs     map[string][]query.FieldDef
	compiled map[string]query.Compiled
	textErr  string
}

func (r *searchRun) kindDefs(kind string) []query.FieldDef {
	fds, ok := r.defs[kind]
	if !ok {
		fds = r.s.searchDefs(kind, r.spec, r.vocab)
		r.defs[kind] = fds
	}
	return fds
}

func (r *searchRun) compile(kind string) query.Compiled {
	c, ok := r.compiled[kind]
	if !ok {
		c = query.CompileAt(r.spec, r.kindDefs(kind), r.now)
		r.compiled[kind] = c
		r.textErr = cmpOr(r.textErr, c.TextError())
	}
	return c
}

// match keeps the candidates in scope (kinds, when any; archived only when
// read) that match.
func (r *searchRun) match(candidates []Record, q *recordQuery, kinds []string, includeArchived bool) []searchMatch {
	var out []searchMatch
	for _, rec := range candidates {
		if (len(kinds) > 0 && !slices.Contains(kinds, rec.Kind)) || (!includeArchived && rec.IsArchived()) {
			continue
		}
		if get := q.Getter(rec); r.compile(rec.Kind).Match(get) {
			out = append(out, searchMatch{rec, get})
		}
	}
	return out
}

// searchMatch is one matching record with its getter.
type searchMatch struct {
	rec Record
	get query.Getter
}

// sortMatches orders matches by keys, stably.
func sortMatches(matches []searchMatch, keys []query.Key) {
	order := query.Compile(query.Spec{Sort: keys}, nil)
	slices.SortStableFunc(matches, func(a, b searchMatch) int {
		switch {
		case order.Less(a.get, b.get):
			return -1
		case order.Less(b.get, a.get):
			return 1
		}
		return 0
	})
}

// searchDefs is the field set spec compiles against for records of kind:
// the vocabulary's definition of every name, with kind's own definitions
// (kindFieldDefs) laid over it, so a clause compares the way the record's
// own noun types the field.
func (s *Store) searchDefs(kind string, spec query.Spec, vocab map[string]query.FieldDef) []query.FieldDef {
	byName := map[string]query.FieldDef{}
	for _, name := range specFieldNames(spec) {
		if fd, ok := vocab[name]; ok {
			byName[name] = fd
		} else if segs, ok := pathSegments(name); ok && len(segs) > 1 {
			fd := vocab[segs[len(segs)-1]]
			fd.Name = name
			byName[name] = fd
		}
	}
	for _, fd := range s.kindFieldDefs(s.reg.schemaOrBare(kind)) {
		byName[fd.Name] = fd
	}
	return slices.Collect(maps.Values(byName))
}

// searchCandidates reads the records the plan narrows to: each served
// noun's records from its source (unless StoredOnly), then the stored
// records of every other noun.
func (s *Store) searchCandidates(plan pushdown, opt SearchOptions, q *recordQuery) ([]Record, error) {
	var out []Record
	if !opt.StoredOnly {
		for _, schema := range s.reg.List() {
			if !plan.wantsKind(schema.Kind) {
				continue
			}
			recs, ok := s.externalRecords(schema.Kind, nil)
			if !ok {
				continue
			}
			q.served[schema.Kind] = true
			for _, rec := range recs {
				if plan.includeArchived || !rec.IsArchived() {
					out = append(out, rec)
				}
			}
		}
	}
	stored, err := s.storedCandidates(plan, slices.Collect(maps.Keys(q.served)))
	if err != nil {
		return nil, err
	}
	return append(out, stored...), nil
}

// matchedFields names what made rec match: each active clause's field that
// matches on its own, and each property the text clause's terms are found
// in.
func matchedFields(spec query.Spec, rec Record, get query.Getter, defs []query.FieldDef, now time.Time) []string {
	var out []string
	add := func(name string) {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, tok := range spec.Tokens {
		if tok.Active() && query.CompileAt(query.Spec{Tokens: []query.Token{tok}}, defs, now).Match(get) {
			add(tok.Field)
		}
	}
	if !spec.HasText() {
		return out
	}
	if spec.Text.Field != "" {
		add(spec.Text.Field)
		return out
	}
	names := []string{ColID, ColRecordKind}
	for name := range rec.MergedFields() {
		names = append(names, name)
	}
	slices.Sort(names[2:])
	names = append(names, UniversalFieldNames()...)
	terms := searchTerms(spec.Text.Query)
	if string(spec.Text.Mode) == string(MatchRegex) {
		terms = []string{spec.Text.Query} // a regex is one term
	}
	for _, term := range terms {
		c := query.CompileAt(query.Spec{Text: query.TextClause{Query: term, Mode: spec.Text.Mode}}, nil, now)
		for _, name := range names {
			v := get(name)
			if c.Match(func(f string) query.Value { return v }) {
				add(name)
				break
			}
		}
	}
	return out
}

// searchTerms splits a text clause into its terms the way the "/" line
// reads it: space-separated, a "quoted phrase" whole, quotes dropped.
func searchTerms(text string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range text {
		switch {
		case r == '"':
			inQuote = !inQuote
		case !inQuote && (r == ' ' || r == '\t' || r == '\n'):
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// QueryValues reads fields of every record through the search's record
// getter (aliases, universal properties, relations, dotted paths), the way
// a search clause or group level reads them: one map per record, in recs'
// order, of query values a tree node's Fields can hold. It is how a view
// that draws records of several nouns groups and filters them by the same
// names global search uses. A reference reads as one label (its target's
// title, else its ID), so a record tagged a is in one "a" group, not three.
func (s *Store) QueryValues(recs []Record, fields []string) []map[string]any {
	d := loadSearchDefaults()
	q := newRecordQuery(s, d.PathDepth, d.Aliases)
	q.labels = true
	q.prefetch(recs, fields)
	out := make([]map[string]any, len(recs))
	for i, rec := range recs {
		get := q.Getter(rec)
		vals := make(map[string]any, len(fields))
		for _, f := range fields {
			if v := get(f); !v.IsEmpty() || v.HasNum || !v.Time.IsZero() {
				vals[f] = v
			}
		}
		out[i] = vals
	}
	return out
}
