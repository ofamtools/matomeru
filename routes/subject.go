package routes

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// Subject is the record a route is resolved and expanded for, with what the
// app knows about it that the record itself does not carry: its root project,
// the settings, and its related records. The app fills it; routes/ only reads.
type Subject struct {
	Rec       data.Record
	ProjectID string
	// ProjectFocusRefused is true when the focus lock would refuse opening
	// the record's project (projectFocusRefused in the facts), so a route
	// into the project falls back instead of being refused.
	ProjectFocusRefused bool
	Settings            map[string]any
	// Related lists, per relation kind, the ends of the record's outgoing
	// relations that are stored and not archived, in relation order.
	Related map[string][]core.Ref
}

// relCounts is rel.<relKind> for the facts: how many active related records
// each relation kind has.
func (s Subject) relCounts() map[string]any {
	out := make(map[string]any, len(s.Related))
	for kind, refs := range s.Related {
		out[kind] = len(refs)
	}
	return out
}

// firstRelated is the first active related record of a relation kind.
func (s Subject) firstRelated(relKind string) (core.Ref, bool) {
	if refs := s.Related[relKind]; len(refs) > 0 {
		return refs[0], true
	}
	return core.Ref{}, false
}
