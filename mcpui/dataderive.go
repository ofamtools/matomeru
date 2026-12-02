package mcpui

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// ToolDeriveLinks runs the nouns' link rules over the stored records.
const ToolDeriveLinks = "data.derive_links"

// DeriveLinksArgs are the arguments of data.derive_links.
type DeriveLinksArgs struct {
	Kinds           []string `json:"kinds,omitempty"`
	IncludeArchived bool     `json:"includeArchived,omitempty"`
	DryRun          bool     `json:"dryRun,omitempty"`
	List            bool     `json:"list,omitempty"`
	By              string   `json:"by,omitempty"`
}

func dataDeriveLinksToolSpec(by map[string]any) ToolSpec {
	return ToolSpec{
		Name: ToolDeriveLinks,
		Description: "Run the nouns' link rules (linkFrom on a relation in a noun file) over the stored records: relate each record to the record its fields name " +
			"(a lane to the worktree its worktree path names, a pane to the worktree and repo its cwd is in), creating targets the rules say to create, in one undoable change set. " +
			"Idempotent; dryRun reports the counts and writes nothing. Runs even when relations.autoLink is off.",
		InputSchema: object(nil, props{
			"kinds":           props{"type": "array", "items": props{"type": "string"}, "description": "source nouns whose rules run (empty: every noun with link rules)"},
			"includeArchived": flag("also run the rules of archived records"),
			"dryRun":          flag("report what would be related and created; write nothing"),
			"list":            flag("return every relation and record, not only the counts"),
			"by":              by,
		}),
	}
}

// DeriveLinks runs the link rules (data.Store.DeriveLinks).
func (d *DataTools) DeriveLinks(actor core.Actor, args DeriveLinksArgs) (map[string]any, error) {
	res, err := d.store.DeriveLinks(data.DeriveLinksOptions{Kinds: args.Kinds, IncludeArchived: args.IncludeArchived, DryRun: args.DryRun}, actor)
	if err != nil {
		return nil, err
	}
	if !args.List {
		res.Relations, res.Records = nil, nil
	}
	return map[string]any{"result": res}, nil
}
