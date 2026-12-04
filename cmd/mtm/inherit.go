package main

import (
	"errors"
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// mtmInheritFromVerb is `mtm <noun> inherit-from <id> <source-ref>`: the
// record gets the source's relations (data.Store.InheritFrom). It is the same
// verb for every noun.
func mtmInheritFromVerb(noun, kind string, g globalOpts) oden.Command {
	params := []oden.Parameter{
		{Name: "kind", Type: "string", Repeatable: true, Description: "Copy only this relation kind (repeatable; default every kind but lineage)"},
		{Name: "exclude-kind", Type: "string", Repeatable: true, Description: "Never copy this relation kind (repeatable)"},
		{Name: "direction", Type: "string", Default: data.InheritBoth, Enum: []string{data.InheritBoth, data.InheritOut, data.InheritIn}, Description: "Which of the source's relations to copy"},
		{Name: "include-refs", Type: "bool", Description: "Also copy the source's unset single-valued ref fields (task, project...), never parent fields"},
		{Name: "recursive", Type: "bool", Description: "Also copy relations of records reached through the source's relations"},
		{Name: "depth", Type: "int", Description: fmt.Sprintf("Hops to walk when recursive (default %d, max %d)", data.InheritDefaultRecursiveDepth, data.InheritMaxDepth)},
	}
	usage := "<id> <source-kind:source-id> [--kind KIND ...] [--direction both|out|in] [--include-refs] [--recursive] [--depth N]"
	return oden.Command{
		Name:       "inherit-from",
		Summary:    fmt.Sprintf("give a %s the relations of another record", noun),
		Usage:      usage,
		Parameters: params,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(params)
			if err != nil {
				return err
			}
			pos := p.Positional()
			use := fmt.Sprintf("usage: mtm %s inherit-from %s", noun, usage)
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
			source, err := resolveRefArg(c.Context, store, pos[1], c.Stdin)
			if err != nil {
				return err
			}
			res, cs, err := store.InheritFrom(core.Ref{Kind: kind, ID: id}, source, data.InheritOptions{
				Kinds:        p.Strings("kind"),
				ExcludeKinds: p.Strings("exclude-kind"),
				Direction:    p.String("direction"),
				IncludeRefs:  p.Bool("include-refs"),
				Recursive:    p.Bool("recursive"),
				Depth:        p.Int("depth"),
			}, cliActor)
			if err != nil {
				return err
			}
			return emit(c.Stdout, p, map[string]any{"result": res, "changeSet": cs}, oden.View{})
		},
	}
}
