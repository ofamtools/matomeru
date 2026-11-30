package data

import (
	"testing"
	"time"

	"ofam.dev/ochazuke/core"
)

func TestTaskIdeaPromotionRetainsRepeatableSource(t *testing.T) {
	s := openTest(t)
	project := create(t, s, KindTask, map[string]any{"title": "Project"})
	parent := create(t, s, KindTask, map[string]any{"title": "Feature", "parent": project.Ref()})
	idea := create(t, s, KindTask, map[string]any{"title": "Explore", "description": "Original words", "parent": parent.Ref(), FieldReadiness: ReadinessIdea})
	var ids []string
	for range 2 {
		promoted, err := s.PromoteTaskIdea(idea.ID, owner)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, promoted.ID)
		p, _ := promoted.RefField("parent")
		if promoted.ID == idea.ID || Readiness(*promoted) != ReadinessRaw || promoted.Bool("forAgent") || p != parent.Ref() || promoted.Text("description") != "Original words" {
			t.Fatalf("new raw = %+v", promoted)
		}
		links, err := s.RelatedRecords(promoted.Ref(), RelDerivedFrom, Outgoing)
		if err != nil || len(links) != 1 || links[0].Ref() != idea.Ref() {
			t.Fatalf("derived_from = %+v, %v", links, err)
		}
	}
	if ids[0] == ids[1] {
		t.Fatal("promotion reused an item")
	}
	source, err := s.Get(idea.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if !IsIdea(*source) || source.Text("description") != "Original words" {
		t.Fatalf("source changed: %+v", source)
	}
	if _, err := time.Parse(time.RFC3339Nano, source.Text(FieldIdeaPromotedAt)); err != nil {
		t.Fatal(err)
	}
	if open, err := s.Ideas(project.ID); err != nil || len(open) != 0 {
		t.Fatalf("promoted idea visible: %+v %v", open, err)
	}
	if all, err := s.IdeasWithPromoted(project.ID, true); err != nil || len(all) != 1 || all[0].Ref() != idea.Ref() {
		t.Fatalf("retained ideas: %+v %v", all, err)
	}
}

func TestTaskIdeaToggleBatchAndUndo(t *testing.T) {
	s := openTest(t)
	legacy := create(t, s, KindTask, map[string]any{"title": "Legacy"})
	idea := create(t, s, KindTask, map[string]any{"title": "Idea", FieldReadiness: ReadinessIdea, FieldIdeaPromotedAt: "2026-01-01T00:00:00Z"})
	refs := []core.Ref{legacy.Ref(), idea.Ref(), idea.Ref()}
	if _, err := s.ToggleTaskIdeas(refs, owner); err != nil {
		t.Fatal(err)
	}
	l, _ := s.Get(legacy.Ref())
	i, _ := s.Get(idea.Ref())
	if Readiness(*l) != ReadinessIdea || Readiness(*i) != ReadinessRaw || i.Text(FieldIdeaPromotedAt) != "" {
		t.Fatalf("toggle = %+v %+v", l, i)
	}
	if _, err := s.UndoLast(owner); err != nil {
		t.Fatal(err)
	}
	l, _ = s.Get(legacy.Ref())
	i, _ = s.Get(idea.Ref())
	if l.Text(FieldReadiness) != "" || Readiness(*i) != ReadinessIdea || i.Text(FieldIdeaPromotedAt) == "" {
		t.Fatal("batch undo did not restore facts")
	}
}
