package mcpui

import (
	"encoding/json"
	"fmt"

	"ofam.dev/ochazuke/core"
)

// ToolRetype is data.retype: change a record's type (kind).
const ToolRetype = "data.retype"

// RetypeArgs are the arguments of data.retype.
type RetypeArgs struct {
	Ref  json.RawMessage `json:"ref"`
	Kind string          `json:"kind"`
	By   string          `json:"by,omitempty"`
}

func dataRetypeToolSpec(by map[string]any) ToolSpec {
	return ToolSpec{
		Name: ToolRetype,
		Description: "Change a record's type (kind) in one undoable change set. The record keeps its ID, values (props the new kind does not declare stay), local overrides, star/archive/snooze and creation time; " +
			"declared props of the new kind it lacks get their default. Relations in both directions and references in other records' fields follow it. " +
			"Records of a served kind (config-file or registry nouns) cannot change type. Returns {result: {from, to, defaulted, relations, inbound}, changeSet}.",
		InputSchema: object([]string{"ref", "kind"}, props{
			"ref":  props{"description": "record to retype: {kind, id} object or \"kind:id\" string"},
			"kind": text("the record's new kind (data.schemas lists them)"),
			"by":   by,
		}),
	}
}

// Retype is data.retype.
func (d *DataTools) Retype(actor core.Actor, args RetypeArgs) (map[string]any, error) {
	ref, err := parseFlexibleRef(args.Ref)
	if err != nil {
		return nil, fmt.Errorf("ref: %w", err)
	}
	res, cs, err := d.store.Retype(ref, args.Kind, actor)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": res, "changeSet": cs}, nil
}
