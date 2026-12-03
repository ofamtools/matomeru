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
// relations, in form order (universal_fields.json).
var WorkspaceStatuses = workspaceStatuses()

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
