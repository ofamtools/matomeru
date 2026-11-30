package mcpui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

const (
	ToolWorkIdeaMark     = "work.idea.mark"
	ToolWorkIdeaPromote  = "work.idea.promote"
	ToolWorkMarkReviewed = "work.mark_reviewed"
)

// WorkIdeaTools is the command bridge for task ideas and owner review. UI,
// CLI and MCP all use the same atomic Store mutations.
type WorkIdeaTools struct{ store *data.Store }

func NewWorkIdeaTools(store *data.Store) *WorkIdeaTools { return &WorkIdeaTools{store: store} }

func (t *WorkIdeaTools) ToolSpecs() []ToolSpec {
	var out []ToolSpec
	for _, cmd := range []struct{ name, description string }{
		{ToolWorkIdeaMark, "Toggle tasks between idea and raw in one undoable change set."},
		{ToolWorkIdeaPromote, "Create a new raw task from each task idea, keeping the source and linking derived_from. An idea can be promoted repeatedly."},
		{ToolWorkMarkReviewed, "Record that the owner reviewed the selected tasks in one undoable change set."},
	} {
		out = append(out, ToolSpec{Name: cmd.name, Description: cmd.description, InputSchema: object(nil, props{
			"id": text("one task ID"), "ids": props{"type": "array", "items": props{"type": "string"}, "description": "task IDs; supply id or ids"},
		})})
	}
	return out
}

func (t *WorkIdeaTools) HasTool(name string) bool {
	return slices.Contains([]string{ToolWorkIdeaMark, ToolWorkIdeaPromote, ToolWorkMarkReviewed}, name)
}

type WorkIdeaArgs struct {
	ID  string   `json:"id,omitempty"`
	IDs []string `json:"ids,omitempty"`
}

type WorkIdeaResult struct {
	Tasks     []data.Record   `json:"tasks,omitempty"`
	ChangeSet *data.ChangeSet `json:"changeSet,omitempty"`
}

func (t *WorkIdeaTools) Call(_ context.Context, actor core.Actor, name string, raw json.RawMessage) (any, error) {
	if t.store == nil {
		return nil, fmt.Errorf("%s: store unavailable", name)
	}
	var args WorkIdeaArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}
	ids := append([]string{}, args.IDs...)
	if args.ID != "" {
		ids = append(ids, args.ID)
	}
	var refs []core.Ref
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(id), data.KindTask+":"))
		if id == "" || strings.Contains(id, ":") {
			return nil, fmt.Errorf("%s: expected task IDs", name)
		}
		if !seen[id] {
			refs = append(refs, core.Ref{Kind: data.KindTask, ID: id})
			seen[id] = true
		}
	}
	if len(refs) == 0 {
		return nil, fmt.Errorf("%s: id or ids is required", name)
	}
	var result WorkIdeaResult
	var err error
	switch name {
	case ToolWorkIdeaMark:
		result.ChangeSet, err = t.store.ToggleTaskIdeas(refs, actor)
	case ToolWorkMarkReviewed:
		result.ChangeSet, err = t.store.MarkWorkReviewed(refs, time.Now().UTC(), actor)
	case ToolWorkIdeaPromote:
		for _, ref := range refs {
			task, e := t.store.PromoteTaskIdea(ref.ID, actor)
			if e != nil {
				return nil, e
			}
			result.Tasks = append(result.Tasks, *task)
		}
	default:
		return nil, fmt.Errorf("unknown work command %q", name)
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}
