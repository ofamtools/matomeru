package main

import (
	"errors"
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// mtmDuplicateVerb is `mtm <noun> duplicate <id> [new-id] [--relations
// outgoing|all|none]`, the same verb for every noun (data.Store.Duplicate):
// the copy gets the record's values and, by --relations, its relations.
// One change set; `mtm undo` takes it back. A noun whose collection defines
// its own duplicate keeps it.
var duplicateParams = []oden.Parameter{
	{Name: "relations", Type: "string", Description: "Relations the copy gets: outgoing (default), all or none"},
}

func mtmDuplicateVerb(noun, kind string, g globalOpts) oden.Command {
	use := fmt.Sprintf("usage: mtm %s duplicate <id> [new-id] [--relations outgoing|all|none]", noun)
	return oden.Command{
		Name:       "duplicate",
		Summary:    fmt.Sprintf("copy a %s into a new record: its values and, by --relations, its relations", noun),
		Usage:      "<id> [new-id] [--relations outgoing|all|none]",
		Parameters: duplicateParams,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(duplicateParams)
			if err != nil {
				return err
			}
			pos := p.Positional()
			if len(pos) < 1 || len(pos) > 2 {
				return errors.New(use)
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			id, err := resolveRecordID(c.Context, store, kind, pos[0], c.Stdin, use)
			if err != nil {
				return err
			}
			in := data.DuplicateInput{Ref: core.Ref{Kind: kind, ID: id}, Relations: p.String("relations")}
			if len(pos) == 2 {
				in.ID = pos[1]
			}
			res, cs, err := store.Duplicate(in, cliActor)
			if err != nil {
				return err
			}
			return emit(c.Stdout, p, map[string]any{"result": res, "changeSet": cs}, oden.View{})
		},
	}
}
