package mcpui

import (
	"encoding/json"
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// InheritFromArgs are the arguments of data.inherit_from.
type InheritFromArgs struct {
	Target       json.RawMessage `json:"target"`
	Source       json.RawMessage `json:"source"`
	Kinds        []string        `json:"kinds,omitempty"`
	ExcludeKinds []string        `json:"excludeKinds,omitempty"`
	Direction    string          `json:"direction,omitempty"`
	IncludeRefs  bool            `json:"includeRefs,omitempty"`
	Recursive    bool            `json:"recursive,omitempty"`
	Depth        int             `json:"depth,omitempty"`
	By           string          `json:"by,omitempty"`
}

func dataInheritToolSpec(by map[string]any) ToolSpec {
	kinds := func(desc string) props {
		return props{"type": "array", "items": props{"type": "string"}, "description": desc}
	}
	return ToolSpec{
		Name: ToolInheritFrom,
		Description: "Give target the relations of source in one undoable change set: source --kind--> X becomes target --kind--> X and X --kind--> source becomes X --kind--> target. " +
			"Existing relations are skipped (idempotent); lineage kinds (derived_from, split_from, joined_from) are left out unless kinds names them. " +
			"Accepts target/source as {kind, id} objects or \"kind:id\" strings.",
		InputSchema: object([]string{"target", "source"}, props{
			"target":       props{"description": "record that receives the relations: {kind, id} object or \"kind:id\" string"},
			"source":       props{"description": "record whose relations are copied: {kind, id} object or \"kind:id\" string"},
			"kinds":        kinds("optional allowlist of relation kinds to copy (empty: every kind but lineage)"),
			"excludeKinds": kinds("optional relation kinds never to copy"),
			"direction":    oneOf("which of the source's relations to copy (default both)", []string{data.InheritBoth, data.InheritOut, data.InheritIn}),
			"includeRefs":  flag("also copy the source's single-valued ref fields (task, project, queue...) the target has not set; parent fields are never copied"),
			"recursive":    flag("also copy relations of records reached through the source's relations"),
			"depth":        count(fmt.Sprintf("hops to walk when recursive (default %d, max %d)", data.InheritDefaultRecursiveDepth, data.InheritMaxDepth)),
			"by":           by,
		}),
	}
}

// InheritFrom copies source's relations (and optionally ref fields) onto target.
func (d *DataTools) InheritFrom(actor core.Actor, args InheritFromArgs) (map[string]any, error) {
	target, err := parseFlexibleRef(args.Target)
	if err != nil {
		return nil, fmt.Errorf("target: %w", err)
	}
	source, err := parseFlexibleRef(args.Source)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	res, cs, err := d.store.InheritFrom(target, source, data.InheritOptions{
		Kinds:        args.Kinds,
		ExcludeKinds: args.ExcludeKinds,
		Direction:    args.Direction,
		IncludeRefs:  args.IncludeRefs,
		Recursive:    args.Recursive,
		Depth:        args.Depth,
	}, actor)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": res, "changeSet": cs}, nil
}
