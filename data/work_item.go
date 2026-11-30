package data

import (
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
