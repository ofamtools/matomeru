package data

import (
	"math/rand/v2"
	"testing"
	"time"

	"ofam.dev/ochazuke/core"
)

var tallyActor = core.Actor{Kind: "agent", ID: "tally-test"}

// countsOf is each kind.prop's record count, for comparing tallies with a
// recount (times and types follow their own rules: see prop_tallies.go).
func countsOf(u FieldUsage) map[string]int {
	out := map[string]int{}
	for kind, props := range u {
		for prop, use := range props {
			if use.Count > 0 {
				out[kind+"."+prop] = use.Count
			}
		}
	}
	return out
}

func assertTalliesMatchRecount(t *testing.T, s *Store, step int) {
	t.Helper()
	tallied, err := s.FieldUsage(nil)
	if err != nil {
		t.Fatal(err)
	}
	counted, err := s.ScanFieldUsage(nil)
	if err != nil {
		t.Fatal(err)
	}
	got, want := countsOf(tallied), countsOf(counted)
	for k, n := range want {
		if got[k] != n {
			t.Errorf("step %d: %s tallied %d, recount %d", step, k, got[k], n)
		}
	}
	for k, n := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("step %d: %s tallied %d, recount has none", step, k, n)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
}

// After any sequence of writes (create, patch, clear, delete, retype,
// archive, star, snooze, local overrides, pin, mark, undo) the prop tallies
// equal a full recount, and reading them is a lookup.
func TestPropTalliesMatchRecount(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rng := rand.New(rand.NewPCG(7, 11))
	kinds := []string{KindTask, KindNote}
	props := []string{"alpha", "beta", "gamma"}
	values := []any{"x", "", 3, nil, []any{}, []any{"a"}, map[string]any{}, map[string]any{"k": 1}, false}
	var refs []core.Ref
	pick := func() (core.Ref, bool) {
		if len(refs) == 0 {
			return core.Ref{}, false
		}
		return refs[rng.IntN(len(refs))], true
	}
	for step := range 300 {
		ref, have := pick()
		switch op := rng.IntN(12); {
		case op <= 2 || !have:
			fields := map[string]any{"title": "r"}
			for _, p := range props {
				if rng.IntN(2) == 0 {
					fields[p] = values[rng.IntN(len(values))]
				}
			}
			rec, _, err := s.Create(CreateInput{Kind: kinds[rng.IntN(len(kinds))], Fields: fields}, tallyActor)
			if err != nil {
				t.Fatal(err)
			}
			refs = append(refs, rec.Ref())
		case op <= 4:
			_, _, err = s.Patch(PatchInput{Ref: ref, Fields: map[string]any{props[rng.IntN(len(props))]: values[rng.IntN(len(values))]}}, tallyActor)
		case op == 5:
			_, err = s.Delete(ref, tallyActor)
			for i, r := range refs {
				if r == ref {
					refs = append(refs[:i], refs[i+1:]...)
					break
				}
			}
		case op == 6:
			_, _, err = s.Archive(ref, tallyActor)
		case op == 7:
			_, _, err = s.Star(ref, tallyActor)
		case op == 8:
			_, _, err = s.SetLocalOverride(ref, props[rng.IntN(len(props))], values[rng.IntN(len(values))], tallyActor)
		case op == 9:
			_, _, err = s.ClearLocalOverride(ref, props[rng.IntN(len(props))], tallyActor)
		case op == 10:
			if rng.IntN(2) == 0 {
				_, err = s.Pin(ref, tallyActor)
			} else {
				_, err = s.Mark(ref, tallyActor)
			}
		default:
			_, _, err = s.Snooze(ref, time.Now().Add(time.Hour), tallyActor)
		}
		if err != nil {
			continue // a write the store refuses (a deleted ref) changes nothing
		}
		assertTalliesMatchRecount(t, s, step)
	}
	if _, err := s.UndoLast(tallyActor); err == nil {
		assertTalliesMatchRecount(t, s, -1)
	}
}

// A rebuild recounts from the records: a tally changed by hand is set
// right, and FieldUsage reads the tally, not the records.
func TestPropTalliesReadAndRebuild(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, _, err := s.Create(CreateInput{Kind: KindTask, Fields: map[string]any{"title": "one", "zz": "x"}}, tallyActor); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE prop_tallies SET count = 99 WHERE kind = 'task' AND prop = 'zz'"); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.FieldUsage([]string{KindTask}); u[KindTask]["zz"].Count != 99 {
		t.Fatalf("FieldUsage = %d, want the tally (99)", u[KindTask]["zz"].Count)
	}
	if _, err := s.RebuildTallies(); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.FieldUsage([]string{KindTask}); u[KindTask]["zz"].Count != 1 {
		t.Fatalf("after rebuild FieldUsage = %d, want 1", u[KindTask]["zz"].Count)
	}
}

// Change sets count per action as they are written; runs count through
// TallyActionRun, and a log's runs seed once.
func TestActionTallies(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	before, _ := s.ActionTallies()
	if _, _, err := s.Create(CreateInput{Kind: KindTask, Fields: map[string]any{"title": "one"}}, tallyActor); err != nil {
		t.Fatal(err)
	}
	after, _ := s.ActionTallies()
	if after["create"].ChangeSets != before["create"].ChangeSets+1 {
		t.Fatalf("create change sets %d -> %d, want +1", before["create"].ChangeSets, after["create"].ChangeSets)
	}
	if err := s.TallyActionRun("task.new", time.Now()); err != nil {
		t.Fatal(err)
	}
	if seeded, err := s.SeedActionRuns(map[string]ActionTally{"task.new": {Runs: 4}}); err != nil || !seeded {
		t.Fatalf("seed: %v %v", seeded, err)
	}
	if seeded, _ := s.SeedActionRuns(map[string]ActionTally{"task.new": {Runs: 4}}); seeded {
		t.Fatal("seeded twice")
	}
	if got, _ := s.ActionTallies(); got["task.new"].Runs != 5 {
		t.Fatalf("task.new runs = %d, want 5", got["task.new"].Runs)
	}
}
