package main

import (
	"errors"
	"fmt"
	"strconv"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// mtmRelationMoveVerb is `mtm <noun> relation-move <id> <rel> <target> <where>`:
// data.Store.MoveRelation from the noun's record, the CLI form of
// record.relation.move and data.relation.move. where is up, down, top,
// bottom, or a 1-based position.
func mtmRelationMoveVerb(noun, kind string, g globalOpts) oden.Command {
	use := fmt.Sprintf("usage: mtm %s relation-move <id> <rel> <target-kind:target-id> <up|down|top|bottom|position>", noun)
	return oden.Command{
		Name:    "relation-move",
		Summary: fmt.Sprintf("move a relation of a %s among its siblings (same relation kind): up, down, top, bottom or to a position", noun),
		Usage:   "<id> <rel> <target-kind:target-id> <up|down|top|bottom|position>",
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(nil)
			if err != nil {
				return err
			}
			pos := p.Positional()
			if len(pos) != 4 {
				return errors.New(use)
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			fromID, err := resolveRecordID(c.Context, store, kind, pos[0], c.Stdin, use)
			if err != nil {
				return err
			}
			to, err := resolveRefArg(c.Context, store, pos[2], c.Stdin)
			if err != nil {
				return err
			}
			in := data.MoveRelationInput{From: core.Ref{Kind: kind, ID: fromID}, Kind: pos[1], To: to, Where: pos[3]}
			if n, err := strconv.Atoi(pos[3]); err == nil {
				in.Where, in.Position = "", n
			}
			res, err := store.MoveRelation(in, cliActor)
			if err != nil {
				return err
			}
			return emit(c.Stdout, p, res, oden.View{})
		},
	}
}
