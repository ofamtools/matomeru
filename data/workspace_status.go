package data

import "ofam.dev/ochazuke/core"

// Universal statuses every record carries as a relation from WorkspaceRef
// (Pin/Unpin, Mark/Unmark) rather than as a column. An edit form shows them
// beside starStatus and archiveStatus and writes them through the store's
// relation verbs.
const (
	ColPinStatus  = "pinStatus"
	ColMarkStatus = "markStatus"

	PinUnpinned  = "unpinned"
	PinPinned    = "pinned"
	MarkUnmarked = "unmarked"
	MarkMarked   = "marked"
)

// WorkspaceStatus is one universal status held as a WorkspaceRef relation:
// the form field, the relation kind, and the field's off and on values.
type WorkspaceStatus struct {
	Field, Rel, Off, On string
}

// WorkspaceStatuses are the universal statuses held as WorkspaceRef
// relations, in form order.
var WorkspaceStatuses = []WorkspaceStatus{
	{Field: ColPinStatus, Rel: RelPinned, Off: PinUnpinned, On: PinPinned},
	{Field: ColMarkStatus, Rel: RelMarked, Off: MarkUnmarked, On: MarkMarked},
}

// IsWorkspaceStatusField reports whether name is one of WorkspaceStatuses.
func IsWorkspaceStatusField(name string) bool {
	for _, st := range WorkspaceStatuses {
		if st.Field == name {
			return true
		}
	}
	return false
}

// WorkspaceStatusValues are ref's current workspace statuses keyed by field.
func (s *Store) WorkspaceStatusValues(ref core.Ref) (map[string]any, error) {
	out := map[string]any{}
	for _, st := range WorkspaceStatuses {
		rel, err := findRelation(s.db, WorkspaceRef, st.Rel, ref)
		if err != nil {
			return nil, err
		}
		out[st.Field] = st.Off
		if rel != nil {
			out[st.Field] = st.On
		}
	}
	return out, nil
}

// WorkspaceStatusChange is one workspace status a submit turns on or off.
type WorkspaceStatusChange struct {
	Status WorkspaceStatus
	On     bool
}

// WorkspaceStatusDiff returns the workspace statuses the submit changes. An
// edit compares the shown fields with BeforeStatuses; a new record carries
// every status submitted on.
func (f FormSubmission) WorkspaceStatusDiff() []WorkspaceStatusChange {
	vals := f.values()
	var out []WorkspaceStatusChange
	for _, st := range WorkspaceStatuses {
		v := Text(vals[st.Field])
		if v == "" || (f.Before != nil && !f.visible(st.Field)) {
			continue
		}
		before := st.Off
		if f.Before != nil {
			if b := Text(f.BeforeStatuses[st.Field]); b != "" {
				before = b
			}
		}
		if v != before {
			out = append(out, WorkspaceStatusChange{Status: st, On: v == st.On})
		}
	}
	return out
}

// ApplyWorkspaceStatus relates or unrelates ref from WorkspaceRef for ch.
func (s *Store) ApplyWorkspaceStatus(ref core.Ref, ch WorkspaceStatusChange, actor core.Actor) (*ChangeSet, error) {
	if ch.On {
		_, cs, err := s.Relate(RelateInput{From: WorkspaceRef, Kind: ch.Status.Rel, To: ref}, actor)
		return cs, err
	}
	return s.Unrelate(WorkspaceRef, ch.Status.Rel, ref, actor)
}
