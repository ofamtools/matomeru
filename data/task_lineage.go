package data

import (
	"fmt"
	"strings"

	"ofam.dev/ochazuke/core"
)

const (
	FieldTaskType   = "taskType"
	TaskTypeHuman   = "human"
	TaskTypeRewrite = "rewrite"
	TaskTypeJoin    = "join"
	TaskTypeSplit   = "split"

	RelDerivedFrom = "derived_from"
	RelSplitFrom   = "split_from"
	RelJoinedFrom  = "joined_from"
)

// TaskSplitPart is the content of one task created by a split.
type TaskSplitPart struct {
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

// RewriteTask creates a sibling with new content and a link to the source.
func (s *Store) RewriteTask(sourceID, newTitle, newBody string, actor core.Actor, opts ...LineageOptions) (*Record, error) {
	created, err := s.createTaskLineage([]string{sourceID}, []TaskSplitPart{{Title: newTitle, Body: newBody}}, TaskTypeRewrite, RelDerivedFrom, actor, lineageOptions(opts))
	if err != nil {
		return nil, err
	}
	return &created[0], nil
}

// SplitTask creates one sibling per part, each linked to the original task.
func (s *Store) SplitTask(sourceID string, parts []TaskSplitPart, actor core.Actor, opts ...LineageOptions) ([]Record, error) {
	return s.createTaskLineage([]string{sourceID}, parts, TaskTypeSplit, RelSplitFrom, actor, lineageOptions(opts))
}

// RewriteTask, SplitTask and JoinTasks take the parent, project and place of
// their source (LineageOptions), archive raw sources (Fold) and relate the
// authoring pane, all inside the one change set.
//
// JoinTasks creates one task linked to each distinct source.
func (s *Store) JoinTasks(sourceIDs []string, newTitle, newBody string, actor core.Actor, opts ...LineageOptions) (*Record, error) {
	seen := make(map[string]bool, len(sourceIDs))
	unique := make([]string, 0, len(sourceIDs))
	for _, id := range sourceIDs {
		id = strings.TrimSpace(id)
		if !seen[id] {
			unique = append(unique, id)
			seen[id] = true
		}
	}
	if len(unique) < 2 {
		return nil, fmt.Errorf("data: joining needs at least two distinct tasks")
	}
	created, err := s.createTaskLineage(unique, []TaskSplitPart{{Title: newTitle, Body: newBody}}, TaskTypeJoin, RelJoinedFrom, actor, lineageOptions(opts))
	if err != nil {
		return nil, err
	}
	return &created[0], nil
}

func (s *Store) createTaskLineage(sourceIDs []string, parts []TaskSplitPart, taskType, relation string, actor core.Actor, opts LineageOptions) ([]Record, error) {
	if err := validateLineageParts(parts, taskType); err != nil {
		return nil, err
	}
	var created []Record
	_, err := s.write(actor, "task."+taskType, fmt.Sprintf("%s tasks", taskType), 0, false, func(t *txn) error {
		var err error
		created, err = t.writeLineage(sourceIDs, parts, taskType, relation, actor, opts)
		return err
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func validateLineageParts(parts []TaskSplitPart, taskType string) error {
	if len(parts) == 0 {
		return fmt.Errorf("data: %s needs at least one new task", taskType)
	}
	for i, part := range parts {
		if strings.TrimSpace(part.Title) == "" {
			return fmt.Errorf("data: %s task %d needs a title", taskType, i+1)
		}
	}
	return nil
}

// loadLineageSources loads the source tasks of a lineage write.
func (t *txn) loadLineageSources(sourceIDs []string, taskType string) ([]Record, error) {
	sources := make([]Record, 0, len(sourceIDs))
	for _, id := range sourceIDs {
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("data: %s needs a source task ID", taskType)
		}
		source, err := t.s.loadRecord(t.tx, core.Ref{Kind: KindTask, ID: strings.TrimSpace(id)})
		if err != nil {
			return nil, err
		}
		sources = append(sources, *source)
	}
	return sources, nil
}

// createLineageTask creates one new task of a lineage, placed with fields and
// related to every source.
func (t *txn) createLineageTask(part TaskSplitPart, sources []Record, place lineagePlace, taskType, relation string, actor core.Actor) (core.Ref, error) {
	ref := core.Ref{Kind: KindTask, ID: newID()}
	fields := map[string]any{FieldTaskType: taskType, "title": strings.TrimSpace(part.Title), "description": part.Body}
	for field, value := range place.fields {
		fields[field] = value
	}
	if err := t.createRecord(ref, CreateInput{Kind: KindTask, Fields: fields}, actor); err != nil {
		return ref, err
	}
	for _, source := range sources {
		link := Relation{From: ref, Kind: relation, To: source.Ref()}
		if err := t.apply(FieldChange{Ref: ref, Op: OpRelate, New: link}); err != nil {
			return ref, err
		}
	}
	return ref, nil
}

// writeLineage is the body of a lineage write: create the new tasks, order
// them among their siblings, fold the sources, and record the author pane.
func (t *txn) writeLineage(sourceIDs []string, parts []TaskSplitPart, taskType, relation string, actor core.Actor, opts LineageOptions) ([]Record, error) {
	sources, err := t.loadLineageSources(sourceIDs, taskType)
	if err != nil {
		return nil, err
	}
	place, err := t.lineagePlacement(sources, opts)
	if err != nil {
		return nil, err
	}
	var newRefs, sourceRefs []core.Ref
	for _, source := range sources {
		sourceRefs = append(sourceRefs, source.Ref())
	}
	for _, part := range parts {
		ref, err := t.createLineageTask(part, sources, place, taskType, relation, actor)
		if err != nil {
			return nil, err
		}
		newRefs = append(newRefs, ref)
	}
	if err := t.insertSiblings(place.anchor, newRefs); err != nil {
		return nil, err
	}
	if opts.Fold {
		if err := t.foldRefinerSources(sourceRefs); err != nil {
			return nil, err
		}
	}
	if err := t.relateAuthorPane(opts.Pane, newRefs); err != nil {
		return nil, err
	}
	return t.loadRecords(newRefs)
}

func taskLineagePlacement(sources []Record) map[string]any {
	placement := make(map[string]any)
	// Tasks belong to their parent's project. Preserve an explicit project
	// value too when it is present in the stored records.
	for _, name := range []string{"parent", "project"} {
		value, ok := sources[0].Value(name)
		if !ok {
			continue
		}
		shared := true
		for _, source := range sources[1:] {
			other, ok := source.Value(name)
			if !ok || !equalJSON(value, other) {
				shared = false
				break
			}
		}
		if shared {
			placement[name] = value
		}
	}
	return placement
}

func taskLineageSource(change FieldChange) (core.Ref, bool) {
	var raw any
	switch change.Op {
	case OpRelate:
		raw = change.New
	case OpUnrelate:
		raw = change.Old
	default:
		return core.Ref{}, false
	}
	relation, err := decodeAs[Relation](raw)
	if err != nil || relation.From.Kind != KindTask || relation.To.Kind != KindTask {
		return core.Ref{}, false
	}
	switch relation.Kind {
	case RelDerivedFrom, RelSplitFrom, RelJoinedFrom:
		return relation.To, true
	default:
		return core.Ref{}, false
	}
}
