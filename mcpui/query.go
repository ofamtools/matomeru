package mcpui

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
)

// QueryArgs are the arguments of data.query, mapped onto data.Query; with
// Q they are one query of the search engine global search and mtm search
// run (data.Store.SearchText).
type QueryArgs struct {
	Q               string    `json:"q,omitempty"`
	Saved           string    `json:"saved,omitempty"`
	Project         string    `json:"project,omitempty"`
	Kind            string    `json:"kind,omitempty"`
	Query           string    `json:"query,omitempty"`
	FilterField     string    `json:"filterField,omitempty"`
	MatchMode       string    `json:"matchMode,omitempty"`
	StarredOnly     bool      `json:"starredOnly,omitempty"`
	PinnedOnly      bool      `json:"pinnedOnly,omitempty"`
	MarkedOnly      bool      `json:"markedOnly,omitempty"`
	Tag             string    `json:"tag,omitempty"`
	IncludeArchived bool      `json:"includeArchived,omitempty"`
	Parent          *core.Ref `json:"parent,omitempty"`
	ParentField     string    `json:"parentField,omitempty"`
	Roots           bool      `json:"roots,omitempty"`
	Sort            string    `json:"sort,omitempty"`
	SortDesc        bool      `json:"sortDesc,omitempty"`
	Limit           int       `json:"limit,omitempty"`
	Offset          int       `json:"offset,omitempty"`
}

// QueryResult is what data.query returns: the records, the count of every
// match, a regex error, and, for a query text (q), each hit with its ref,
// title and matched properties, in the same order as items.
type QueryResult struct {
	data.QueryResult
	Hits []data.SearchHit `json:"hits,omitempty"`
}

// Query is data.query; a kind a record source serves lists as it serves it
// now (QueryCurrent). With q the search engine answers (search).
func (d *DataTools) Query(args QueryArgs) (*QueryResult, error) {
	if strings.TrimSpace(args.Q) != "" || strings.TrimSpace(args.Saved) != "" {
		return d.search(args)
	}
	res, err := d.store.QueryCurrent(data.Query{
		Kind: args.Kind, Parent: args.Parent, ParentField: args.ParentField, Roots: args.Roots,
		Query: args.Query, FilterField: args.FilterField, MatchMode: data.MatchMode(args.MatchMode),
		IncludeArchived: args.IncludeArchived, StarredOnly: args.StarredOnly, PinnedOnly: args.PinnedOnly,
		MarkedOnly: args.MarkedOnly, Tag: args.Tag,
		SortField: args.Sort, SortDesc: args.SortDesc, Limit: args.Limit, Offset: args.Offset,
	})
	if err != nil {
		return nil, err
	}
	if res.Items == nil {
		res.Items = []data.Record{}
	}
	return &QueryResult{QueryResult: res}, nil
}

// search runs q through the search engine. The other arguments add to it
// as clauses of the same query (starredOnly is starStatus=starred, tag is
// #tag, parent is parentField=kind:id, sort is @sort), kind and
// includeArchived scope it, and offset and limit page the hits.
func (d *DataTools) search(args QueryArgs) (*QueryResult, error) {
	words := []string{args.Q}
	var saved data.SearchOptions
	if strings.TrimSpace(args.Saved) != "" {
		refs, err := data.ParseRefs(args.Saved)
		if err != nil || len(refs) != 1 {
			return nil, fmt.Errorf("saved %q: write one record as kind:id", args.Saved)
		}
		text, opt, ok := d.store.SavedSearch(refs[0])
		if !ok {
			return nil, fmt.Errorf("saved %s: no saved query there (a record of a noun whose collection names a query field, with query text)", args.Saved)
		}
		words, saved = []string{text, args.Q}, opt
	}
	add := func(on bool, clause string) {
		if on {
			words = append(words, clause)
		}
	}
	parentField := args.ParentField
	if parentField == "" {
		parentField = "parent"
	}
	add(args.StarredOnly, data.EqClause(data.ColStarStatus, data.StarStarred))
	add(args.PinnedOnly, data.EqClause(data.ColPinStatus, data.PinPinned))
	add(args.MarkedOnly, data.EqClause(data.ColMarkStatus, data.MarkMarked))
	add(args.Tag != "", data.InClause(data.RelTag, args.Tag))
	add(args.Parent != nil, data.EqClause(parentField, data.RefText(derefRef(args.Parent))))
	add(args.Roots, data.EmptyClause(parentField))
	if args.Query != "" {
		if args.FilterField != "" {
			words = append(words, "@field:"+args.FilterField)
		}
		words = append(words, args.Query)
	}
	if args.Sort != "" {
		dir := ""
		if args.SortDesc {
			dir = "-"
		}
		words = append(words, "@sort:"+dir+args.Sort)
	}
	spec := d.store.ParseSearch(strings.Join(words, " "))
	if mode := traits.MatchMode(args.MatchMode); spec.Text.Mode == "" && mode != "" && mode != traits.MatchSubstring {
		spec.Text.Mode = mode
	}
	opt := saved
	opt.IncludeArchived = opt.IncludeArchived || args.IncludeArchived
	opt.Limit = -1
	if args.Kind != "" {
		opt.Kinds = []string{args.Kind}
	}
	if args.Project != "" {
		opt.Project = d.store.RootProjectID(strings.TrimPrefix(args.Project, data.KindTask+":"))
	}
	res, err := d.store.Search(spec, opt)
	if err != nil {
		return nil, err
	}
	hits := res.Hits
	if args.Offset > 0 {
		hits = hits[min(args.Offset, len(hits)):]
	}
	if args.Limit > 0 && len(hits) > args.Limit {
		hits = hits[:args.Limit]
	}
	out := &QueryResult{QueryResult: data.QueryResult{Items: []data.Record{}, Total: res.Total, FilterErr: res.TextErr}, Hits: []data.SearchHit{}}
	for _, h := range hits {
		out.Items = append(out.Items, h.Record)
		out.Hits = append(out.Hits, h)
	}
	return out, nil
}

func derefRef(r *core.Ref) core.Ref {
	if r == nil {
		return core.Ref{}
	}
	return *r
}
