package mcpui

import (
	"encoding/json"
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// ToolDerive is data.derive, the record.derive primitive over MCP.
const ToolDerive = "data.derive"

// DeriveArgs are the arguments of data.derive.
type DeriveArgs struct {
	Sources    []json.RawMessage `json:"sources"`
	TargetKind string            `json:"targetKind"`
	Inline     bool              `json:"inline,omitempty"`
	Fields     map[string]any    `json:"fields,omitempty"`
	By         string            `json:"by,omitempty"`
}

func dataDeriveToolSpec(by map[string]any) ToolSpec {
	return ToolSpec{
		Name: ToolDerive,
		Description: "Create a record of targetKind from one or more source records of any kind, linked to each by an ordered derived_from relation, in one undoable change set. " +
			"The target's summary field takes the sources' titles, its body field a \"Work on kind:id — title.\" line per source (or the sources' body text when inline), " +
			"and its task field the sources' shared task anchor. Fields you pass win. Sources are {kind, id} objects or \"kind:id\" strings.",
		InputSchema: object([]string{"sources", "targetKind"}, props{
			"sources":    props{"type": "array", "items": props{}, "description": "records to derive from, in order: {kind, id} objects or \"kind:id\" strings"},
			"targetKind": text("kind of the record to create (see data.schemas), e.g. prompt or note"),
			"inline":     flag("copy each source's body text into the target body instead of one reference line per source"),
			"fields":     props{"type": "object", "description": "target field values that win over derived ones (ref fields accept \"kind:id\")"},
			"by":         by,
		}),
	}
}

// callLineage runs the lineage tools: data.inherit_from and data.derive.
func (d *DataTools) callLineage(actor core.Actor, toolName string, rawArgs json.RawMessage) (any, error) {
	if toolName == ToolInheritFrom {
		var args InheritFromArgs
		if err := decodeArgs(rawArgs, &args); err != nil {
			return nil, err
		}
		return d.InheritFrom(agentActor(actor, args.By), args)
	}
	var args DeriveArgs
	if err := decodeArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	return d.Derive(agentActor(actor, args.By), args)
}

// Derive is data.derive.
func (d *DataTools) Derive(actor core.Actor, args DeriveArgs) (map[string]any, error) {
	sources := make([]core.Ref, 0, len(args.Sources))
	for i, raw := range args.Sources {
		ref, err := parseFlexibleRef(raw)
		if err != nil {
			return nil, fmt.Errorf("sources[%d]: %w", i, err)
		}
		sources = append(sources, ref)
	}
	rec, cs, err := d.store.DeriveRecord(data.DeriveInput{
		SourceRefs: sources,
		TargetKind: args.TargetKind,
		Inline:     args.Inline,
		Fields:     args.Fields,
	}, actor)
	if err != nil {
		return nil, err
	}
	return map[string]any{"record": rec, "changeSet": cs}, nil
}
