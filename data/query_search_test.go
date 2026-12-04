package data

import (
	"slices"
	"testing"
	"time"

	"ofam.dev/ochazuke/core"
)

// searchFixture is a store with four nouns (task and note built in, a
// user-defined recipe, a served fake.tool), tags, a star, a pin, an archived
// record, notes about tasks under a project (relations two levels deep), and
// controlled update times. names maps a short name to each record's ref.
func searchFixture(t *testing.T) (*Store, map[string]core.Ref, time.Time) {
	t.Helper()
	s := openTest(t)
	s.Registry().Register(
		Schema{Kind: "recipe", Title: "Recipe", Plural: "Recipes", SummaryField: "title", Fields: []FieldSpec{
			{Name: "title", Type: core.ParamString},
			{Name: "servings", Type: core.ParamInt},
			{Name: "cuisine", Type: core.ParamString, Enum: []string{"thai", "italian"}},
		}},
		Schema{Kind: "fake.tool", Title: "Tool", Plural: "Tools", SummaryField: "title", RecordSource: "fake", Fields: []FieldSpec{
			{Name: "title", Type: core.ParamString},
			{Name: "task", Type: core.ParamRef, RefKinds: []string{KindTask}},
		}},
	)
	names := map[string]core.Ref{}
	add := func(name, kind string, fields map[string]any) core.Ref {
		ref := create(t, s, kind, fields).Ref()
		names[name] = ref
		return ref
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	proj := add("proj", KindTask, map[string]any{"title": "Platform"})
	t1 := add("t1", KindTask, map[string]any{"title": "Fix auth login", "priority": "P1", "workStatus": "active", "parent": proj})
	t2 := add("t2", KindTask, map[string]any{"title": "Write docs", "priority": "P2", "workStatus": "done", "parent": proj})
	t3 := add("t3", KindTask, map[string]any{"title": "Old migration", "priority": "P1"})
	n1 := add("n1", KindNote, map[string]any{"title": "Auth notes"})
	n2 := add("n2", KindNote, map[string]any{"title": "Docs draft"})
	n3 := add("n3", KindNote, map[string]any{"title": "Loose idea"})
	n4 := add("n4", KindNote, map[string]any{"title": "Auth follow-up"})
	r1 := add("r1", "recipe", map[string]any{"title": "Curry", "servings": 4, "cuisine": "thai"})
	add("r2", "recipe", map[string]any{"title": "Pasta", "servings": 2, "cuisine": "italian"})
	for _, rel := range [][2]core.Ref{{n1, t1}, {n4, t1}, {n2, t2}} {
		_, _, err := s.Relate(RelateInput{From: rel[0], Kind: RelAbout, To: rel[1]}, owner)
		must(err)
	}
	for ref, tags := range map[core.Ref][]string{t1: {"urgent"}, n1: {"urgent", "backend"}, r1: {"backend"}} {
		for _, tag := range tags {
			_, err := s.Tag(ref, tag, owner)
			must(err)
		}
	}
	_, _, err := s.Star(t1, owner)
	must(err)
	_, err = s.Pin(n3, owner)
	must(err)
	_, _, err = s.Archive(t3, owner)
	must(err)
	now := time.Now().UTC()
	_, err = s.db.Exec("UPDATE records SET updated_at = ? WHERE kind = ? AND id = ?", now.AddDate(0, 0, -30).UnixNano(), t2.Kind, t2.ID)
	must(err)
	// The served tool records: one points at t1, one at nothing.
	names["toolA"] = core.Ref{Kind: "fake.tool", ID: "auth-cli"}
	names["toolB"] = core.Ref{Kind: "fake.tool", ID: "lint"}
	s.SetExternalReader(fakeReader{"fake.tool": {
		{Kind: "fake.tool", ID: "auth-cli", Fields: map[string]any{"title": "auth-cli", "task": map[string]any{"kind": t1.Kind, "id": t1.ID}}, ArchiveStatus: ArchiveActive, CreatedAt: now, UpdatedAt: now},
		{Kind: "fake.tool", ID: "lint", Fields: map[string]any{"title": "lint"}, ArchiveStatus: ArchiveActive, CreatedAt: now, UpdatedAt: now},
	}})
	return s, names, now
}

// TestSearchAcrossNouns runs each query over the fixture with the store's
// pushdown and again with Go alone, and wants the same records both ways.
func TestSearchAcrossNouns(t *testing.T) {
	s, names, now := searchFixture(t)
	tenDaysAgo := now.AddDate(0, 0, -10).Format("2006-01-02")
	cases := []struct {
		name string
		q    string
		opt  SearchOptions
		want []string // short names, any order
	}{
		{"plain word across nouns", "auth", SearchOptions{}, []string{"t1", "n1", "n4", "toolA"}},
		{"kind restriction by clause", "kind:task,note auth", SearchOptions{}, []string{"t1", "n1", "n4"}},
		{"kind restriction by option", "a", SearchOptions{Kinds: []string{"recipe"}}, []string{"r1", "r2"}},
		{"in on an enum", "priority:P1", SearchOptions{}, []string{"t1"}},
		{"archived read when asked", "priority:P1", SearchOptions{IncludeArchived: true}, []string{"t1", "t3"}},
		{"archived read when named", "archiveStatus:archived", SearchOptions{}, []string{"t3"}},
		{"equals", "priority=P2", SearchOptions{}, []string{"t2"}},
		{"contains", "title~curr", SearchOptions{}, []string{"r1"}},
		{"prefix", "title^Fix", SearchOptions{}, []string{"t1"}},
		{"regex per clause", "title~/^(pasta|curry)$/", SearchOptions{}, []string{"r1", "r2"}},
		{"greater than, a field other nouns lack", "servings>3", SearchOptions{}, []string{"r1"}},
		{"between", "servings:1..3", SearchOptions{}, []string{"r2"}},
		{"field one noun lacks is no error", "cuisine:thai", SearchOptions{}, []string{"r1"}},
		{"relative date", "kind:task updatedAt:7d", SearchOptions{}, []string{"proj", "t1"}},
		{"date before", "kind:task updatedAt<" + tenDaysAgo, SearchOptions{}, []string{"t2"}},
		{"empty", "kind:task priority:", SearchOptions{}, []string{"proj"}},
		{"not empty", "kind:task !priority:", SearchOptions{}, []string{"t1", "t2"}},
		{"tag", "tag:urgent", SearchOptions{}, []string{"t1", "n1"}},
		{"tag on an undeclared relation", "tag:backend", SearchOptions{}, []string{"n1", "r1"}},
		{"hashtag shorthand", "#urgent", SearchOptions{}, []string{"t1", "n1"}},
		{"negated hashtag shorthand", "#backend !#urgent", SearchOptions{}, []string{"r1"}},
		{"all tags", "tag:all(urgent,backend)", SearchOptions{}, []string{"n1"}},
		{"universal star", "starStatus:starred", SearchOptions{}, []string{"t1"}},
		{"universal pin", "pinStatus:pinned", SearchOptions{}, []string{"n3"}},
		{"dotted relation path", "about.priority:P1", SearchOptions{}, []string{"n1", "n4"}},
		{"two hops", "about.parent.title:platform", SearchOptions{}, []string{"n1", "n2", "n4"}},
		{"path through a served record's reference", "kind:fake.tool task.title~auth", SearchOptions{}, []string{"toolA"}},
		{"reference by title", "parent:Platform", SearchOptions{}, []string{"t1", "t2"}},
		{"root", "kind:task root:Platform", SearchOptions{}, []string{"proj", "t1", "t2"}},
		{"relation exists", "kind:note !about:", SearchOptions{}, []string{"n1", "n2", "n4"}},
		{"relation missing", "kind:note about:", SearchOptions{}, []string{"n3"}},
		{"count over a relation", "kind:task about>1", SearchOptions{}, []string{"t1"}},
		{"OR group", "( cuisine:thai | priority:P2 )", SearchOptions{}, []string{"r1", "t2"}},
		{"NOT group", "kind:note ! ( tag:urgent )", SearchOptions{}, []string{"n2", "n3", "n4"}},
		{"NOT clause", "kind:recipe !cuisine:thai", SearchOptions{}, []string{"r2"}},
		{"served only by text", "lint", SearchOptions{}, []string{"toolB"}},
		{"stored only", "auth", SearchOptions{StoredOnly: true}, []string{"t1", "n1", "n4"}},
		{"colon text stays text", "see http://x", SearchOptions{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.opt.Now = now
			want := make([]core.Ref, 0, len(tc.want))
			for _, n := range tc.want {
				want = append(want, names[n])
			}
			for _, push := range []bool{true, false} {
				res, err := s.search(s.ParseSearch(tc.q), tc.opt, push)
				if err != nil {
					t.Fatal(err)
				}
				var got []core.Ref
				for _, h := range res.Hits {
					got = append(got, h.Ref)
				}
				if !sameRefs(got, want) {
					t.Errorf("%q (pushdown %v) = %v, want %v (%v); pushed %v", tc.q, push, nameOf(names, got), tc.want, res.Spec, res.Pushed)
				}
			}
		})
	}
}

// The limit keeps the first matches in order and Total counts them all;
// @sort orders; a hit names its title and what matched.
func TestSearchLimitOrderAndRow(t *testing.T) {
	s, names, now := searchFixture(t)
	res, err := s.SearchText("kind:note", SearchOptions{Limit: 2, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 4 || len(res.Hits) != 2 {
		t.Fatalf("limit: total %d, hits %d, want 4 and 2", res.Total, len(res.Hits))
	}
	if len(res.Pushed) == 0 {
		t.Errorf("kind: clause was not pushed down")
	}
	res, err = s.SearchText("kind:recipe @sort:-servings", SearchOptions{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{res.Hits[0].Title, res.Hits[1].Title}; !slices.Equal(got, []string{"Curry", "Pasta"}) {
		t.Errorf("@sort:-servings = %v", got)
	}
	res, err = s.SearchText("curry tag:backend", SearchOptions{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) != 1 || res.Hits[0].Ref != names["r1"] {
		t.Fatalf("curry tag:backend = %+v", res.Hits)
	}
	if h := res.Hits[0]; h.Title != "Curry" || !slices.Contains(h.Matched, "tag") || !slices.Contains(h.Matched, "title") {
		t.Errorf("row = title %q matched %v, want Curry with tag and title", h.Title, h.Matched)
	}
}

// A path deeper than the depth reads empty, and a walk through a cycle of
// references ends without reaching a record twice.
func TestSearchPathDepthAndCycle(t *testing.T) {
	s, names, now := searchFixture(t)
	count := func(q string, opt SearchOptions) int {
		t.Helper()
		opt.Now = now
		res, err := s.SearchText(q, opt)
		if err != nil {
			t.Fatal(err)
		}
		return res.Total
	}
	if got := count("about.parent.title:platform", SearchOptions{PathDepth: 1}); got != 0 {
		t.Errorf("a two-hop path with depth 1 matched %d", got)
	}
	if got := count("about.parent.title:platform", SearchOptions{PathDepth: 2}); got != 3 {
		t.Errorf("a two-hop path with depth 2 matched %d, want 3", got)
	}
	// proj's parent is t1, whose parent is proj: a cycle.
	if _, _, err := s.Patch(PatchInput{Ref: names["proj"], Fields: map[string]any{"parent": names["t1"]}}, owner); err != nil {
		t.Fatal(err)
	}
	// t2 -> proj -> t1 matches; t1 -> proj -> t1 would reach t1 twice.
	if got := count("kind:task parent.parent.title:fix", SearchOptions{}); got != 1 {
		t.Errorf("parent.parent.title:fix = %d matches, want t2 alone", got)
	}
	if got := count("kind:task parent.title~fix", SearchOptions{}); got != 1 {
		t.Errorf("proj's parent t1: %d matches, want 1", got)
	}
	if got := count("kind:task root:", SearchOptions{}); got != 0 {
		t.Errorf("root through a cycle: %d records with no root", got)
	}
}

func sameRefs(a, b []core.Ref) bool {
	key := func(r core.Ref) string { return RefText(r) }
	as, bs := make([]string, len(a)), make([]string, len(b))
	for i, r := range a {
		as[i] = key(r)
	}
	for i, r := range b {
		bs[i] = key(r)
	}
	slices.Sort(as)
	slices.Sort(bs)
	return slices.Equal(as, bs)
}

func nameOf(names map[string]core.Ref, refs []core.Ref) []string {
	var out []string
	for _, r := range refs {
		label := RefText(r)
		for n, ref := range names {
			if ref == r {
				label = n
			}
		}
		out = append(out, label)
	}
	slices.Sort(out)
	return out
}
