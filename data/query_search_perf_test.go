package data

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"ofam.dev/ochazuke/core"
)

// TestSearchTimings measures Store.Search on an in-memory store of 20,000
// records across five nouns, with about relations and tags. It is a
// measurement, not a check: it runs when MTM_SEARCH_TIMINGS=1 and logs the
// times (go test -run TestSearchTimings -v ./data).
func TestSearchTimings(t *testing.T) {
	if os.Getenv("MTM_SEARCH_TIMINGS") != "1" {
		t.Skip("set MTM_SEARCH_TIMINGS=1 to measure")
	}
	s := openTest(t)
	s.Registry().Register(
		Schema{Kind: "recipe", Title: "Recipe", SummaryField: "title", Fields: []FieldSpec{{Name: "title", Type: core.ParamString}, {Name: "servings", Type: core.ParamInt}}},
		Schema{Kind: "book", Title: "Book", SummaryField: "title", Fields: []FieldSpec{{Name: "title", Type: core.ParamString}, {Name: "author", Type: core.ParamString}}},
	)
	now := time.Now().UTC()
	counts := map[string]int{KindTask: 5000, KindNote: 6000, "recipe": 4000, "book": 3000, KindContext: 2000}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	rec, err := tx.Prepare(`INSERT INTO records (kind, id, fields, read_only, archive_status, star_status, change_set, created_at, updated_at) VALUES (?, ?, ?, '{}', 'active', 'unstarred', 1, ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := tx.Prepare(`INSERT INTO relations (id, from_kind, from_id, kind, to_kind, to_id, created_at) VALUES (?, ?, ?, ?, ?, ?, 0)`)
	if err != nil {
		t.Fatal(err)
	}
	priorities := []string{"P0", "P1", "P2", "P3"}
	relN := 0
	relate := func(from core.Ref, kind string, to core.Ref) {
		relN++
		if _, err := rel.Exec(fmt.Sprintf("r%d", relN), from.Kind, from.ID, kind, to.Kind, to.ID); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 10 {
		raw, _ := json.Marshal(map[string]any{"name": fmt.Sprintf("tag%d", i)})
		if _, err := rec.Exec(KindTag, fmt.Sprintf("tag%d", i), string(raw), now.UnixNano(), now.UnixNano()); err != nil {
			t.Fatal(err)
		}
	}
	for kind, n := range counts {
		for i := range n {
			fields := map[string]any{"title": fmt.Sprintf("%s item %d words here", kind, i)}
			if i%400 == 0 {
				fields["title"] = fmt.Sprintf("%s needle %d", kind, i)
			}
			switch kind {
			case KindTask:
				fields["priority"] = priorities[i%len(priorities)]
			case "recipe":
				fields["servings"] = i % 8
			case "book":
				fields["author"] = fmt.Sprintf("author %d", i%300)
			}
			raw, _ := json.Marshal(fields)
			updated := now.Add(-time.Duration(i%60) * 24 * time.Hour).UnixNano()
			id := fmt.Sprintf("%s-%d", kind, i)
			if _, err := rec.Exec(kind, id, string(raw), updated, updated); err != nil {
				t.Fatal(err)
			}
			ref := core.Ref{Kind: kind, ID: id}
			if kind == KindNote {
				relate(ref, RelAbout, core.Ref{Kind: KindTask, ID: fmt.Sprintf("%s-%d", KindTask, i%counts[KindTask])})
			}
			if i%10 == 0 {
				relate(ref, RelTag, core.Ref{Kind: KindTag, ID: fmt.Sprintf("tag%d", i%10/1)})
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"needle",
		"priority:P1",
		"kind:task priority:P1",
		"about.priority:P1",
		"kind:note about.priority:P1",
		"updatedAt:7d",
		"kind:book updatedAt:7d author~author",
		"tag:tag0",
		"kind:task about>1",
	} {
		var best time.Duration
		var res SearchResult
		for range 3 {
			start := time.Now()
			res, err = s.SearchText(q, SearchOptions{Now: now})
			if err != nil {
				t.Fatal(err)
			}
			if d := time.Since(start); best == 0 || d < best {
				best = d
			}
		}
		t.Logf("%-40q %8s  scanned %5d  matched %5d  pushed %v", q, best.Round(time.Millisecond), res.Scanned, res.Total, res.Pushed)
	}
}
