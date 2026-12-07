package records

import (
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext/sqlite"
	"ofam.dev/matomeru/subsystems/search"
	"ofam.dev/matomeru/subsystems/values"
)

// Query returns the live records selected by spec. A plain paged query
// lets SQLite count and cut the page before any records are projected.
func (e *engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
	set, err := e.query(search.NewPlan(spec))
	if err != nil {
		return values.RecordSet{}, fmt.Errorf("records: query: %w", err)
	}
	return set, nil
}

func (e *engine) query(plan search.QueryPlan) (values.RecordSet, error) {
	if plan.IsPaged() && plan.CanStorePage() {
		return e.queryPagedInStore(plan)
	}
	return e.queryRefined(plan)
}

func (e *engine) queryPagedInStore(plan search.QueryPlan) (values.RecordSet, error) {
	q, page := currentQuery(plan), plan.Page()
	q.Limit, q.Offset = page.MaxSize(), page.Offset()
	res, err := e.store.QueryCurrent(q)
	if err != nil {
		return values.RecordSet{}, err
	}
	schema, _ := e.Schema(plan.Spec().Kind)
	return values.NewPagedRecordSet(e.projector().records(res.Items), e, plan.Spec(), page, res.Total).WithFields(schema.Fields), nil
}

// Paged refinement needs the full result for its total. An unpaged query
// applies its requested limit before walking relations.
func (e *engine) queryRefined(plan search.QueryPlan) (values.RecordSet, error) {
	spec := plan.Spec()
	limit := spec.Limit
	if plan.IsPaged() {
		limit = 0
	}
	set, err := e.refined(plan, limit)
	if err != nil {
		return values.RecordSet{}, err
	}
	if plan.IsPaged() {
		return values.NewPagedRecordSet(plan.CutPage(set.Items()), e, spec, plan.Page(), set.Len()).WithFields(set.AllFields()), nil
	}
	return values.NewQueriedRecordSet(set.Items(), e, spec).WithFields(set.AllFields()), nil
}

func (e *engine) refined(plan search.QueryPlan, limit int) (values.RecordSet, error) {
	recs, sorted, err := e.fetch(plan)
	if err != nil {
		return values.RecordSet{}, err
	}
	schema, _ := e.Schema(plan.Spec().Kind)
	set := values.NewRecordSet(e.projector().records(recs), e).WithFields(schema.Fields)
	return plan.Refine(set, sorted, limit).WithFields(set.AllFields()), nil
}

// fetch reports whether the store returned the candidates in the requested order.
func (e *engine) fetch(plan search.QueryPlan) ([]data.Record, bool, error) {
	if plan.IsTextSearch() {
		recs, err := e.searchCandidates(plan)
		return recs, false, err
	}
	res, err := e.store.QueryCurrent(currentQuery(plan))
	return res.Items, true, err
}

func currentQuery(plan search.QueryPlan) sqlite.Query {
	spec := plan.Spec()
	return sqlite.Query{
		Kind: spec.Kind, SortField: spec.SortBy, SortDesc: spec.Desc,
		IncludeArchived: plan.IncludesArchived(),
	}
}

func (e *engine) searchCandidates(plan search.QueryPlan) ([]data.Record, error) {
	spec := plan.Spec()
	opt := sqlite.SearchOptions{Limit: -1, IncludeArchived: plan.IncludesArchived()}
	if spec.Kind != "" {
		opt.Kinds = []string{spec.Kind}
	}
	res, err := e.store.SearchText(spec.Query, opt)
	recs := make([]data.Record, len(res.Hits))
	for i, hit := range res.Hits {
		recs[i] = hit.Record
	}
	return recs, err
}
