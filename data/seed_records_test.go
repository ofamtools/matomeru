package data

import (
	"testing"

	"ofam.dev/ochazuke/core"
)

// The model noun's seed records are made once (a second run writes
// nothing, an archived seed is not made again), and a lane's agentModel
// links it to the model whose id, name or alias it names.
func TestModelSeedsAndLaneModelLinks(t *testing.T) {
	s := openTest(t)
	made, err := s.EnsureSeedRecords(owner)
	if err != nil {
		t.Fatal(err)
	}
	seeds := 0
	for _, sc := range s.Registry().List() {
		seeds += len(sc.SeedRecords)
	}
	if len(made) == 0 || len(made) != seeds {
		t.Fatalf("made %d seeds, want every noun's %d", len(made), seeds)
	}
	opus := core.Ref{Kind: "model", ID: "claude-opus-5-5"}
	if _, _, err := s.Archive(opus, owner); err != nil {
		t.Fatal(err)
	}
	if again, err := s.EnsureSeedRecords(owner); err != nil || len(again) != 0 {
		t.Fatalf("second run made %v (%v), want nothing", again, err)
	}
	if _, _, err := s.Restore(opus, owner); err != nil {
		t.Fatal(err)
	}
	for value, want := range map[string]string{"claude-opus-5-5": opus.ID, "opus": opus.ID, "GPT-6.2 Sol": "gpt-6.2-sol"} {
		lane, _, err := s.Create(CreateInput{Kind: "lane", Fields: map[string]any{"title": "work", "agentModel": value}}, owner)
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.RelatedRecords(lane.Ref(), "model", Outgoing)
		if err != nil || len(got) != 1 || got[0].ID != want {
			t.Errorf("agentModel %q relates %v (%v), want model %s", value, got, err, want)
		}
	}
}
