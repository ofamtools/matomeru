package data

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"ofam.dev/ochazuke/core"
)

func rawRefinerTask(t *testing.T, store *Store, title string, parent core.Ref) core.Ref {
	t.Helper()
	return create(t, store, KindTask, map[string]any{
		"title": title, "parent": parent, FieldReadiness: ReadinessRaw,
	}).Ref()
}

func TestRefinerProposalLineageAndUndo(t *testing.T) {
	for _, tc := range []struct {
		name         string
		sourceCount  int
		itemCount    int
		relation     string
		autoAccept   bool
		foldOriginal bool
	}{
		{"rewrite", 1, 1, RelDerivedFrom, false, true},
		{"split", 1, 2, RelSplitFrom, true, false},
		{"join", 2, 1, RelJoinedFrom, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openTest(t)
			project := create(t, store, KindTask, map[string]any{"title": "Project"})
			parent := create(t, store, KindTask, map[string]any{"title": "Other parent", "parent": project.Ref()})
			feature := create(t, store, KindConcept, map[string]any{"title": "Feature", FieldConceptStatus: ConceptStatusActive})
			in := RefineProposalInput{}
			for range tc.sourceCount {
				in.Sources = append(in.Sources, rawRefinerTask(t, store, "Raw", project.Ref()))
			}
			for range tc.itemCount {
				in.Items = append(in.Items, ProposedItem{Title: "Ready to work", Description: "Full detail", Parent: parent.Ref(), Features: []core.Ref{feature.Ref()}})
			}
			records, err := ProposeRefinement(store, in, tc.autoAccept, agent, tc.foldOriginal)
			if err != nil || len(records) != tc.itemCount {
				t.Fatalf("propose returned %+v, %v", records, err)
			}
			wantReadiness := ReadinessProposed
			if tc.autoAccept {
				wantReadiness = ReadinessRefined
			}
			for _, rec := range records {
				placed, _ := rec.RefField("parent")
				if Readiness(rec) != wantReadiness || placed != parent.Ref() || rec.Text("description") != "Full detail" {
					t.Fatalf("proposal fields = %+v", rec.Fields)
				}
				links, err := store.Related(rec.Ref(), tc.relation, Outgoing)
				var sources []core.Ref
				for _, rel := range links {
					sources = append(sources, rel.To)
				}
				if err != nil || !slices.Equal(sources, in.Sources) {
					t.Fatalf("lineage = %v, want %v, error %v", sources, in.Sources, err)
				}
				features, err := FeaturesOf(store, rec.Ref())
				if err != nil || len(features) != 1 || features[0].Ref() != feature.Ref() {
					t.Fatalf("features = %+v, error %v", features, err)
				}
			}
			for _, ref := range in.Sources {
				assertRefinerState(t, store, ref, ReadinessRaw, tc.autoAccept && tc.foldOriginal)
			}
			revision, err := store.LatestChangeSetNumber()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.Undo(revision, agent); err != nil {
				t.Fatal(err)
			}
			for _, rec := range records {
				if _, err := store.Get(rec.Ref()); !errors.Is(err, ErrNotFound) {
					t.Fatalf("undo left %s: %v", rec.ID, err)
				}
			}
			for _, ref := range in.Sources {
				assertRefinerState(t, store, ref, ReadinessRaw, false)
			}
		})
	}
}

func TestRefinerRejectsIneligibleSourcesAndInvalidItems(t *testing.T) {
	store := openTest(t)
	idea := create(t, store, KindTask, map[string]any{"title": "Idea", FieldReadiness: ReadinessIdea})
	legacy := create(t, store, KindTask, map[string]any{"title": "Legacy"})
	raw := rawRefinerTask(t, store, "Raw input", core.Ref{})
	items := []ProposedItem{{Title: "Valid"}}
	for _, source := range []core.Ref{idea.Ref(), legacy.Ref()} {
		if _, err := ProposeRefinement(store, RefineProposalInput{Sources: []core.Ref{raw, source}, Items: items}, true, agent); err == nil || !strings.Contains(err.Error(), source.ID) {
			t.Fatalf("ineligible source %v: %v", source, err)
		}
	}
	if _, err := ProposeRefinement(store, RefineProposalInput{Sources: []core.Ref{raw}, Items: []ProposedItem{{Title: strings.Repeat("word ", 31)}}}, true, agent); err == nil {
		t.Fatal("accepted more than 30 words")
	}
	items = append(items, ProposedItem{Title: "Missing feature", Features: []core.Ref{{Kind: KindConcept, ID: "not-found"}}})
	if _, err := ProposeRefinement(store, RefineProposalInput{Sources: []core.Ref{raw}, Items: items}, true, agent); err == nil {
		t.Fatal("accepted missing feature")
	}
	all, err := store.Query(Query{Kind: KindTask})
	if err != nil || len(all.Items) != 3 {
		t.Fatalf("invalid request partially wrote tasks: %+v, %v", all.Items, err)
	}
	assertRefinerState(t, store, raw, ReadinessRaw, false)
}

func TestRefinerSettle(t *testing.T) {
	store := openTest(t)
	source := rawRefinerTask(t, store, "Raw", core.Ref{})
	makeProposals := func() []Record {
		t.Helper()
		items, err := ProposeRefinement(store, RefineProposalInput{
			Sources: []core.Ref{source}, Items: []ProposedItem{{Title: "First"}, {Title: "Second"}},
		}, false, agent)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	items := makeProposals()
	if _, err := store.RefinerDeny([]core.Ref{items[0].Ref()}, owner); err != nil {
		t.Fatal(err)
	}
	assertRefinerState(t, store, source, ReadinessRaw, false)
	assertRefinerState(t, store, items[0].Ref(), ReadinessProposed, true)
	assertRefinerState(t, store, items[1].Ref(), ReadinessProposed, false)
	if _, err := store.RefinerLeaveRaw(source, owner); err != nil {
		t.Fatal(err)
	}
	assertRefinerState(t, store, items[1].Ref(), ReadinessProposed, true)
	assertRefinerState(t, store, source, ReadinessRaw, false)

	items = makeProposals()
	if _, err := store.RefinerApprove([]core.Ref{items[0].Ref()}, true, owner); err != nil {
		t.Fatal(err)
	}
	assertRefinerState(t, store, items[0].Ref(), ReadinessRefined, false)
	assertRefinerState(t, store, source, ReadinessRaw, false)
	cs, err := store.RefinerApprove([]core.Ref{items[1].Ref()}, true, owner)
	if err != nil {
		t.Fatal(err)
	}
	assertRefinerState(t, store, items[1].Ref(), ReadinessRefined, false)
	assertRefinerState(t, store, source, ReadinessRaw, true)
	if _, err := store.Undo(cs.Number, owner); err != nil {
		t.Fatal(err)
	}
	assertRefinerState(t, store, source, ReadinessRaw, false)
	assertRefinerState(t, store, items[1].Ref(), ReadinessProposed, false)
}

func TestRefinerApproveQueue(t *testing.T) {
	store := openTest(t)
	project := create(t, store, KindTask, map[string]any{"title": "Project"})
	queue, err := store.EnsureNamedQueue("Backlog", project.ID, nil, owner)
	if err != nil {
		t.Fatal(err)
	}
	raw := rawRefinerTask(t, store, "Raw", project.Ref())
	items, err := ProposeRefinement(store, RefineProposalInput{
		Sources: []core.Ref{raw}, Items: []ProposedItem{{Title: "Ready to queue"}},
	}, false, agent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RefinerApproveQueue([]core.Ref{items[0].Ref()}, queue.ID, false, owner); err != nil {
		t.Fatal(err)
	}
	queued, err := store.QueryNamedQueue("Backlog", project.ID)
	if err != nil || len(queued) != 1 || queued[0].Task.ID != items[0].ID || Readiness(queued[0].Task) != ReadinessRefined {
		t.Fatalf("queue contains %+v, error %v", queued, err)
	}
	assertRefinerState(t, store, raw, ReadinessRaw, false)
}

func assertRefinerState(t *testing.T, store *Store, ref core.Ref, readiness string, archived bool) {
	t.Helper()
	record, err := store.Get(ref)
	if err != nil || Readiness(*record) != readiness || record.IsArchived() != archived {
		t.Fatalf("%v: want %s, archived %v; got %+v, %v", ref, readiness, archived, record, err)
	}
}
