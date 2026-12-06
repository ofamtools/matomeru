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
	p.Registry.Register("ui.page", buildPage)
	p.Registry.Register("region", buildRegion)
	p.Registry.Register("text", buildTextInput)
	for _, kind := range recordKinds() {
		p.Registry.Register(kind, p.recordBuilder(kind))
		p.Registry.RegisterSource(kind, p.recordSource(kind))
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

// recordBuilder makes a stored record of kind through the records facade.
func (p *Prototype) recordBuilder(kind string) func(values.Map) (values.Instance, error) {
	return func(props values.Map) (values.Instance, error) {
		rec, err := p.Records.Create(kind, props)
		if err != nil {
			return nil, err
		}
		return rec, nil
	}
}

// recordSource reads one window of kind's records. The query runs only when
// a page is asked for; the window is cut from its result.
func (p *Prototype) recordSource(kind string) func(offset, limit int) ([]values.Instance, int, error) {
	return func(offset, limit int) ([]values.Instance, int, error) {
		set, err := p.Records.Query(values.QuerySpec{Kind: kind})
		if err != nil {
			return nil, 0, err
		}
		recs := set.Items()
		total := len(recs)
		start := min(max(offset, 0), total)
		end := min(start+max(limit, 0), total)
		items := make([]values.Instance, 0, end-start)
		for _, rec := range recs[start:end] {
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
