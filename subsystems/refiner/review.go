package refiner

import (
	"fmt"
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

type originalState struct {
	Ref           values.Ref `json:"ref"`
	Replacement   values.Ref `json:"replacement"`
	ArchiveStatus string     `json:"archiveStatus"`
	ArchivedAt    any        `json:"archivedAt"`
}

func (e *engine) approve(ref values.Ref) (Proposal, error) {
	proposal, changed, err := e.approveLocked(ref)
	if err == nil && changed {
		e.emit("refiner.approved", proposal)
	}
	return proposal, err
}

func (e *engine) approveLocked(ref values.Ref) (Proposal, bool, error) {
	transitions.Lock()
	defer transitions.Unlock()

	proposal, err := e.open(ref)
	if err != nil || proposal.Status() == StatusApproved {
		return proposal, false, err
	}
	if proposal.Status() != StatusPendingReview {
		return proposal, false, wrongState(proposal, StatusPendingReview)
	}
	patches, err := e.approvalPatches(proposal)
	if err != nil {
		return proposal, false, err
	}
	result, err := e.batch("refiner.approved", proposal, patches)
	return result, err == nil, err
}

func (e *engine) approvalPatches(proposal Proposal) ([]Patch, error) {
	originals := proposal.Originals()
	replacements, err := e.replacementIndex(proposal, originals)
	if err != nil {
		return nil, err
	}
	rewrites := proposal.Rewrites()
	states := make([]originalState, 0, len(originals))
	patches := make([]Patch, 0, len(originals)+len(rewrites)+1)
	for _, original := range originals {
		record, err := e.reader.Load(original)
		if err != nil {
			return nil, err
		}
		if ref := refField(record, supersededBy); !ref.IsZero() {
			return nil, fmt.Errorf("refiner: %s was already superseded by %s", original, ref)
		}
		previous := record.Field(archiveStatus).DisplayText()
		if previous == "" {
			previous = active
		}
		states = append(states, originalState{
			Ref: original, Replacement: replacements[original], ArchiveStatus: previous,
			ArchivedAt: record.Field(archivedAt).Value,
		})
		fields := values.Map{archiveStatus: archived, supersededBy: replacements[original]}
		patches = append(patches, Patch{Ref: original, Fields: fields})
	}
	for _, rewrite := range rewrites {
		patches = append(patches, Patch{Ref: rewrite, Fields: values.Map{archiveStatus: active, archivedAt: nil}})
	}
	patches = append(patches, Patch{Ref: proposal.Ref(), Fields: values.Map{statusField: StatusApproved, statesField: states}})
	return patches, nil
}

func (e *engine) replacementIndex(proposal Proposal, originals []values.Ref) (map[values.Ref]values.Ref, error) {
	replacements := make(map[values.Ref]values.Ref, len(originals))
	for _, rewrite := range proposal.Rewrites() {
		sources, err := e.reader.Related(rewrite, replaces)
		if err != nil {
			return nil, err
		}
		for _, source := range sources {
			ref := source.Ref()
			if slices.Contains(originals, ref) && replacements[ref].IsZero() {
				replacements[ref] = rewrite
			}
		}
	}
	for _, ref := range originals {
		if replacements[ref].IsZero() {
			return nil, fmt.Errorf("refiner: %s has no replacement in %s", ref, proposal.Ref())
		}
	}
	if len(originals) == 0 {
		return nil, fmt.Errorf("refiner: %s has no originals", proposal.Ref())
	}
	return replacements, nil
}

func (e *engine) reject(ref values.Ref, reason string) (Proposal, error) {
	transitions.Lock()
	defer transitions.Unlock()

	proposal, err := e.open(ref)
	if err != nil || proposal.Status() == StatusRejected {
		return proposal, err
	}
	if proposal.Status() != StatusPendingReview && proposal.Status() != StatusDispatched && proposal.Status() != StatusDispatchFailed {
		return proposal, wrongState(proposal, StatusPendingReview)
	}
	for _, rewrite := range proposal.Rewrites() {
		if _, err := e.writer.Archive(rewrite); err != nil {
			return proposal, err
		}
	}
	return e.update(proposal, values.Map{
		statusField: StatusRejected, reasonField: reason,
		archiveStatus: archived,
	})
}

func (e *engine) restore(ref values.Ref) (Proposal, error) {
	transitions.Lock()
	defer transitions.Unlock()

	proposal, err := e.open(ref)
	if err != nil || proposal.Status() == StatusRestored {
		return proposal, err
	}
	if proposal.Status() != StatusApproved {
		return proposal, wrongState(proposal, StatusApproved)
	}
	patches, err := e.restorationPatches(proposal)
	if err != nil {
		return proposal, err
	}
	return e.batch("refiner.restored", proposal, patches)
}

func (e *engine) restorationPatches(proposal Proposal) ([]Patch, error) {
	var states []originalState
	if err := decodeField(proposal.Record(), statesField, &states); err != nil {
		return nil, err
	}
	if len(states) == 0 {
		return nil, fmt.Errorf("refiner: %s has no saved original states", proposal.Ref())
	}
	rewrites := proposal.Rewrites()
	patches := make([]Patch, 0, len(states)+len(rewrites)+1)
	for _, state := range states {
		record, err := e.reader.Load(state.Ref)
		if err != nil {
			return nil, err
		}
		if refField(record, supersededBy) != state.Replacement {
			return nil, fmt.Errorf("refiner: replacement of %s changed after approval", state.Ref)
		}
		patches = append(patches, Patch{Ref: state.Ref, Fields: values.Map{
			archiveStatus: state.ArchiveStatus, archivedAt: state.ArchivedAt, supersededBy: nil,
		}})
	}
	for _, rewrite := range rewrites {
		record, err := e.reader.Load(rewrite)
		if err != nil {
			return nil, err
		}
		if ref := refField(record, supersededBy); !ref.IsZero() {
			return nil, fmt.Errorf("refiner: restore the newer refinement of %s first", rewrite)
		}
		patches = append(patches, Patch{Ref: rewrite, Fields: values.Map{archiveStatus: archived}})
	}
	return append(patches, Patch{Ref: proposal.Ref(), Fields: values.Map{statusField: StatusRestored}}), nil
}

func wrongState(proposal Proposal, expected string) error {
	return fmt.Errorf("refiner: %s is %s, expected %s", proposal.Ref(), proposal.Status(), expected)
}
