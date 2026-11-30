package data

import (
	"strconv"

	"ofam.dev/ochazuke/core"
)

// Pane lifecycle state and the rolling handoff a pane carries.
//
// paneState is a pane's own lifecycle marker, apart from runStatus (what the
// terminal is doing) and archiveStatus (hidden from the lists). A deprecated
// pane stays listed and readable: its history is kept, and its badge tells the
// owner that new work belongs in the pane that continues it.
const (
	// FieldPaneState is the pane field holding the lifecycle state; empty is
	// a normal pane.
	FieldPaneState = "paneState"
	// PaneStateDeprecated marks a pane replaced by a newer one.
	PaneStateDeprecated = "deprecated"

	// RelHandoff links a pane to its one rolling handoff document
	// (pane --handoff--> document).
	RelHandoff = "handoff"
	// RelContinues links a pane to the pane whose work it took over
	// (newPane --continues--> oldPane).
	RelContinues = "continues"

	// FieldHandoffAt is when the pane's handoff document was last rewritten
	// (RFC 3339).
	FieldHandoffAt = "handoffAt"
	// FieldHandoffOffset is how many bytes of the transcript the handoff
	// document already covers.
	FieldHandoffOffset = "handoffOffset"
	// FieldHandoffTranscript is the transcript file FieldHandoffOffset counts
	// in; a pane that starts a new session starts again from zero.
	FieldHandoffTranscript = "handoffTranscript"
)

// PaneStates are the values of FieldPaneState.
var PaneStates = []string{"", PaneStateDeprecated}

// IsPaneDeprecated reports whether pane is marked deprecated.
func IsPaneDeprecated(pane Record) bool {
	return pane.Text(FieldPaneState) == PaneStateDeprecated
}

// PaneHandoffOffset returns how many transcript bytes pane's handoff document
// covers; zero when it has none yet.
func PaneHandoffOffset(pane Record) int64 {
	v, _ := pane.Value(FieldHandoffOffset)
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	case string:
		out, _ := strconv.ParseInt(n, 10, 64)
		return out
	}
	return 0
}

// PaneHandoffDocument returns the document pane's handoff relation points at.
func (s *Store) PaneHandoffDocument(pane core.Ref) (*Record, bool) {
	rels, err := s.Related(pane, RelHandoff, Outgoing)
	if err != nil {
		return nil, false
	}
	for _, rel := range rels {
		if rel.To.Kind != KindDocument {
			continue
		}
		if doc, err := s.Get(rel.To); err == nil && doc != nil {
			return doc, true
		}
	}
	return nil, false
}
