package subsystems

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/values"
)

// fallbackRecordKinds are the stored nouns registered when the embedded
// schemas cannot be read.
var fallbackRecordKinds = []string{"task", "lane", "pane", "note", "question"}

// registerNouns fills the registry: a builder for each live UI noun, and a
// builder plus a lazy Records.Query source for each stored noun.
func (p *Prototype) registerNouns() {
	p.registry.Register("ui.page", buildPage)
	p.registry.Register("region", buildRegion)
	p.registry.Register("text", buildTextInput)
	for _, kind := range recordKinds() {
		p.registry.Register(kind, p.recordBuilder(kind))
		p.registry.RegisterSource(kind, p.recordSource(kind))
	}
}

// recordKinds names every stored noun: each embedded schema's kind.
func recordKinds() []string {
	schemas, err := data.EmbeddedSchemas()
	if err != nil || len(schemas) == 0 {
		return fallbackRecordKinds
	}
	kinds := make([]string, 0, len(schemas))
	for _, schema := range schemas {
		kinds = append(kinds, schema.Kind)
	}
	return kinds
}

// recordBuilder makes a stored record of kind through the records subsystem.
func (p *Prototype) recordBuilder(kind string) func(values.Map) (values.Instance, error) {
	return func(props values.Map) (values.Instance, error) {
		rec, err := p.records.Create(kind, props)
		if err != nil {
			return nil, err
		}
		return rec, nil
	}
}

// recordSource reads one window of kind's stored records.
func (p *Prototype) recordSource(kind string) func(offset, limit int) ([]values.Instance, int, error) {
	return pagedSource(p.records.Query, kind)
}

// pagedSource reads one window of kind's records through query, asking
// for only the pages that cover it: one page when offset is a multiple of
// limit, else the two pages the window straddles. limit <= 0 answers the
// total alone.
func pagedSource(query func(values.QuerySpec) (values.RecordSet, error), kind string) func(offset, limit int) ([]values.Instance, int, error) {
	return func(offset, limit int) ([]values.Instance, int, error) {
		offset = max(offset, 0)
		if limit <= 0 {
			set, err := query(values.QuerySpec{Kind: kind, Page: values.NewPagination(1, 1)})
			return nil, set.TotalItems(), err
		}
		first := offset/limit + 1
		skip := offset % limit
		var recs []values.Record
		total := 0
		for number := first; number <= first+min(skip, 1); number++ {
			set, err := query(values.QuerySpec{Kind: kind, Page: values.NewPagination(number, limit)})
			if err != nil {
				return nil, 0, err
			}
			recs = append(recs, set.Items()...)
			total = set.TotalItems()
		}
		recs = recs[min(skip, len(recs)):]
		items := make([]values.Instance, 0, limit)
		for _, rec := range recs[:min(limit, len(recs))] {
			items = append(items, rec)
		}
		return items, total, nil
	}
}

func buildPage(props values.Map) (values.Instance, error) {
	a := values.Args(props)
	return values.NewPage(values.PageSpec{
		ID:      a.String("id", ""),
		Title:   a.String("title", ""),
		Route:   values.Route{View: a.String("view", "")},
		FocusID: a.String("focusID", ""),
	}), nil
}

func buildRegion(props values.Map) (values.Instance, error) {
	a := values.Args(props)
	return values.NewRegion(values.RegionSpec{
		ID:       a.String("id", ""),
		Title:    a.String("title", ""),
		Kind:     values.RegionKind(a.String("kind", string(values.RegionMarkdown))),
		ViewKey:  a.String("viewKey", "markdown"),
		Markdown: a.String("markdown", ""),
	}), nil
}

func buildTextInput(props values.Map) (values.Instance, error) {
	a := values.Args(props)
	return values.NewTextInput(a.String("id", ""), a.String("label", ""), a.String("value", ""), a.String("mode", "insert"), nil, nil), nil
}
