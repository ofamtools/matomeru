package values

import (
	"encoding/json"
	"slices"
	"testing"
)

func propertyFilterRows() RecordSet {
	schema := Schema{Kind: "task", Fields: []Field{
		{Name: "title", Kind: FieldText}, {Name: "parent", Kind: FieldRef},
		{Name: "workStatus", Kind: FieldChoice, Choices: []ChoiceOption{{Value: "active", Label: "Active"}, {Value: "paused", Label: "Paused"}}},
		{Name: "starStatus", Kind: FieldChoice}, {Name: "unset", Kind: FieldText},
	}}
	return NewRecordSet([]Record{
		NewRecord(Ref{Kind: "task", ID: "a"}, schema, Map{"title": "Daily review", "workStatus": "active", "starStatus": "starred", "enabled": false}, nil, nil),
		NewRecord(Ref{Kind: "task", ID: "b"}, schema, Map{"title": "Review Deck", "parent": Ref{Kind: "task", ID: "123"}, "workStatus": "active", "starStatus": "unstarred", "enabled": true}, nil, nil),
		NewRecord(Ref{Kind: "task", ID: "c"}, schema, Map{"title": "Daily parked", "workStatus": "paused", "starStatus": "starred", "harness": "codex-sol", "contextKind": "file", "parent": Ref{}}, nil, nil),
	}, nil)
}

func TestPropertyFilterInlineSyntax(t *testing.T) {
	rows := propertyFilterRows()
	for _, tc := range []struct {
		query string
		ids   []string
	}{
		{"workStatus:ACTIVE", []string{"a", "b"}},
		{"workStatus=active", []string{"a", "b"}},
		{"workStatus!=active", []string{"c"}},
		{"-workStatus:active", []string{"c"}},
		{"parent:", []string{"a", "c"}}, {"parent:empty", []string{"a", "c"}}, {"parent:none", []string{"a", "c"}},
		{"parent:*", []string{"b"}}, {"+parent:", []string{"b"}},
		{"parent:task:123", []string{"b"}}, {"task:b", []string{"b"}},
		{`title:"Review Deck"`, []string{"b"}}, {`title='Review Deck'`, []string{"b"}},
		{"workStatus:active parent: daily", []string{"a"}},
		{"workStatus:active starStatus:starred", []string{"a"}},
		{"harness:codex-sol contextKind:file", []string{"c"}},
		{"harness:", []string{"a", "b"}}, {"unset:", []string{"a", "b", "c"}},
		{"enabled:", []string{"a", "c"}}, {"enabled:*", []string{"b"}},
		{"enabled:false", []string{"a"}}, {"parent: task:a", []string{"a"}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			var ids []string
			for _, row := range rows.Filter(FilterSpec{Query: tc.query}).Items() {
				ids = append(ids, row.Ref().ID)
			}
			if !slices.Equal(ids, tc.ids) {
				t.Fatalf("got %v, want %v", ids, tc.ids)
			}
		})
	}
}

func TestPropertyPredicatesImmutableAndSerializable(t *testing.T) {
	empty := PropertyPredicate{Field: "parent", Op: "empty"}
	active := PropertyPredicate{Field: "workStatus", Op: "eq", Value: "active"}
	base := FilterSpec{Query: "daily"}.WithPredicate(empty)
	next := base.WithPredicate(active)
	snapshot := next.Predicates()
	snapshot[0].Field = "title"
	if !slices.Equal(base.Predicates(), []PropertyPredicate{empty}) || !slices.Equal(next.Predicates(), []PropertyPredicate{empty, active}) {
		t.Fatal("predicate slice is aliased")
	}
	if n := next.WithPredicate(active); len(n.Predicates()) != 2 {
		t.Fatal("duplicate predicate")
	}
	if n := next.TogglePredicate(active); !n.equivalent(base) {
		t.Fatal("toggle did not remove predicate")
	}
	if n := base.TogglePredicate(active); !n.equivalent(next) {
		t.Fatal("toggle did not add predicate")
	}
	if n := next.RemovePredicate(empty); !slices.Equal(n.Predicates(), []PropertyPredicate{active}) {
		t.Fatal("remove changed wrong predicate")
	}
	if n := next.ClearPredicates(); len(n.Predicates()) != 0 || n.Query != "daily" {
		t.Fatal("clear changed text or retained predicates")
	}
	filter := next.And(FilterSpec{Query: "starStatus:starred"})
	raw, err := json.Marshal(filter)
	if err != nil {
		t.Fatal(err)
	}
	var decoded FilterSpec
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.equivalent(filter) || propertyFilterRows().Filter(decoded).Len() != 1 {
		t.Fatalf("roundtrip changed filter: %s", raw)
	}
	if !(FilterSpec{}).WithPredicate(empty).Active() {
		t.Fatal("predicate-only filter is inactive")
	}
}

func TestPropertyFilterQuotedLiteralsAndModes(t *testing.T) {
	rows := NewRecordSet([]Record{NewRecord(Ref{Kind: "note", ID: "x"}, Schema{}, Map{"title": `Review "Deck"`, "value": "empty"}, nil, nil)}, nil)
	for _, query := range []string{`title:"Review \"Deck\""`, `value:"empty"`} {
		if rows.Filter(FilterSpec{Query: query}).Len() != 1 {
			t.Fatalf("quoted literal %s failed", query)
		}
	}
	for _, filter := range []FilterSpec{{Query: `^Review\s+"Deck"$`, Mode: MatchRegex}, {Query: "rvdk", Mode: MatchFuzzy}} {
		if rows.Filter(filter).Len() != 1 {
			t.Fatalf("plain query mode changed: %+v", filter)
		}
	}
}

func TestPossibleValuesWithEmptyAndCompleteFields(t *testing.T) {
	rows := propertyFilterRows()
	options := rows.PossibleValuesWithEmpty("parent")
	if !slices.Contains(options, ChoiceOption{Value: "", Label: "(empty)", Count: 2}) || !slices.Contains(options, ChoiceOption{Value: "task:123", Label: "task:123", Count: 1}) {
		t.Fatalf("values=%+v", options)
	}
	filtered := rows.Filter(FilterSpec{Query: "harness:no-such-value"})
	if filtered.Len() != 0 || !slices.ContainsFunc(filtered.AllFields(), func(f Field) bool { return f.Name == "harness" }) {
		t.Fatal("empty result lost extra property vocabulary")
	}
	options = filtered.PossibleValues("workStatus")
	if len(options) != 2 || options[0].Count != 0 {
		t.Fatalf("empty set lost declared choices: %+v", options)
	}
}

func TestPropertyFilterAcrossLocalPagesAndGroups(t *testing.T) {
	rows := propertyFilterRows()
	page, err := rows.Page(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	empty := FilterSpec{Query: "parent:"}
	for _, nav := range []Nav{NewNav("Paged", page).WithFilter(empty), NewNav("Local", rows).WithFilter(empty)} {
		paged, err := nav.GoToPage(2, 1)
		if err != nil {
			t.Fatal(err)
		}
		if selected, ok := paged.Selected(); !ok || selected.Ref().ID != "c" || paged.Items().TotalItems() != 2 {
			t.Fatalf("filter lost when paging: %v", paged.VisibleItems().Items())
		}
	}
	first, _ := rows.At(0)
	third, _ := rows.At(2)
	grouped := NewGroupedNav("Groups", NewGroup("without extra", NewRecordSet([]Record{first}, nil)), NewGroup("with extra", NewRecordSet([]Record{third}, nil)))
	grouped = grouped.WithFilter(FilterSpec{Query: "harness:"})
	if selected, ok := grouped.Selected(); !ok || selected.Ref().ID != "a" || grouped.VisibleItems().Len() != 1 {
		t.Fatal("group omitted records without another group's extra property")
	}
	groups := NewGroupedNav("Paged groups", NewGroup("all", page)).WithFilter(empty)
	if groups.VisibleItems().Len() != 2 {
		t.Fatalf("group filter only read first page: %d", groups.VisibleItems().Len())
	}
}

func TestPropertyValueCountsFollowCaseInsensitiveEquality(t *testing.T) {
	rows := NewRecordSet([]Record{
		NewRecord(Ref{Kind: "x", ID: "1"}, Schema{}, Map{"state": "Active"}, nil, nil),
		NewRecord(Ref{Kind: "x", ID: "2"}, Schema{}, Map{"state": "active"}, nil, nil),
	}, nil)
	for _, option := range rows.PossibleValuesWithEmpty("state") {
		want := rows.Filter(FilterSpec{}.WithPredicate(PropertyPredicate{Field: "state", Op: "eq", Value: option.Value})).Len()
		if option.Count != want {
			t.Fatalf("count=%d match=%d for %q", option.Count, want, option.Value)
		}
	}
}

func TestPropertyValueCountsShareRawAndUnicodeSemantics(t *testing.T) {
	rows := NewRecordSet([]Record{
		NewRecord(Ref{Kind: "x", ID: "1"}, Schema{}, Map{"value": "σ"}, nil, nil),
		NewRecord(Ref{Kind: "x", ID: "2"}, Schema{}, Map{"value": "ς"}, nil, nil),
		NewRecord(Ref{Kind: "x", ID: "3"}, Schema{Fields: []Field{{Name: "value", Kind: FieldList}}}, Map{"value": []string{"a", "b"}}, nil, nil),
		NewRecord(Ref{Kind: "x", ID: "4"}, Schema{}, Map{"value": "[a b]"}, nil, nil),
	}, nil)
	for _, option := range rows.PossibleValues("value") {
		want := rows.Filter(FilterSpec{}.WithPredicate(PropertyPredicate{Field: "value", Op: "eq", Value: option.Value})).Len()
		if option.Count != want {
			t.Fatalf("%s count %d, want %d", option.Value, option.Count, want)
		}
	}
}

func TestPropertyFilterRefreshesSavedSources(t *testing.T) {
	rows := propertyFilterRows()
	page, _ := rows.Page(1, 1)
	old, _ := rows.At(0)
	fresh := NewRecord(old.Ref(), old.Schema(), Map{"title": "Changed", "workStatus": "paused"}, nil, nil)
	for _, nav := range []Nav{NewNav("Paged", page), NewGroupedNav("Grouped", NewGroup("All", rows))} {
		nav = nav.refreshRecord(old.Ref(), fresh).WithFilter(FilterSpec{Query: "title:Changed"})
		selected, ok := nav.Selected()
		if !ok || selected.Title() != "Changed" || nav.VisibleItems().Len() != 1 {
			t.Fatal("filter restored stale source snapshot")
		}
	}
}

func TestPropertyFacetCountsPreserveMixedFreeTextTerms(t *testing.T) {
	schema := Schema{Fields: []Field{{Name: "workStatus"}, {Name: "title"}, {Name: "description"}}}
	rows := NewRecordSet([]Record{
		NewRecord(Ref{Kind: "task", ID: "a"}, schema, Map{"title": "daily", "description": "review", "workStatus": "active"}, nil, nil),
		NewRecord(Ref{Kind: "task", ID: "b"}, schema, Map{"title": "daily review", "workStatus": "paused"}, nil, nil),
	}, nil)
	nav := NewNav("Tasks", rows).WithFilter(FilterSpec{Query: "workStatus:active daily review"})
	if nav.VisibleItems().Len() != 1 {
		t.Fatal("mixed query baseline")
	}
	options, err := nav.FilterValues("workStatus")
	if err != nil {
		t.Fatal(err)
	}
	if options.Len() != 2 {
		t.Fatalf("facet changed AND terms to a phrase: %d", options.Len())
	}
}
