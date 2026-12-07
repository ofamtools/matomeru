package search

import (
	"math"
	"slices"
	"testing"

	"ofam.dev/matomeru/subsystems/values"
)

func TestQueryPlanOwnsSpec(t *testing.T) {
	spec := values.QuerySpec{
		Query: "body:hello", Where: values.Map{"archiveStatus": "archived"},
		Hops: []string{"parent"}, Page: values.NewPagination(2, 3),
	}
	plan := New().Plan(spec)
	delete(spec.Where, "archiveStatus")
	spec.Hops[0] = "other"
	*spec.Page = *values.NewPagination(4, 5)
	copy := plan.Spec()
	if copy.Where["archiveStatus"] != "archived" || copy.Hops[0] != "parent" || copy.Page.PageNumber() != 2 {
		t.Fatalf("input mutated plan: %+v", copy)
	}
	delete(copy.Where, "archiveStatus")
	copy.Hops[0] = "changed"
	*copy.Page = *values.NewPagination(7, 8)
	if !plan.IncludesArchived() || !plan.IsPaged() || !plan.IsTextSearch() || plan.CanStorePage() || CanStorePage(plan.Spec()) {
		t.Fatal("unexpected query classification")
	}
	if page := plan.Page(); page.PageNumber() != 2 || page.MaxSize() != 3 || plan.Spec().Hops[0] != "parent" {
		t.Fatalf("query read changed spec's page or hops: %+v", plan.Spec())
	}
	if !CanStorePage(values.QuerySpec{SortBy: "title", Page: values.NewPagination(1, 3)}) {
		t.Fatal("store-only sort should permit store paging")
	}
	if !NewPlan(values.QuerySpec{Where: values.Map{"archivedAt": ""}}).IncludesArchived() {
		t.Fatal("archivedAt condition should include archived records")
	}
}

type relationReader struct {
	values.GraphReader
}

func (relationReader) Related(from values.Ref, kind string) ([]values.Record, error) {
	return []values.Record{values.NewRecord(values.Ref{Kind: kind, ID: from.ID + "-parent"}, values.Schema{}, nil, nil, nil)}, nil
}

func TestRefineOrdersOperations(t *testing.T) {
	rows := values.NewRecordSet([]values.Record{
		record("first", "Zebra", "open"),
		record("filtered", "Aardvark", "closed"),
		record("sorted", "Bear", "open"),
	}, relationReader{})
	spec := values.QuerySpec{Where: values.Map{"status": "open"}, SortBy: "title", Hops: []string{"parent"}}
	plan := NewPlan(spec)
	for _, tc := range []struct {
		name          string
		alreadySorted bool
		want          string
	}{
		{"sort fetched matches", false, "sorted"},
		{"keep store order", true, "first"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			related := plan.Refine(rows, tc.alreadySorted, 1)
			rec, ok := related.First()
			if !ok || related.Len() != 1 || rec.Ref().ID != tc.want+"-parent" {
				t.Fatalf("refined result = %+v with %d rows", rec.Ref(), related.Len())
			}
			mirror, _ := Refine(spec, rows, tc.alreadySorted, 1).First()
			if mirror.Ref() != rec.Ref() {
				t.Fatalf("mirror result = %+v, want %+v", mirror.Ref(), rec.Ref())
			}
		})
	}
}

func TestCutPageClonesAndBounds(t *testing.T) {
	rows := []values.Record{record("one", "", ""), record("two", "", ""), record("three", "", "")}
	plan := NewPlan(values.QuerySpec{Page: values.NewPagination(2, 2)})
	page := plan.CutPage(rows)
	if len(page) != 1 || page[0].Ref().ID != "three" {
		t.Fatalf("second page = %v", page)
	}
	page[0] = values.Record{}
	if rows[2].Ref().ID != "three" {
		t.Fatal("page aliases the input slice")
	}
	if page := NewPlan(values.QuerySpec{Page: values.NewPagination(math.MaxInt, 2)}).CutPage(rows); len(page) != 0 {
		t.Fatalf("out-of-range page has %d records", len(page))
	}
	unpaged := NewPlan(values.QuerySpec{})
	if unpaged.IsPaged() || len(unpaged.CutPage(rows)) != 3 {
		t.Fatal("unpaged query dropped rows")
	}
}

func TestFuzzyMatcherRanksStableCaseInsensitiveRuneMatches(t *testing.T) {
	m := NewMatcher("  Éb  ")
	candidates := []string{"É--B", "préB", "ÉbX", "É-B", "éb", "ÉbY", "Eb"}
	want := []string{"éb", "ÉbX", "ÉbY", "préB", "É-B", "É--B"}
	if m.Empty() || m.Query() != "  Éb  " || m.Score("Eb") != 0 || !m.Matches("É-b") || !Matches("éb", "É-b") {
		t.Fatal("matcher classification failed")
	}
	if got := m.Rank(candidates); !slices.Equal(got, want) {
		t.Fatalf("rank = %q, want %q", got, want)
	}
	if got := Rank("éb", candidates); !slices.Equal(got, want) {
		t.Fatalf("rank mirror = %q, want %q", got, want)
	}
	ranked := NewMatcher(" ").Rank(candidates)
	if !slices.Equal(ranked, candidates) || !NewMatcher(" ").Empty() {
		t.Fatal("empty query should keep every candidate in input order")
	}
	ranked[0] = "changed"
	if candidates[0] != "É--B" {
		t.Fatal("rank aliased the input slice")
	}
}

func record(id, title, status string) values.Record {
	return values.NewRecord(values.Ref{Kind: "note", ID: id}, values.Schema{},
		values.Map{"title": title, "status": status}, nil, nil)
}
