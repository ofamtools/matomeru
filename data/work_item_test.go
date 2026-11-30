package data

import (
	"slices"
	"testing"
)

func TestReadinessGuardsPerValue(t *testing.T) {
	for _, tc := range []struct {
		stored, want           string
		idea, dispatch, refine bool
	}{
		{"", ReadinessRefined, false, true, false}, // legacy task
		{ReadinessIdea, ReadinessIdea, true, false, false},
		{ReadinessRaw, ReadinessRaw, false, true, true},
		{ReadinessProposed, ReadinessProposed, false, true, false},
		{ReadinessRefined, ReadinessRefined, false, true, false},
		{"future-value", ReadinessRefined, false, true, false},
	} {
		rec := Record{Kind: KindTask, Fields: map[string]any{"workStatus": "todo"}}
		if tc.stored != "" {
			rec.Fields[FieldReadiness] = tc.stored
		}
		if got := Readiness(rec); got != tc.want {
			t.Errorf("Readiness(%q) = %q, want %q", tc.stored, got, tc.want)
		}
		if IsIdea(rec) != tc.idea || CanAutoDispatch(rec) != tc.dispatch || CanRefine(rec) != tc.refine {
			t.Errorf("readiness %q: idea %v dispatch %v refine %v, want %v %v %v", tc.stored,
				IsIdea(rec), CanAutoDispatch(rec), CanRefine(rec), tc.idea, tc.dispatch, tc.refine)
		}
	}
}

func TestReadinessLegacyIdea(t *testing.T) {
	for name, f := range map[string]map[string]any{
		"workStatus": {"workStatus": "idea"},
		"bool":       {"idea": true},
	} {
		if got := Readiness(Record{Kind: KindTask, Fields: f}); got != ReadinessIdea {
			t.Errorf("%s: Readiness = %q, want %q", name, got, ReadinessIdea)
		}
	}
}

func TestReadinessAndReviewRoundTrip(t *testing.T) {
	s := openTest(t)
	task := create(t, s, KindTask, map[string]any{"title": "Brain dump", FieldReadiness: ReadinessRaw})
	if Readiness(*task) != ReadinessRaw || IsOwnerReviewed(*task) {
		t.Fatalf("created task: %+v", task.Fields)
	}
	if _, _, err := s.Patch(PatchInput{Ref: task.Ref(), Fields: map[string]any{
		FieldReadiness: ReadinessProposed, FieldOwnerReviewedAt: "2026-11-29T10:00:00Z",
	}}, owner); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(task.Ref())
	if err != nil || Readiness(*got) != ReadinessProposed || !IsOwnerReviewed(*got) {
		t.Fatalf("after edit: %+v %v", got, err)
	}
}

func TestFeatureMembershipIsManyToManyAndNotParent(t *testing.T) {
	s := openTest(t)
	project := create(t, s, KindTask, map[string]any{"title": "Project"})
	a := create(t, s, KindTask, map[string]any{"title": "A", "parent": project.Ref()})
	b := create(t, s, KindTask, map[string]any{"title": "B"})
	nav := create(t, s, KindConcept, map[string]any{"title": "Unified nav", FieldConceptKind: ConceptKindFeature})
	marks := create(t, s, KindConcept, map[string]any{"title": "Marks", FieldConceptKind: ConceptKindFeature})
	for _, link := range []RelateInput{
		{From: a.Ref(), Kind: RelFeature, To: nav.Ref()},
		{From: a.Ref(), Kind: RelFeature, To: marks.Ref()},
		{From: b.Ref(), Kind: RelFeature, To: nav.Ref()},
	} {
		if _, _, err := s.Relate(link, owner); err != nil {
			t.Fatal(err)
		}
	}
	features, err := FeaturesOf(s, a.Ref())
	if got := titles(features); err != nil || !slices.Equal(got, []string{"Unified nav", "Marks"}) {
		t.Fatalf("FeaturesOf(A) = %v %v", got, err)
	}
	items, err := ItemsOfFeature(s, nav.Ref())
	if got := titles(items); err != nil || !slices.Equal(got, []string{"A", "B"}) {
		t.Fatalf("ItemsOfFeature(nav) = %v %v", got, err)
	}
	// Membership does not follow ancestry: A's parent is in no feature.
	if features, err := FeaturesOf(s, project.Ref()); err != nil || len(features) != 0 {
		t.Fatalf("FeaturesOf(parent) = %v %v", titles(features), err)
	}
}
