package refiner

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

const (
	refines       = "refines"
	replaces      = "replaces"
	stagedRewrite = "stagedRewrite"
	rewriteKey    = "rewriteKey"
	refinement    = "refinement"
)

type rewritePlan struct {
	nodes   []RewrittenNode
	sources map[values.Ref]SelectedNode
	primary map[values.Ref]int
	parents []values.Ref
	created []values.Ref
	key     string
}

func (e *engine) recordRewrite(ref values.Ref, rewritten []RewrittenNode) (Proposal, error) {
	transitions.Lock()
	defer transitions.Unlock()

	proposal, err := e.open(ref)
	if err != nil {
		return proposal, err
	}
	if proposal.Status() != StatusDispatched {
		return proposal, wrongState(proposal, StatusDispatched)
	}
	plan, err := e.planRewrites(proposal, rewritten)
	if err != nil {
		return proposal, err
	}
	for i := range rewritten {
		if err := plan.stage(e.reader, e.creator, e.writer, ref, i); err != nil {
			return proposal, err
		}
	}
	return e.update(proposal, values.Map{statusField: StatusPendingReview, rewritesField: plan.drafts()})
}

func (w *rewritePlan) drafts() []values.Ref { return slices.Clone(w.created) }

func (e *engine) planRewrites(proposal Proposal, rewritten []RewrittenNode) (*rewritePlan, error) {
	sources, err := e.originals(proposal)
	if err != nil {
		return nil, err
	}
	plan := &rewritePlan{
		nodes: rewritten, sources: sources, primary: map[values.Ref]int{}, parents: make([]values.Ref, len(rewritten)),
		created: make([]values.Ref, len(rewritten)),
	}
	if err := plan.index(proposal.Originals()); err != nil {
		return nil, err
	}
	for i := range rewritten {
		plan.parents[i] = plan.destination(i)
	}
	if err := plan.validateParents(); err != nil {
		return nil, err
	}
	if err := plan.assignKey(proposal.Ref()); err != nil {
		return nil, err
	}
	return plan, nil
}

func (e *engine) originals(proposal Proposal) (map[values.Ref]SelectedNode, error) {
	walk := treeWalk{reader: e.reader, nodes: map[values.Ref]SelectedNode{}}
	sources := map[values.Ref]SelectedNode{}
	for _, ref := range proposal.Originals() {
		rec, err := e.reader.Load(ref)
		if err != nil {
			return nil, fmt.Errorf("refiner: load original %s: %w", ref, err)
		}
		node, err := walk.node(rec)
		if err != nil {
			return nil, err
		}
		sources[ref] = node
	}
	return sources, nil
}

func (w *rewritePlan) index(originals []values.Ref) error {
	for i, rewrite := range w.nodes {
		if len(rewrite.Originals) == 0 {
			return fmt.Errorf("refiner: rewrite %d needs an original", i+1)
		}
		for _, ref := range rewrite.Originals {
			if _, ok := w.sources[ref]; !ok {
				return fmt.Errorf("refiner: %s is outside the proposal's selection", ref)
			}
			if _, exists := w.primary[ref]; !exists {
				w.primary[ref] = i
			}
		}
	}
	for _, ref := range originals {
		if _, ok := w.primary[ref]; !ok {
			return fmt.Errorf("refiner: no rewrite accounts for %s", ref)
		}
	}
	if len(originals) == 0 {
		return fmt.Errorf("refiner: the proposal has no originals")
	}
	return nil
}

// destination follows an original parent out of a merged replacement or
// onto the first replacement that takes that parent's slot.
func (w *rewritePlan) destination(i int) values.Ref {
	anchor := w.nodes[i].Originals[0]
	seen := map[values.Ref]bool{anchor: true}
	for parent := w.sources[anchor].Parent(); !parent.IsZero(); parent = w.sources[parent].Parent() {
		if seen[parent] {
			return values.Ref{}
		}
		seen[parent] = true
		primary, picked := w.primary[parent]
		if !picked || primary != i {
			return parent
		}
	}
	return values.Ref{}
}

func (w *rewritePlan) validateParents() error {
	for i := range w.nodes {
		seen := map[int]bool{i: true}
		for parent, selected := w.primary[w.parents[i]]; selected; parent, selected = w.primary[w.parents[parent]] {
			if seen[parent] {
				return fmt.Errorf("refiner: rewrite %d has a cyclic placement", i+1)
			}
			seen[parent] = true
		}
	}
	return nil
}

// assignKey gives an unchanged submission the same draft identities on
// retry. A changed submission stages a new set while the prior drafts stay
// archived and inspectable.
func (w *rewritePlan) assignKey(proposal values.Ref) error {
	type slot struct {
		Parent   values.Ref `json:"parent"`
		Property string     `json:"property"`
		Order    any        `json:"order"`
	}
	slots := make([]slot, len(w.nodes))
	for i, rewrite := range w.nodes {
		anchor := w.sources[rewrite.Originals[0]]
		slots[i] = slot{Parent: w.parents[i], Property: anchor.ParentField(), Order: anchor.Record().Field("order").Value}
	}
	raw, err := json.Marshal(struct {
		Proposal values.Ref      `json:"proposal"`
		Requests []RewrittenNode `json:"requests"`
		Slots    []slot          `json:"slots"`
	}{Proposal: proposal, Requests: w.nodes, Slots: slots})
	if err != nil {
		return fmt.Errorf("refiner: encode rewrite submission: %w", err)
	}
	digest := sha256.Sum256(raw)
	w.key = fmt.Sprintf("%x", digest[:12])
	return nil
}

func (w *rewritePlan) stage(reader values.GraphReader, creator values.RecordCreator, writer values.RecordWriter, proposal values.Ref, i int) error {
	if !w.created[i].IsZero() {
		return nil
	}
	parent := w.parents[i]
	if parentDraft, selected := w.primary[parent]; selected {
		if err := w.stage(reader, creator, writer, proposal, parentDraft); err != nil {
			return err
		}
		parent = w.created[parentDraft]
	}
	rewrite := w.nodes[i]
	anchor := w.sources[rewrite.Originals[0]]
	kind, fields := draftFields(rewrite, anchor, proposal, parent)
	key := fmt.Sprintf("refine-%s-%d", w.key, i+1)
	draft, err := createDraft(reader, creator, kind, fields, key, proposal)
	if err != nil {
		return fmt.Errorf("refiner: stage rewrite %d: %w", i+1, err)
	}
	if err := linkDraft(writer, draft, proposal, parent, rewrite.Originals); err != nil {
		return err
	}
	w.created[i] = draft
	return nil
}

func draftFields(rewrite RewrittenNode, anchor SelectedNode, proposal, parent values.Ref) (string, values.Map) {
	kind := rewrite.Kind
	if kind == "" {
		kind = anchor.Record().Kind()
	}
	fields := make(values.Map, len(rewrite.Fields)+7)
	maps.Copy(fields, rewrite.Fields)
	fields[refinement] = proposal
	fields[archiveStatus] = archived
	fields[supersededBy] = nil
	fields[values.EdgeParent] = nil
	fields[anchor.ParentField()] = nil
	if !parent.IsZero() {
		fields[values.EdgeParent] = parent
		fields[anchor.ParentField()] = parent
	}
	if slot := anchor.Record().Field("order").Value; slot != nil {
		fields["order"] = slot
	}
	return kind, fields
}

func createDraft(reader values.GraphReader, creator values.RecordCreator, kind string, fields values.Map, key string, proposal values.Ref) (values.Ref, error) {
	fields[rewriteKey] = key
	args := values.Args(fields)
	id := args.String("id", "")
	if id == "" {
		id = key
		fields["id"] = id
	}
	draft, err := creator.Create(kind, fields)
	if err == nil {
		return draft.Ref(), nil
	}
	ref := values.Ref{Kind: args.String("recordKind", kind), ID: id}
	existing, loadErr := reader.Load(ref)
	if loadErr == nil && refField(existing, refinement) == proposal && existing.Field(rewriteKey).DisplayText() == key {
		return ref, nil
	}
	return values.Ref{}, err
}

func linkDraft(writer values.RecordWriter, draft, proposal, parent values.Ref, originals []values.Ref) error {
	if !parent.IsZero() {
		if _, err := writer.Relate(values.EdgeParent, draft, parent); err != nil {
			return err
		}
	}
	if _, err := writer.Relate(stagedRewrite, proposal, draft); err != nil {
		return err
	}
	for _, original := range uniqueRefs(originals) {
		for _, relation := range []string{refines, replaces} {
			if _, err := writer.Relate(relation, draft, original); err != nil {
				return fmt.Errorf("refiner: link %s to original %s: %w", draft, original, err)
			}
		}
	}
	return nil
}
