package main

import (
	"errors"
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// mtmRecordRetypeCommand is `mtm record retype <kind:id> <new-kind>`: the
// record keeps its ID and values and becomes a record of new-kind
// (data.Store.Retype). One change set; `mtm undo` takes it back.
func mtmRecordRetypeCommand(g globalOpts) oden.Command {
	const use = "usage: mtm record retype <kind:id> <new-kind>"
	return oden.Command{
		Name:    "retype",
		Summary: "change a record's type (kind), keeping its ID, values and relations",
		Usage:   "<kind:id> <new-kind>",
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(nil)
			if err != nil {
				return err
			}
			pos := p.Positional()
			if len(pos) != 2 {
				return errors.New(use)
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			ref, err := resolveRefArg(c.Context, store, pos[0], c.Stdin)
			if err != nil {
				return err
			}
			return retypeAndPrint(c, p, store, ref, pos[1])
		},
	}
}

// mtmRetypeVerb is `mtm <noun> retype <id> <new-kind>`, the same verb for
// every noun.
func mtmRetypeVerb(noun, kind string, g globalOpts) oden.Command {
	use := fmt.Sprintf("usage: mtm %s retype <id> <new-kind>", noun)
	return oden.Command{
		Name:    "retype",
		Summary: fmt.Sprintf("change a %s into a record of another kind, keeping its ID, values and relations", noun),
		Usage:   "<id> <new-kind>",
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(nil)
			if err != nil {
				return err
			}
			pos := p.Positional()
			if len(pos) != 2 {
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
			return retypeAndPrint(c, p, store, core.Ref{Kind: kind, ID: id}, pos[1])
		},
	}
}

func retypeAndPrint(c *oden.Ctx, p oden.Parsed, store *data.Store, ref core.Ref, kind string) error {
	res, cs, err := store.Retype(ref, kind, cliActor)
	if err != nil {
		return err
	}
	return emit(c.Stdout, p, map[string]any{"result": res, "changeSet": cs}, oden.View{})
}
