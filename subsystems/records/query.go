package records

import (
	"fmt"
	"slices"
	"sort"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext/sqlite"
	"ofam.dev/matomeru/subsystems/values"
)

// archiveFields are the properties whose mention in a query's Where reads
// archived records too, as a search that names them does.
var archiveFields = []string{data.ColArchiveStatus, data.ColArchivedAt}

// Query answers spec as a live RecordSet. Query text runs through the
// store's search (its full query syntax); without it the store lists Kind
// in SortBy order. Where then keeps the records whose property equals the
// given value and Hops walks relations from what is left.
//
// spec.Page == nil is unpaged: every matching row (cut to Limit, when set,
// before Hops). A non-nil Page answers that one page with the result's
// total count. With no Query, Where or Hops the store itself cuts the page,
// and when it has no field sort either it runs COUNT(*) and LIMIT/OFFSET in
// SQLite, so only the page's rows are decoded.
func (e *engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
	if spec.Page == nil {
		items, err := e.refined(spec, spec.Limit)
		if err != nil {
			return values.RecordSet{}, fmt.Errorf("records: query: %w", err)
		}
		return values.NewQueriedRecordSet(items, e, spec), nil
	}
	page := *spec.Page
	if storePages(spec) {
		res, err := e.store.QueryCurrent(sqlite.Query{
			Kind: spec.Kind, SortField: spec.SortBy, SortDesc: spec.Desc,
			IncludeArchived: readsArchived(spec), Limit: page.MaxSize(), Offset: page.Offset(),
		})
		if err != nil {
			return values.RecordSet{}, fmt.Errorf("records: query: %w", err)
		}
		return values.NewPagedRecordSet(e.projector().records(res.Items), e, spec, page, res.Total), nil
	}
	items, err := e.refined(spec, 0)
	if err != nil {
		return values.RecordSet{}, fmt.Errorf("records: query: %w", err)
	}
	start := min(page.Offset(), len(items))
	return values.NewPagedRecordSet(items[start:min(start+page.MaxSize(), len(items))], e, spec, page, len(items)), nil
}

// storePages reports whether the store can cut spec's page itself: nothing
// in spec filters or walks in Go after the store has answered.
func storePages(spec values.QuerySpec) bool {
	return spec.Query == "" && len(spec.Where) == 0 && len(spec.Hops) == 0
}

// readsArchived reports whether spec's Where names an archive property.
func readsArchived(spec values.QuerySpec) bool {
	return slices.ContainsFunc(archiveFields, func(name string) bool { _, ok := spec.Where[name]; return ok })
}

// refined returns every record spec selects, in order: fetched, filtered
// by Where, sorted by SortBy, cut to limit (when > 0) and walked along Hops.
func (e *engine) refined(spec values.QuerySpec, limit int) ([]values.Record, error) {
	recs, sorted, err := e.fetch(spec)
	if err != nil {
		return nil, err
	}
	set := values.NewRecordSet(e.projector().records(recs), e)
	for _, field := range sortedKeys(spec.Where) {
		set = set.Where(field, spec.Where[field])
	}
	if spec.SortBy != "" && !sorted {
		set = set.SortBy(spec.SortBy, spec.Desc)
	}
	set = set.Limit(limit)
	if len(spec.Hops) > 0 {
		set = set.Related(spec.Hops...)
	}
	return set.Items(), nil
}

// fetch reads all of spec's candidate records, and reports whether the
// store already put them in spec's order.
func (e *engine) fetch(spec values.QuerySpec) ([]data.Record, bool, error) {
	archived := readsArchived(spec)
	if spec.Query != "" {
		opt := sqlite.SearchOptions{Limit: -1, IncludeArchived: archived}
		if spec.Kind != "" {
			opt.Kinds = []string{spec.Kind}
		}
		res, err := e.store.SearchText(spec.Query, opt)
		recs := make([]data.Record, len(res.Hits))
		for i, hit := range res.Hits {
			recs[i] = hit.Record
		}
		return recs, false, err
	}
	res, err := e.store.QueryCurrent(sqlite.Query{
		Kind: spec.Kind, SortField: spec.SortBy, SortDesc: spec.Desc, IncludeArchived: archived,
	})
	return res.Items, true, err
}

func sortedKeys(m values.Map) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
