package refiner

import (
	"encoding/json"
	"fmt"

	"ofam.dev/matomeru/subsystems/values"
)

// Kind is the stored proposal's noun.
const Kind = "refinement"

const (
	StatusDispatched     = "dispatched"
	StatusDispatchFailed = "dispatch_failed"
	StatusPendingReview  = "pending_review"
	StatusApproved       = "approved"
	StatusRejected       = "rejected"
	StatusRestored       = "restored"

	statusField    = "refinementStatus"
	snapshotField  = "snapshot"
	originalsField = "originals"
	rewritesField  = "rewrites"
	statesField    = "originalStates"
	reasonField    = "rejectionReason"
	errorField     = "deliveryError"
	archiveStatus  = "archiveStatus"
	archivedAt     = "archivedAt"
	active         = "active"
	archived       = "archived"
	supersededBy   = "supersededBy"
)

// RefineSpec supplies the selection, instructions, and chosen delivery
// destination. TargetPane selects mailbox delivery and Agent selects a spawn.
type RefineSpec struct {
	Roots      []values.Ref
	Prompt     string
	FromPane   string
	TargetPane string
	LaneRef    values.Ref
	Agent      string
}

// RewrittenNode describes one proposed replacement. The first original
// anchors its place in the tree and supplies its kind unless Kind is given.
// Multiple replacements may cite the same original and a replacement may
// cite several originals. Fields are the rewritten record's properties.
type RewrittenNode struct {
	Originals []values.Ref `json:"originals"`
	Kind      string       `json:"kind,omitempty"`
	Fields    values.Map   `json:"fields"`
}

// Proposal is a stored refinement request and its review state.
type Proposal struct {
	record values.Record
}

// Ref returns the proposal's reference.
func (p Proposal) Ref() values.Ref { return p.record.Ref() }

// Record returns the proposal as an editable record.
func (p Proposal) Record() values.Record { return p.record }

// Status returns the current refinement lifecycle state.
func (p Proposal) Status() string { return p.record.Field(statusField).DisplayText() }

// Snapshot returns the linked document of the original tree and prompt.
func (p Proposal) Snapshot() values.Ref { return refField(p.record, snapshotField) }

// Originals returns the ordered source references.
func (p Proposal) Originals() []values.Ref { return refsField(p.record, originalsField) }

// Rewrites returns the draft references in submitted order.
func (p Proposal) Rewrites() []values.Ref { return refsField(p.record, rewritesField) }

func refField(rec values.Record, name string) values.Ref {
	ref, _ := rec.Field(name).AsRef()
	return ref
}

func refsField(rec values.Record, name string) []values.Ref {
	var refs []values.Ref
	_ = decodeField(rec, name, &refs)
	return refs
}

func decodeField(rec values.Record, name string, into any) error {
	raw, err := json.Marshal(rec.Field(name).Value)
	if err != nil {
		return fmt.Errorf("refiner: encode %s on %s: %w", name, rec.Ref(), err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("refiner: decode %s on %s: %w", name, rec.Ref(), err)
	}
	return nil
}
