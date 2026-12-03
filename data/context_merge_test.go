package data

import (
	"strings"
	"testing"
	"time"

	"ofam.dev/ochazuke/core"
)

func ctxRec(t *testing.T, s *Store, fields map[string]any) Record {
	t.Helper()
	rec, _, err := s.Create(CreateInput{Kind: KindContext, Fields: fields}, tallyActor)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond) // created_at orders the records
	return *rec
}

// Recording occurrences writes the rows and the cached tally and relates
// the pane, with no change set and no revision move.
func TestRecordOccurrencesIsBookkeeping(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pane := core.Ref{Kind: KindPane, ID: "p1"}
	rec := ctxRec(t, s, map[string]any{"title": "u", "value": "https://x.example", "canonKey": "url\x00https://x.example", ContextOccurrencesField: 0})
	rev, _ := s.LatestChangeSetNumber()
	seq := s.LocalWriteSeq()
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := s.RecordOccurrences([]OccurrenceInput{{Context: rec.Ref(), Source: "screen", Pane: pane, At: at}, {Context: rec.Ref(), Source: "prompt", Pane: pane, At: at.Add(time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.LatestChangeSetNumber(); n != rev || s.LocalWriteSeq() != seq {
		t.Fatalf("revision %d -> %d, local writes %d -> %d: want unchanged", rev, n, seq, s.LocalWriteSeq())
	}
	got, _ := s.Get(rec.Ref())
	if n, _ := number(got.Fields[ContextOccurrencesField]); n != 2 || got.Text(ContextLastSeenField) != at.Add(time.Hour).Format(TimeFormat) {
		t.Fatalf("tally = %v, last %s; want 2 and the later time", got.Fields[ContextOccurrencesField], got.Text(ContextLastSeenField))
	}
	rows, _ := s.Query(Query{Kind: KindContextOccurrence})
	if len(rows.Items) != 2 {
		t.Fatalf("occurrence rows = %d, want 2", len(rows.Items))
	}
	if rel, _ := findRelation(s.db, rec.Ref(), RelSeenIn, pane); rel == nil {
		t.Fatal("no seenIn relation to the pane")
	}
}

// Duplicates of a value merge into the oldest record: archived, never
// deleted; marks, notes, relations and counts carried over; a second run
// changes nothing.
func TestMergeContextByValue(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	key := "file\x00~/hub"
	p := func(id string) map[string]any { return map[string]any{"kind": KindPane, "id": id} }
	oldest := ctxRec(t, s, map[string]any{"title": "~/hub", "value": "~/hub", "canonKey": key, "pane": p("a"), "occurrences": 2, "source": "screen"})
	dup1 := ctxRec(t, s, map[string]any{"title": "~/hub", "value": "~/hub", "canonKey": key, "pane": p("b"), "occurrences": 3, "pinned": true, "notes": "keep me"})
	dup2 := ctxRec(t, s, map[string]any{"title": "~/hub", "value": "~/hub", "canonKey": key, "pane": p("c"), "occurrences": 1})
	single := ctxRec(t, s, map[string]any{"title": "x", "value": "https://x", "canonKey": "url\x00https://x", "occurrences": 4})
	if _, _, err := s.Star(dup2.Ref(), tallyActor); err != nil {
		t.Fatal(err)
	}
	tag := core.Ref{Kind: KindTag, ID: "t1"}
	if _, _, err := s.Relate(RelateInput{From: dup1.Ref(), Kind: "tag", To: tag}, tallyActor); err != nil {
		t.Fatal(err)
	}

	dry, err := s.MergeContextByValue(true, tallyActor)
	if err != nil || dry.Archived != 2 || dry.Survivors != 1 || dry.Occurrences != 4 || dry.RelationsMoved != 1 {
		t.Fatalf("dry run = %+v, %v", dry, err)
	}
	if got, _ := s.Get(dup1.Ref()); got.IsArchived() {
		t.Fatal("a dry run archived")
	}
	if _, err := s.MergeContextByValue(false, tallyActor); err != nil {
		t.Fatal(err)
	}
	surv, _ := s.Get(oldest.Ref())
	if n, _ := number(surv.Fields[ContextOccurrencesField]); n != 6 || !surv.Bool("pinned") || surv.StarStatus != StarStarred || surv.Text("notes") != "keep me" || surv.IsArchived() {
		t.Fatalf("survivor = %+v (star %s), want 6 sightings, pinned, starred, notes, active", surv.Fields, surv.StarStatus)
	}
	for _, d := range []Record{dup1, dup2} {
		got, err := s.Get(d.Ref())
		if err != nil || !got.IsArchived() {
			t.Fatalf("duplicate %s: %v archived=%v, want kept and archived", d.ID, err, got != nil && got.IsArchived())
		}
	}
	if rel, _ := findRelation(s.db, oldest.Ref(), "tag", tag); rel == nil {
		t.Fatal("the duplicate's tag was not related to the survivor")
	}
	for _, pane := range []string{"a", "b", "c"} {
		if rel, _ := findRelation(s.db, oldest.Ref(), RelSeenIn, core.Ref{Kind: KindPane, ID: pane}); rel == nil {
			t.Fatalf("survivor not seenIn pane %s", pane)
		}
	}
	if got, _ := s.Get(single.Ref()); func() float64 { n, _ := number(got.Fields[ContextOccurrencesField]); return n }() != 4 {
		t.Fatalf("a value with one record lost its count: %+v", got.Fields)
	}

	again, err := s.MergeContextByValue(false, tallyActor)
	if err != nil || again.Archived != 0 || again.Occurrences != 0 || again.RelationsMoved != 0 {
		t.Fatalf("second run = %+v, %v; want nothing to do", again, err)
	}
	if got, _ := s.Get(oldest.Ref()); func() float64 { n, _ := number(got.Fields[ContextOccurrencesField]); return n }() != 6 {
		t.Fatalf("second run changed the survivor's count: %+v", got.Fields)
	}
}

// A record's referrers through any reference field are an index seek: a
// context item's occurrences do not scan every occurrence.
func TestReferrersUseRefIndex(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ref := core.Ref{Kind: KindContext, ID: "c1"}
	query, args := buildQuerySQL(Query{Kind: KindContextOccurrence, Parent: &ref, ParentField: "context"}, "context", true)
	rows, err := s.db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if !strings.Contains(strings.Join(plan, "\n"), "idx_records_kind_ref_context") {
		t.Fatalf("plan = %v, want idx_records_kind_ref_context", plan)
	}
}
