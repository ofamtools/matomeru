package data

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// A work item is a task seen through two stored facts: its readiness (how far
// it is thought through) and whether the owner reviewed the finished work.
// Marks, badges and groupings are derived from these; nothing here draws.
const (
	FieldReadiness       = "readiness"
	FieldOwnerReviewedAt = "ownerReviewedAt"

	ReadinessIdea     = "idea"
	ReadinessRaw      = "raw"
	ReadinessProposed = "proposed"
	ReadinessRefined  = "refined"

	// RelFeature links a task to a feature concept it belongs to. It is many
	// to many and independent of the task's parent ancestry.
	RelFeature = "feature"
)

// Readiness returns a known readiness. Legacy and unknown values read as
// refined so imported or newer values never prevent work.
func Readiness(rec Record) string {
	switch r := strings.TrimSpace(rec.Text(FieldReadiness)); r {
	case ReadinessIdea, ReadinessRaw, ReadinessProposed, ReadinessRefined:
		return r
	}
	if IsIdea(rec) {
		return ReadinessIdea
	}
	return ReadinessRefined
}

// ReadinessCycle is the order the owner steps a task's readiness through by
// hand. Proposed is the refiner's state and is only ever set explicitly.
var ReadinessCycle = []string{ReadinessRefined, ReadinessRaw, ReadinessIdea}

// NextReadiness returns the readiness after current in ReadinessCycle; a
// value outside the cycle starts it over.
func NextReadiness(current string) string {
	i := slices.Index(ReadinessCycle, current)
	return ReadinessCycle[(i+1)%len(ReadinessCycle)]
}

// SetTaskReadiness sets each task's readiness in one undoable change set. An
// empty readiness steps each task to the next value in ReadinessCycle.
func (s *Store) SetTaskReadiness(refs []core.Ref, readiness string, actor core.Actor) (*ChangeSet, error) {
	readiness = strings.TrimSpace(readiness)
	if readiness != "" && !slices.Contains([]string{ReadinessIdea, ReadinessRaw, ReadinessProposed, ReadinessRefined}, readiness) {
		return nil, fmt.Errorf("data: unknown readiness %q (idea, raw, proposed, refined)", readiness)
	}
	return s.write(actor, "work.readiness.cycle", "set task readiness", 0, false, func(t *txn) error {
		seen := map[core.Ref]bool{}
		for _, ref := range refs {
			if seen[ref] {
				continue
			}
			seen[ref] = true
			if !IsTaskRef(ref) {
				return fmt.Errorf("data: %s is not a task", RefText(ref))
			}
			rec, err := s.loadRecord(t.tx, ref)
			if err != nil {
				return err
			}
			next := readiness
			if next == "" {
				next = NextReadiness(Readiness(*rec))
			}
			fields := map[string]any{FieldReadiness: next, FieldIdeaPromotedAt: nil}
			if next != ReadinessIdea {
				maps.Copy(fields, clearLegacyIdeaMarkers(*rec))
			}
			if err := t.patch(PatchInput{Ref: ref, Fields: fields}); err != nil {
				return err
			}
		}
		return nil
	})
}

// clearLegacyIdeaMarkers returns the patch that removes the pre-readiness idea
// markers (workStatus "idea", the idea flag) from rec. A task leaving idea
// readiness must drop them, or IsIdea keeps reporting it as an idea and the
// refiner, queue and dispatch all refuse a task that reads as raw or refined.
func clearLegacyIdeaMarkers(rec Record) map[string]any {
	fields := map[string]any{}
	if strings.TrimSpace(rec.Text("workStatus")) == IdeaMarker {
		fields["workStatus"] = "todo"
	}
	if rec.Bool(IdeaMarker) {
		fields[IdeaMarker] = false
	}
	return fields
}

// IsOwnerReviewed reports whether the owner has reviewed rec's finished work.
func IsOwnerReviewed(rec Record) bool {
	return strings.TrimSpace(rec.Text(FieldOwnerReviewedAt)) != ""
}

// CanRefine reports whether the refiner may read rec: only a raw item. Ideas,
// proposals and refined (or legacy) items are never refined.
func CanRefine(rec Record) bool { return Readiness(rec) == ReadinessRaw }

// FeaturesOf returns the feature concepts the task belongs to.
func FeaturesOf(s *Store, task core.Ref) ([]Record, error) {
	recs, err := s.RelatedRecords(task, RelFeature, Outgoing)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(recs, func(rec Record) bool { return rec.Kind != KindConcept }), nil
}

// ItemsOfFeature returns the tasks that belong to the feature concept.
func ItemsOfFeature(s *Store, concept core.Ref) ([]Record, error) {
	recs, err := s.RelatedRecords(concept, RelFeature, Incoming)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(recs, func(rec Record) bool { return rec.Kind != KindTask }), nil
}
