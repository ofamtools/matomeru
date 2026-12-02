package data

import (
	"strings"
	"testing"

	"ofam.dev/ochazuke/core"
)

// seedOrderedContext makes context records with sighting counts: two
// unmarked records of one canonKey in two panes (9 sightings in all), one
// unmarked record seen once, and official, pinned and starred records.
func seedOrderedContext(t *testing.T, s *Store) map[string]string {
	t.Helper()
	ids := map[string]string{}
	add := func(name, canon, pane string, occ int, extra map[string]any) {
		fields := map[string]any{"title": name, "value": "https://example.com/" + name, "canonKey": canon, ContextOccurrencesField: occ}
		if pane != "" {
			fields["pane"] = core.Ref{Kind: KindPane, ID: pane}
		}
		for k, v := range extra {
			fields[k] = v
		}
		ids[name] = create(t, s, KindContext, fields).ID
	}
	add("busy-p1", "url:busy", "p1", 5, nil)
	add("busy-p2", "url:busy", "p2", 4, nil)
	add("official", "url:official", "", 2, map[string]any{"official": true})
	add("starred", "url:starred", "", 7, nil)
	add("pinned", "url:pinned", "", 1, map[string]any{"pinned": true})
	add("once", "url:once", "", 1, nil)
	if _, _, err := s.Star(core.Ref{Kind: KindContext, ID: ids["starred"]}, owner); err != nil {
		t.Fatal(err)
	}
	return ids
}

func orderedTitles(t *testing.T, s *Store) string {
	t.Helper()
	res, err := s.Query(Query{Kind: KindContext})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.OrderRecords(KindContext, res.Items); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, rec := range res.Items {
		out = append(out, rec.Text("title"))
	}
	return strings.Join(out, " ")
}

func TestContextOrderingMarkedFirstByOccurrences(t *testing.T) {
	s := openTest(t)
	seedOrderedContext(t, s)
	if got := s.OrderingName(KindContext); got != "occurrence" {
		t.Fatalf("default ordering = %q, want occurrence", got)
	}
	// Marked (official, pinned, starred) first, then the rest; each group by
	// sightings across panes (busy: 5+4), ties by last seen, title.
	want := "starred official pinned busy-p1 busy-p2 once"
	if got := orderedTitles(t, s); got != want {
		t.Errorf("occurrence order = %q, want %q", got, want)
	}

	// context.sort=recent: official, pinned, starred, then newest update.
	s.SetOrderingChoices(map[string]string{KindContext: "recent"})
	want = "official pinned starred once busy-p2 busy-p1"
	if got := orderedTitles(t, s); got != want {
		t.Errorf("recent order = %q, want %q", got, want)
	}
}

func TestPromptContextBlockFollowsOrdering(t *testing.T) {
	s := openTest(t)
	seedOrderedContext(t, s)
	block, err := s.PromptContextBlock("", PromptContextDefault)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, ln := range strings.Split(block, "\n") {
		for _, name := range []string{"official", "pinned", "starred", "busy", "once"} {
			if strings.Contains(ln, "**"+name) {
				order = append(order, name)
			}
		}
	}
	if got, want := strings.Join(order, " "), "starred official pinned"; got != want {
		t.Errorf("prompt block order = %q, want %q\n%s", got, want, block)
	}
}

func TestBackfillContextOccurrencesIdempotent(t *testing.T) {
	s := openTest(t)
	pane := core.Ref{Kind: KindPane, ID: "p1"}
	first := create(t, s, KindContext, map[string]any{"title": "a", "value": "https://a", "canonKey": "url:a", "pane": pane})
	dup := create(t, s, KindContext, map[string]any{"title": "a", "value": "https://a", "canonKey": "url:a", "pane": pane})
	other := create(t, s, KindContext, map[string]any{"title": "a", "value": "https://a", "canonKey": "url:a", "pane": core.Ref{Kind: KindPane, ID: "p2"}})

	dry, err := s.BackfillContextOccurrences(true, owner)
	if err != nil {
		t.Fatal(err)
	}
	if dry.Missing != 3 || dry.Updated != 0 || dry.Duplicates != 1 || dry.Groups != 2 || dry.CanonKeys != 1 {
		t.Fatalf("dry run = %+v", dry)
	}
	rep, err := s.BackfillContextOccurrences(false, owner)
	if err != nil || rep.Updated != 3 {
		t.Fatalf("backfill = %+v, %v", rep, err)
	}
	for _, before := range []*Record{first, dup, other} {
		got, err := s.Get(before.Ref())
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := number(fieldValue(*got, ContextOccurrencesField)); n != 1 {
			t.Errorf("%s occurrences = %v, want 1", got.ID, n)
		}
		if !got.UpdatedAt.Equal(before.UpdatedAt) {
			t.Errorf("%s UpdatedAt moved: a sighting field is bookkeeping", got.ID)
		}
	}
	got, _ := s.Get(dup.Ref())
	if !got.Time(ContextFirstSeenField).Equal(first.CreatedAt) {
		t.Errorf("dup firstSeenAt = %v, want the group's first creation %v", got.Time(ContextFirstSeenField), first.CreatedAt)
	}
	totals, err := s.SumFieldBy(KindContext, ContextOccurrencesField, "canonKey", []string{"url:a"})
	if err != nil || totals["url:a"] != 3 {
		t.Errorf("total of url:a = %v, %v; want 3", totals, err)
	}
	again, err := s.BackfillContextOccurrences(false, owner)
	if err != nil || again.Updated != 0 || again.Missing != 0 {
		t.Errorf("second backfill = %+v, %v; want nothing written", again, err)
	}
}
