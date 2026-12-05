package main

import (
	"errors"
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/oden"
)

// mtm search runs one query over the records of every noun: the engine
// global search (&) and MCP data.query run (data.Store.SearchText), so the
// same text finds the same records on all three. Text lists each hit's
// noun, id, label and the properties that matched; --json prints the
// search result (the parsed spec, the hits with their refs, matched
// properties and records, and the total).
func mtmSearchCommand(g globalOpts) oden.Command {
	params := []oden.Parameter{
		{Name: "query", Type: "string", Description: "Run a saved query: search.query:ID (or query:ID) (any record whose noun's collection names a query field); its text and options, with QUERY words and the other flags added"},
		{Name: "kinds", Type: "string", Description: "Only these nouns, comma-separated (a kind: clause narrows too)"},
		{Name: "limit", Type: "int", Default: "0", Description: "Most hits to keep: 0 is the engine's default (query_search.json), -1 every match"},
		{Name: "archived", Type: "bool", Description: "Read archived records too (a query naming archiveStatus reads them either way)"},
		{Name: "project", Type: "string", Description: "Only records of this project: a task id or task:id (its root project)"},
		{Name: "mode", Type: "string", Default: "substring", Enum: []string{"substring", "fuzzy", "regex"}, Description: "How the free words match"},
		paramFormat,
	}
	return oden.Command{
		Name:       "search",
		Summary:    "search the records of every noun with one query line (words, kind:task, status:open, #tag, about.priority:P1, about>2)",
		Category:   "Records",
		Usage:      "[QUERY ...] [--query search.query:ID] [--kinds K1,K2] [--limit N] [--archived] [--project ID] [--mode substring|fuzzy|regex] [--json]",
		Parameters: params,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(params)
			if err != nil {
				return err
			}
			mode := traits.MatchMode(p.String("mode"))
			switch mode {
			case "", traits.MatchSubstring, traits.MatchFuzzy, traits.MatchRegex:
			default:
				return fmt.Errorf("--mode %s is not substring, fuzzy or regex", p.String("mode"))
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			text := strings.Join(p.Positional(), " ")
			var opt data.SearchOptions
			if saved := strings.TrimSpace(p.String("query")); saved != "" {
				ref, err := parseRefArg(saved)
				if err != nil {
					return fmt.Errorf("--query: %w", err)
				}
				savedText, savedOpt, ok := store.SavedSearch(ref)
				if !ok {
					return fmt.Errorf("--query %s: no saved query there (a record of a noun whose collection names a query field, with query text)", saved)
				}
				text, opt = strings.TrimSpace(savedText+" "+text), savedOpt
			}
			opt.IncludeArchived = opt.IncludeArchived || p.Bool("archived")
			if n := p.Int("limit"); n != 0 {
				opt.Limit = n
			}
			if kinds := strings.TrimSpace(p.String("kinds")); kinds != "" {
				opt.Kinds = nil
				for _, k := range strings.Split(kinds, ",") {
					if k = strings.TrimSpace(k); k != "" {
						opt.Kinds = append(opt.Kinds, k)
					}
				}
			}
			if proj := strings.TrimSpace(p.String("project")); proj != "" {
				opt.Project = store.RootProjectID(strings.TrimPrefix(proj, data.KindTask+":"))
			}
			res, err := runSearch(store, text, mode, opt)
			if err != nil {
				return err
			}
			return emit(c.Stdout, p, res, searchView(store, res))
		},
	}
}

// runSearch parses text, applies a match mode other than substring to its
// free words (unless the text names @mode), and runs it.
func runSearch(store *data.Store, text string, mode traits.MatchMode, opt data.SearchOptions) (data.SearchResult, error) {
	spec := store.ParseSearch(text)
	if spec.Text.Mode == "" && mode != "" && mode != traits.MatchSubstring {
		spec.Text.Mode = mode
	}
	res, err := store.Search(spec, opt)
	if err != nil {
		return res, err
	}
	if res.Hits == nil {
		res.Hits = []data.SearchHit{}
	}
	return res, nil
}

// searchView is the text form of a search: one row per hit (kind, id,
// label, matched properties).
func searchView(store *data.Store, res data.SearchResult) oden.View {
	return oden.View{
		Columns: []string{"kind", "id", "label", "matched"},
		Text: func() (any, error) {
			if res.TextErr != "" {
				return nil, errors.New("query: " + res.TextErr)
			}
			rows := make([]oden.Object, 0, len(res.Hits))
			for _, h := range res.Hits {
				label := h.Title
				if label == "" {
					label = data.RefText(h.Ref)
				}
				rows = append(rows, oden.Object{
					{Key: "kind", Value: h.Ref.Kind},
					{Key: "id", Value: h.Ref.ID},
					{Key: "label", Value: label},
					{Key: "matched", Value: strings.Join(h.Matched, ", ")},
				})
			}
			return rows, nil
		},
	}
}
