package main

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// recordListParams are the flags of every list command (mtm record list,
// mtm <noun> list): --q takes the query text global search, mtm search and
// MCP data.query read (field clauses, #tags, related-record paths, counts),
// run by the same engine (data.Store.SearchText) restricted to the noun.
func recordListParams() []oden.Parameter {
	return []oden.Parameter{
		{Name: "q", Type: "string", Description: "Query text, the syntax of global search and mtm search: words, kind:task, status:open, #tag, about.priority:P1, about>2, ( a | b )"},
		{Name: "query", Type: "string", Description: "Filter query string"},
		{Name: "mode", Type: "string", Default: "substring", Enum: []string{"substring", "fuzzy", "regex"}, Description: "Query match mode"},
		{Name: "field", Type: "string", Repeatable: true, Description: "Filter by field value (name=value)"},
		{Name: "archived", Type: "bool", Description: "Include archived records"},
		{Name: "starred", Type: "bool", Description: "Show only starred records"},
		paramFormat,
	}
}

// recordListParsed lists kind's records ("" lists every kind's) in the
// store's order, narrowed by --query, --archived and --starred as before,
// and by --q and --field through the query engine: --field name=value is
// the clause name=value of the same query.
func recordListParsed(store *data.Store, kind string, p oden.Parsed, w io.Writer) error {
	mode := data.MatchMode(p.String("mode"))
	switch mode {
	case "":
		mode = data.MatchSubstring
	case data.MatchSubstring, data.MatchFuzzy, data.MatchRegex:
	default:
		return fmt.Errorf("--mode %s is not substring, fuzzy or regex", p.String("mode"))
	}
	res, err := store.QueryCurrent(data.Query{
		Kind:            kind,
		Query:           p.String("query"),
		MatchMode:       mode,
		IncludeArchived: p.Bool("archived"),
		StarredOnly:     p.Bool("starred"),
	})
	if err != nil {
		return err
	}
	if res.FilterErr != "" {
		return fmt.Errorf("--query is not a regular expression: %s", res.FilterErr)
	}
	clauses, err := fieldClauses(store, kind, p.Strings("field"))
	if err != nil {
		return err
	}
	items, err := narrowByQuery(store, kind, strings.TrimSpace(p.String("q")+" "+clauses), p.Bool("archived"), res.Items)
	if err != nil {
		return err
	}
	return printRecords(w, store, kind, p, items)
}

// fieldClauses writes --field name=value pairs as query clauses
// (name=value). A reference written as a bare id matches it under any of
// the field's kinds (every noun's when the field names none).
func fieldClauses(store *data.Store, kind string, pairs []string) (string, error) {
	var words []string
	for _, kv := range pairs {
		name, val, ok := strings.Cut(kv, "=")
		if !ok || name == "" {
			return "", fmt.Errorf("--field %s: write it as name=value", kv)
		}
		clause := data.EqClause(name, val)
		if spec, isField := schemaOf(store, kind).Field(name); isField && spec.Type == core.ParamRef && !strings.Contains(val, ":") {
			kinds := spec.RefKinds
			if len(kinds) == 0 {
				for _, schema := range store.Registry().List() {
					kinds = append(kinds, schema.Kind)
				}
			}
			refs := make([]string, 0, len(kinds))
			for _, k := range kinds {
				refs = append(refs, k+":"+val)
			}
			clause = data.InClause(name, refs...)
		}
		words = append(words, clause)
	}
	return strings.Join(words, " "), nil
}

// narrowByQuery keeps the records of recs that text matches (every record
// when text is empty), in recs' order.
func narrowByQuery(store *data.Store, kind, text string, archived bool, recs []data.Record) ([]data.Record, error) {
	if text == "" {
		return recs, nil
	}
	opt := data.SearchOptions{IncludeArchived: archived, Limit: -1}
	if kind != "" {
		opt.Kinds = []string{kind}
	}
	res, err := store.SearchText(text, opt)
	if err != nil {
		return nil, err
	}
	if res.TextErr != "" {
		return nil, fmt.Errorf("--q: %s", res.TextErr)
	}
	hit := map[core.Ref]bool{}
	for _, h := range res.Hits {
		hit[h.Ref] = true
	}
	return slices.DeleteFunc(slices.Clone(recs), func(r data.Record) bool { return !hit[r.Ref()] }), nil
}
