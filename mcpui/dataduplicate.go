package mcpui

import (
	"encoding/json"
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// ToolDuplicate is data.duplicate: copy a record into a new record of the
// same noun (the standard action record.duplicate).
const ToolDuplicate = "data.duplicate"

// DuplicateArgs are the arguments of data.duplicate.
type DuplicateArgs struct {
	Ref       json.RawMessage `json:"ref"`
	ID        string          `json:"id,omitempty"`
	Relations string          `json:"relations,omitempty"`
	By        string          `json:"by,omitempty"`
}

func dataDuplicateToolSpec(by map[string]any) ToolSpec {
	return ToolSpec{
		Name: ToolDuplicate,
		Description: "Copy a record of any noun into a new record of the same noun, in one undoable change set: its values and, by relations, its relations " +
			"(outgoing: the ones it points from, the default; all: both directions; none). A record a config file serves is copied into that file. " +
			"Returns {result: {from, to, relations}, changeSet}.",
		InputSchema: object([]string{"ref"}, props{
			"ref":       props{"description": "record to copy: {kind, id} object or \"kind:id\" string"},
			"id":        text("ID of the copy (default: a new ID, or <id>-copy for a noun whose ID is one of its fields)"),
			"relations": props{"type": "string", "enum": []string{data.DuplicateRelationsOutgoing, data.DuplicateRelationsAll, data.DuplicateRelationsNone}, "description": "relations the copy gets"},
			"by":        by,
		}),
	}
}

// Duplicate is data.duplicate.
func (d *DataTools) Duplicate(actor core.Actor, args DuplicateArgs) (map[string]any, error) {
	ref, err := parseFlexibleRef(args.Ref)
	if err != nil {
		return nil, fmt.Errorf("ref: %w", err)
	}
	res, cs, err := d.store.Duplicate(data.DuplicateInput{Ref: ref, ID: args.ID, Relations: args.Relations}, actor)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": res, "changeSet": cs}, nil
}
