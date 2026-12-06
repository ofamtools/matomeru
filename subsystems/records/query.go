package records

import (
	"fmt"
	"slices"
	"sort"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/values"
)

// archiveFields are the properties whose mention in a query's Where reads
// archived records too, as a search that names them does.
var archiveFields = []string{data.ColArchiveStatus, data.ColArchivedAt}

// Query answers spec as a live RecordSet. Query text runs through the
// store's search (its full query syntax); without it the store lists Kind
// in SortBy order. Where then keeps the records whose property equals the
// given value, Limit cuts, and Hops walks relations from what is left.
func (e *Engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
	recs, sorted, err := e.fetch(spec)
	if err != nil {
		return values.RecordSet{}, fmt.Errorf("records: query: %w", err)
	}
	set := values.NewRecordSet(e.projector().records(recs), e)
	for _, field := range sortedKeys(spec.Where) {
		set = set.Where(field, spec.Where[field])
	}
	if spec.SortBy != "" && !sorted {
		set = set.SortBy(spec.SortBy, spec.Desc)
	}
	set = set.Limit(spec.Limit)
	if len(spec.Hops) > 0 {
		set = set.Related(spec.Hops...)
	}
	return set, nil
}

// fetch reads spec's candidate records, and reports whether the store
// already put them in spec's order.
func (e *Engine) fetch(spec values.QuerySpec) ([]data.Record, bool, error) {
	archived := slices.ContainsFunc(archiveFields, func(name string) bool { _, ok := spec.Where[name]; return ok })
	if spec.Query != "" {
		opt := data.SearchOptions{Limit: -1, IncludeArchived: archived}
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
	res, err := e.store.QueryCurrent(data.Query{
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
