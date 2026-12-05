package mcpui

import (
	"encoding/json"
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The generic property tools: the TUI's record.prop.set, .toggle and
// .cycle verbs (data.Store.ApplyPropOp) on any property of any record,
// universal ones included. data.prop.set with a null or empty value clears
// the property. Every data tool's over argument runs them on a list's
// members.
const (
	ToolPropSet    = "data.prop.set"
	ToolPropToggle = "data.prop.toggle"
	ToolPropCycle  = "data.prop.cycle"
)

// propToolOps maps each tool to its operation.
var propToolOps = map[string]string{ToolPropSet: data.PropSet, ToolPropToggle: data.PropToggle, ToolPropCycle: data.PropCycle}

// PropSetArgs are data.prop.set's arguments.
type PropSetArgs struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Prop  string `json:"prop,omitempty"`
	Value any    `json:"value,omitempty"`
	By    string `json:"by,omitempty"`
}

// PropToggleArgs are data.prop.toggle's arguments.
type PropToggleArgs struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Prop string `json:"prop,omitempty"`
	By   string `json:"by,omitempty"`
}

// PropCycleArgs are data.prop.cycle's arguments.
type PropCycleArgs struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Prop   string `json:"prop,omitempty"`
	Values []any  `json:"values,omitempty"`
	Dir    int    `json:"dir,omitempty"`
	By     string `json:"by,omitempty"`
}

// propArgs is every data.prop.* tool's arguments, as one tool reads them.
type propArgs struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Prop   string `json:"prop,omitempty"`
	Value  any    `json:"value,omitempty"`
	Values []any  `json:"values,omitempty"`
	Dir    int    `json:"dir,omitempty"`
	By     string `json:"by,omitempty"`
}

func propToolSpecs(by map[string]any) []ToolSpec {
	base := func(extra props) props {
		p := props{
			"kind": text("record kind, such as task, pane, note"),
			"id":   text("record ID"),
			"prop": text("the property: any field or universal property of the record's noun (default: its primary status)"),
			"by":   by,
		}
		for k, v := range extra {
			p[k] = v
		}
		return object([]string{"kind", "id"}, p)
	}
	return []ToolSpec{
		{
			Name:        ToolPropSet,
			Description: "Set any property of a record to value, read as the property's type (null or empty clears it). One undoable change set. Returns {record, changes, changeSet}.",
			InputSchema: base(props{"value": props{"description": "the new value; null clears"}}),
		},
		{
			Name:        ToolPropToggle,
			Description: "Flip a two-state property of a record (an enum styled on and off, or a bool); any other property steps to its next value as data.prop.cycle does. Returns {record, changes, changeSet}.",
			InputSchema: base(nil),
		},
		{
			Name: ToolPropCycle,
			Description: "Step a property of a record to its next value, read from its noun's schema: the status column's values, else the enum (and unset when optional), else on/off or true/false. " +
				"values gives another order or a subset; dir -1 steps back. Returns {record, changes, changeSet}.",
			InputSchema: base(props{
				"values": props{"type": "array", "description": "the values to step through, in order (default: the property's own)"},
				"dir":    props{"type": "integer", "description": "1 forward (default), -1 back"},
			}),
		},
	}
}

// callPropTool runs one data.prop.* tool.
func (d *DataTools) callPropTool(actor core.Actor, toolName string, raw json.RawMessage) (any, error) {
	var args propArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	ref, err := needRef(args.Kind, args.ID)
	if err != nil {
		return nil, err
	}
	op := data.PropOp{Op: propToolOps[toolName], Prop: strings.TrimSpace(args.Prop), Value: args.Value, Values: args.Values, Dir: args.Dir,
		Action: strings.Replace(toolName, "data.", "record.", 1)}
	cs, changes, err := d.store.ApplyPropOp([]core.Ref{ref}, op, agentActor(actor, args.By))
	if err != nil {
		return nil, err
	}
	rec, err := d.store.Get(changes[0].Ref)
	if err != nil {
		return nil, fmt.Errorf("read back: %w", err)
	}
	return map[string]any{"record": rec, "changes": changes, "changeSet": cs}, nil
}
