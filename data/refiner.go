package data

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

const RefinerTitleWords = 30

// CaptureRawTask reports whether an outline submission is a raw capture.
func CaptureRawTask(title string, cleanSlate bool) bool {
	return cleanSlate || len(strings.Fields(title)) > RefinerTitleWords
}

// RefineProposalInput describes one rewrite, split, or join.
type RefineProposalInput struct {
	Sources []core.Ref
	Items   []ProposedItem
}

type ProposedItem struct {
	Title       string
	Description string
	Parent      core.Ref
	Features    []core.Ref
}

// RefineProposalRequest is the JSON handoff format used by refiner clients.
type RefineProposalRequest struct {
	Sources []string               `json:"sources"`
	Items   []RefineProposalRecord `json:"items"`
	// Pane is the authoring pane to relate to the new tasks (default
	// $MTM_PANE_ID).
	Pane string `json:"pane,omitempty"`
}

type RefineProposalRecord struct {
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Parent      string   `json:"parent,omitempty"`
	Features    []string `json:"features,omitempty"`
}

func (r RefineProposalRequest) Input() RefineProposalInput {
	in := RefineProposalInput{Items: make([]ProposedItem, 0, len(r.Items))}
	for _, id := range r.Sources {
		in.Sources = append(in.Sources, core.Ref{Kind: KindTask, ID: strings.TrimSpace(id)})
	}
	for _, item := range r.Items {
		proposal := ProposedItem{Title: item.Title, Description: item.Description}
		if id := strings.TrimSpace(item.Parent); id != "" {
			proposal.Parent = core.Ref{Kind: KindTask, ID: id}
		}
		for _, id := range item.Features {
			proposal.Features = append(proposal.Features, core.Ref{Kind: KindConcept, ID: strings.TrimSpace(id)})
		}
		in.Items = append(in.Items, proposal)
	}
	return in
}

// ProposeRefinement writes the new tasks, lineage, feature membership and
// optional archival in one undoable change set. Folding defaults to enabled.
func ProposeRefinement(s *Store, in RefineProposalInput, autoAccept bool, actor core.Actor, foldOriginals ...bool) ([]Record, error) {
	opts := DefaultLineageOptions()
	if len(foldOriginals) != 0 {
		opts.Fold = foldOriginals[0]
	}
	return ProposeRefinementWith(s, in, autoAccept, actor, opts)
}

// ProposeRefinementWith is ProposeRefinement with explicit lineage options
// (placement, fold and authoring pane).
func ProposeRefinementWith(s *Store, in RefineProposalInput, autoAccept bool, actor core.Actor, opts LineageOptions) ([]Record, error) {
	refs := uniqueRefinerRefs(in.Sources)
	taskType, relation, err := refinerLineage(len(refs), len(in.Items))
	if err != nil {
		return nil, err
	}
	if err := validateRefinerTitles(in.Items); err != nil {
		return nil, err
	}
	readiness := ReadinessProposed
	if autoAccept {
		readiness = ReadinessRefined
	}
	created := make([]Record, 0, len(in.Items))
	_, err = s.write(actor, "refiner.propose", "propose refinements", 0, false, func(t *txn) error {
		return t.proposeRefinerItems(in, refs, taskType, relation, readiness, autoAccept && opts.Fold, opts, actor, &created)
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func validateRefinerTitles(items []ProposedItem) error {
	for i, item := range items {
		if n := len(strings.Fields(item.Title)); n == 0 || n > RefinerTitleWords {
			return fmt.Errorf("refiner: item %d needs a title of 1–%d words", i+1, RefinerTitleWords)
		}
	}
	return nil
}

func (t *txn) proposeRefinerItems(in RefineProposalInput, refs []core.Ref, taskType, relation, readiness string, fold bool, opts LineageOptions, actor core.Actor, created *[]Record) error {
	sources := make([]Record, 0, len(refs))
	for _, ref := range refs {
		rec, err := t.refinerTask(ref, ReadinessRaw)
		if err != nil {
			return err
		}
		sources = append(sources, *rec)
	}
	place, err := t.lineagePlacement(sources, opts)
	if err != nil {
		return err
	}
	var placed, all []core.Ref
	for _, item := range in.Items {
		rec, err := t.createRefinerItem(item, refs, place.fields, taskType, relation, readiness, actor)
		if err != nil {
			return err
		}
		*created = append(*created, *rec)
		all = append(all, rec.Ref())
		if item.Parent == (core.Ref{}) { // an explicit parent keeps its own place
			placed = append(placed, rec.Ref())
		}
	}
	if err := t.insertSiblings(place.anchor, placed); err != nil {
		return err
	}
	if err := t.relateAuthorPane(opts.Pane, all); err != nil {
		return err
	}
	for i := range *created {
		rec, err := t.s.loadRecord(t.tx, (*created)[i].Ref())
		if err != nil {
			return err
		}
		(*created)[i] = *rec
	}
	if fold {
		return t.foldRefinerSources(refs)
	}
	return nil
}

func uniqueRefinerRefs(refs []core.Ref) []core.Ref {
	seen := make(map[core.Ref]bool, len(refs))
	out := make([]core.Ref, 0, len(refs))
	for _, ref := range refs {
		if !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	return out
}

func refinerLineage(sources, items int) (taskType, relation string, err error) {
	switch {
	case sources == 0 || items == 0:
		err = errors.New("refiner: supply at least one raw source and one new item")
	case sources == 1 && items == 1:
		taskType, relation = TaskTypeRewrite, RelDerivedFrom
	case sources == 1:
		taskType, relation = TaskTypeSplit, RelSplitFrom
	case items == 1:
		taskType, relation = TaskTypeJoin, RelJoinedFrom
	default:
		err = errors.New("refiner: submit each rewrite, split, or join separately")
	}
	return
}

func (t *txn) refinerTask(ref core.Ref, readiness string) (*Record, error) {
	if ref.Kind != KindTask || ref.ID == "" {
		return nil, fmt.Errorf("refiner: expected a task reference, got %s", RefText(ref))
	}
	rec, err := t.s.loadRecord(t.tx, ref)
	if err != nil {
		return nil, err
	}
	if IsIdea(*rec) {
		return nil, fmt.Errorf("refiner: %s: %w", RefText(ref), ErrIdeaNotDispatchable)
	}
	if rec.ArchiveStatus != ArchiveActive || Readiness(*rec) != readiness {
		return nil, fmt.Errorf("refiner: %s must be an active %s item (readiness %s, archive status %s)", RefText(ref), readiness, Readiness(*rec), rec.ArchiveStatus)
	}
	return rec, nil
}

func (t *txn) createRefinerItem(item ProposedItem, sources []core.Ref, placement map[string]any, taskType, relation, readiness string, actor core.Actor) (*Record, error) {
	ref := core.Ref{Kind: KindTask, ID: newID()}
	fields := refinerItemFields(item, placement, taskType, readiness)
	if value, ok := fields["parent"]; ok {
		parent, err := decodeAs[core.Ref](value)
		if err != nil {
			return nil, err
		}
		if err := t.validateRefinerParent(parent, sources); err != nil {
			return nil, err
		}
	}
	if err := t.createRecord(ref, CreateInput{Kind: KindTask, Fields: fields}, actor); err != nil {
		return nil, err
	}
	for _, source := range sources {
		if err := t.linkRefinerItem(ref, relation, source); err != nil {
			return nil, err
		}
	}
	if err := t.linkRefinerFeatures(ref, item.Features); err != nil {
		return nil, err
	}
	return t.s.loadRecord(t.tx, ref)
}

func refinerItemFields(item ProposedItem, placement map[string]any, taskType, readiness string) map[string]any {
	fields := map[string]any{
		"title": strings.TrimSpace(item.Title), "description": item.Description,
		FieldTaskType: taskType, FieldReadiness: readiness,
	}
	for key, value := range placement {
		fields[key] = value
	}
	if item.Parent != (core.Ref{}) {
		fields["parent"] = item.Parent
	}
	return fields
}

func (t *txn) linkRefinerFeatures(ref core.Ref, features []core.Ref) error {
	for _, feature := range uniqueRefinerRefs(features) {
		if feature.Kind != KindConcept || feature.ID == "" {
			return fmt.Errorf("refiner: expected a feature concept reference, got %s", RefText(feature))
		}
		if _, err := t.s.loadRecord(t.tx, feature); err != nil {
			return err
		}
		if err := t.linkRefinerItem(ref, RelFeature, feature); err != nil {
			return err
		}
	}
	return nil
}

func (t *txn) validateRefinerParent(parent core.Ref, sources []core.Ref) error {
	if parent.Kind != KindTask || parent.ID == "" || slices.Contains(sources, parent) {
		return fmt.Errorf("refiner: %s cannot parent a refinement", RefText(parent))
	}
	rec, err := t.s.loadRecord(t.tx, parent)
	if err != nil {
		return err
	}
	if rec.ArchiveStatus != ArchiveActive || IsIdea(*rec) {
		return fmt.Errorf("refiner: %s cannot parent a refinement", RefText(parent))
	}
	return nil
}

func (t *txn) linkRefinerItem(from core.Ref, kind string, to core.Ref) error {
	link := Relation{From: from, Kind: kind, To: to}
	return t.apply(FieldChange{Ref: from, Op: OpRelate, New: link})
}

// RefinerApprove accepts open proposals and folds raw sources once all their
// open proposals have been settled.
func (s *Store) RefinerApprove(items []core.Ref, foldOriginals bool, actor core.Actor) (*ChangeSet, error) {
	return s.settleRefinerItems(items, true, foldOriginals, actor)
}

// RefinerDeny archives the open proposals and preserves their raw sources.
func (s *Store) RefinerDeny(items []core.Ref, actor core.Actor) (*ChangeSet, error) {
	return s.settleRefinerItems(items, false, false, actor)
}

func (s *Store) settleRefinerItems(items []core.Ref, approve, foldOriginals bool, actor core.Actor) (*ChangeSet, error) {
	if len(items) == 0 {
		return nil, errors.New("refiner: select at least one proposal")
	}
	action, fields := "refiner.deny", map[string]any{ColArchiveStatus: ArchiveArchived}
	if approve {
		action, fields = "refiner.approve", map[string]any{FieldReadiness: ReadinessRefined}
	}
	return s.write(actor, action, action, 0, false, func(t *txn) error {
		var sources []core.Ref
		for _, ref := range uniqueRefinerRefs(items) {
			if _, err := t.refinerTask(ref, ReadinessProposed); err != nil {
				return err
			}
			if err := t.patch(PatchInput{Ref: ref, Fields: fields}); err != nil {
				return err
			}
			if foldOriginals {
				refs, err := t.refinerLineageRefs(ref, Outgoing)
				if err != nil {
					return err
				}
				sources = append(sources, refs...)
			}
		}
		return t.foldRefinerSources(uniqueRefinerRefs(sources))
	})
}

// RefinerLeaveRaw dismisses all open proposals connected to the source.
func (s *Store) RefinerLeaveRaw(source core.Ref, actor core.Actor) (*ChangeSet, error) {
	return s.RefinerLeaveRawItems([]core.Ref{source}, actor)
}

// RefinerLeaveRawItems dismisses the proposals for a batch of selected raw items.
func (s *Store) RefinerLeaveRawItems(sources []core.Ref, actor core.Actor) (*ChangeSet, error) {
	if len(sources) == 0 {
		return nil, errors.New("refiner: select at least one raw item")
	}
	return s.write(actor, "refiner.leave_raw", "leave sources raw", 0, false, func(t *txn) error {
		for _, source := range uniqueRefinerRefs(sources) {
			if _, err := t.refinerTask(source, ReadinessRaw); err != nil {
				return err
			}
			proposals, err := t.openRefinerProposals(source)
			if err != nil {
				return err
			}
			for _, ref := range proposals {
				if err := t.archiveRefinerItem(ref); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (t *txn) refinerLineageRefs(ref core.Ref, direction RelationDir) ([]core.Ref, error) {
	rels, err := relationsOf(t.tx, ref, "", direction)
	if err != nil {
		return nil, err
	}
	var refs []core.Ref
	for _, rel := range rels {
		if _, ok := taskLineageSource(FieldChange{Op: OpRelate, New: rel}); !ok {
			continue
		}
		other := rel.To
		if direction == Incoming {
			other = rel.From
		}
		refs = append(refs, other)
	}
	return refs, nil
}

func (t *txn) openRefinerProposals(source core.Ref) ([]core.Ref, error) {
	items, err := t.refinerLineageRefs(source, Incoming)
	if err != nil {
		return nil, err
	}
	var open []core.Ref
	for _, ref := range items {
		rec, err := t.s.loadRecord(t.tx, ref)
		if err != nil {
			return nil, err
		}
		if rec.ArchiveStatus == ArchiveActive && Readiness(*rec) == ReadinessProposed {
			open = append(open, ref)
		}
	}
	return open, nil
}

func (t *txn) foldRefinerSources(sources []core.Ref) error {
	for _, source := range sources {
		rec, err := t.s.loadRecord(t.tx, source)
		if err != nil {
			return err
		}
		if rec.ArchiveStatus != ArchiveActive || !CanRefine(*rec) || IsIdea(*rec) {
			continue
		}
		open, err := t.openRefinerProposals(source)
		if err != nil {
			return err
		}
		if len(open) == 0 {
			if err := t.archiveRefinerItem(source); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *txn) archiveRefinerItem(ref core.Ref) error {
	return t.apply(FieldChange{Ref: ref, Op: OpStatus, Field: ColArchiveStatus, New: ArchiveArchived, HasNew: true})
}

// RefinerApproveQueue approves proposals and adds them through the normal
// queue path. If enqueueing fails, the approved tasks can be queued normally.
func (s *Store) RefinerApproveQueue(items []core.Ref, queueName string, foldOriginals bool, actor core.Actor) (*ChangeSet, error) {
	items = uniqueRefinerRefs(items)
	queueName = NormalizeQueueName(queueName)
	requests := make([]EnqueueRequest, 0, len(items))
	queues := make([]*Record, 0, len(items))
	for _, ref := range items {
		projectID := s.RootTaskID(ref.ID)
		named, err := s.NamedQueues(projectID)
		if err != nil {
			return nil, err
		}
		var queue *Record
		for i := range named {
			if named[i].ID == queueName {
				queue = &named[i]
				break
			}
		}
		if queue == nil {
			queue = QueueRecordByName(named, queueName)
		}
		queues = append(queues, queue)
		requests = append(requests, EnqueueRequest{TaskID: ref.ID, ProjectID: projectID, QueueName: queueName})
	}
	cs, err := s.RefinerApprove(items, foldOriginals, actor)
	if err != nil {
		return nil, err
	}
	for i, req := range requests {
		if _, _, err := s.EnqueueTask(req, queues[i], actor); err != nil {
			return cs, fmt.Errorf("refiner: approved proposals, enqueueing %s: %w", req.TaskID, err)
		}
	}
	return cs, nil
}

type refinerSource struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Parent      string `json:"parent,omitempty"`
	Project     string `json:"project,omitempty"`
}

type refinerFeature struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary,omitempty"`
}

// ErrNoRawWork is returned when a refiner run finds nothing raw to refine.
var ErrNoRawWork = errors.New("refiner: no active raw work in scope")

// RefinerHandoff returns JSON containing only active raw work and feature
// candidates from its projects. Explicit selections take precedence over scope.
func (s *Store) RefinerHandoff(projectID string, selected []core.Ref) (body string, count int, err error) {
	sources, projects, err := s.refinerHandoffSources(projectID, selected)
	if err != nil {
		return "", 0, err
	}
	handoff := struct {
		Sources  []refinerSource  `json:"sources"`
		Features []refinerFeature `json:"features"`
	}{Features: []refinerFeature{}}
	for _, source := range sources {
		if source.IsArchived() || !CanRefine(source) || IsIdea(source) {
			continue
		}
		parent, _ := source.RefField("parent")
		id := projectID
		if len(selected) > 0 {
			id = s.RootTaskID(source.ID)
			if err := s.ensureRefinerScope(projects, id); err != nil {
				return "", 0, err
			}
		}
		handoff.Sources = append(handoff.Sources, refinerSource{
			ID: source.ID, Title: source.Text("title"), Description: source.Text("description"), Parent: parent.ID, Project: id,
		})
	}
	if len(handoff.Sources) == 0 {
		return "", 0, ErrNoRawWork
	}
	if handoff.Features, err = s.refinerHandoffFeatures(projects, handoff.Features); err != nil {
		return "", 0, err
	}
	raw, err := json.MarshalIndent(handoff, "", "  ")
	return string(raw), len(handoff.Sources), err
}

func (s *Store) ensureRefinerScope(projects map[string]ProjectScope, id string) error {
	if _, found := projects[id]; found {
		return nil
	}
	scope, err := s.ProjectScope(id, nil, false)
	if err != nil {
		return err
	}
	projects[id] = scope
	return nil
}

func (s *Store) refinerHandoffSources(projectID string, selected []core.Ref) ([]Record, map[string]ProjectScope, error) {
	projects := map[string]ProjectScope{}
	if len(selected) == 0 {
		if projectID == "" {
			return nil, nil, errors.New("refiner: select raw work or open a project")
		}
		scope, err := s.ProjectScope(projectID, nil, false)
		if err != nil {
			return nil, nil, err
		}
		projects[projectID] = scope
		return scope.Tasks, projects, nil
	}
	var sources []Record
	for _, ref := range uniqueRefinerRefs(selected) {
		if ref.Kind != KindTask {
			continue
		}
		record, err := s.Get(ref)
		if err != nil {
			return nil, nil, err
		}
		sources = append(sources, *record)
	}
	return sources, projects, nil
}

func (s *Store) refinerHandoffFeatures(projects map[string]ProjectScope, out []refinerFeature) ([]refinerFeature, error) {
	features, err := s.Query(Query{Kind: KindConcept})
	if err != nil {
		return nil, err
	}
	for _, feature := range features.Items {
		if feature.Text(FieldConceptKind) != ConceptKindFeature || IsIdea(feature) {
			continue
		}
		project, _ := feature.RefField(FieldIdeaProject)
		for id, scope := range projects {
			if project.ID == id || scope.RelatedIDs(KindConcept)[feature.ID] {
				out = append(out, refinerFeature{
					ID: feature.ID, Title: feature.Text("title"), Summary: feature.Text("summary"),
				})
				break
			}
		}
	}
	return out, nil
}
