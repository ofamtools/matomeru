package main

import (
	"errors"
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// mtmPropVerb is `mtm <noun> prop set|toggle|cycle|clear <id> --prop P`:
// the generic property operations of the TUI's record.prop.* verbs
// (data.Store.ApplyPropOp), on any property of any noun, universal ones
// included, one record or --over a list's members. The values cycle steps
// through come from the noun's schema unless --values gives them.
func mtmPropVerb(noun, kind string, g globalOpts) oden.Command {
	paramProp := oden.Parameter{Name: "prop", Type: "string", Description: "the property (default: the record's primary status)"}
	ops := []struct {
		op, name, done, summary string
		params                  []oden.Parameter
	}{
		{data.PropSet, "set", "set", "set a property to --value (empty clears it)", []oden.Parameter{
			paramProp, {Name: "value", Type: "string", Description: "the value, read as the property's type; empty clears"}}},
		{data.PropSet, "clear", "cleared", "clear a property", []oden.Parameter{paramProp}},
		{data.PropToggle, "toggle", "toggled", "flip a two-state property (any other steps to its next value)", []oden.Parameter{paramProp}},
		{data.PropCycle, "cycle", "cycled", "step a property to its next value from the noun's schema", []oden.Parameter{
			paramProp,
			{Name: "values", Type: "string", Description: "comma-separated values to step through instead of the property's own"},
			{Name: "dir", Type: "int", Description: "1 steps forward (default), -1 back"}}},
	}
	var children []oden.Command
	for _, o := range ops {
		params := append(o.params, paramOver, paramOverDepth, paramFormat)
		children = append(children, oden.Command{
			Name:       o.name,
			Summary:    fmt.Sprintf("%s of a %s (record.prop.%s)", o.summary, noun, o.op),
			Usage:      "[<id>] --prop P [--over LIST|REFS] [--format json|table]",
			Parameters: params,
			Handle: func(c *oden.Ctx) error {
				p, err := c.Parse(params)
				if err != nil {
					return err
				}
				op := data.PropOp{Op: o.op, Prop: strings.TrimSpace(p.String("prop")), Dir: p.Int("dir"), Action: "record.prop." + o.op}
				if p.Has("value") {
					op.Value = p.String("value")
				}
				for _, v := range strings.Split(p.String("values"), ",") {
					if v = strings.TrimSpace(v); v != "" {
						op.Values = append(op.Values, v)
					}
				}
				write := func(s *data.Store) func(core.Ref, core.Actor) (*data.Record, *data.ChangeSet, error) {
					return func(ref core.Ref, actor core.Actor) (*data.Record, *data.ChangeSet, error) {
						cs, changes, err := s.ApplyPropOp([]core.Ref{ref}, op, actor)
						if err != nil {
							return nil, nil, err
						}
						rec, err := s.Get(changes[0].Ref)
						return rec, cs, err
					}
				}
				if p.Has("over") {
					return runCLIOver(c, g, p, "prop "+o.name, o.done, write)
				}
				use := fmt.Sprintf("usage: mtm %s prop %s <id> --prop P", noun, o.name)
				pos := p.Positional()
				if len(pos) > 1 {
					return errors.New(use)
				}
				query := ""
				if len(pos) == 1 {
					query = pos[0]
				}
				store, err := openStoreWithSeed(g)
				if err != nil {
					return err
				}
				defer store.Close()
				id, err := resolveStoredID(c.Context, store, kind, query, c.Stdin, use)
				if err != nil {
					return err
				}
				rec, _, err := write(store)(core.Ref{Kind: kind, ID: id}, cliActor)
				if err != nil {
					return err
				}
				return printWrote(c.Stdout, store, p, o.done, rec)
			},
		})
	}
	return oden.Command{
		Name:     "prop",
		Summary:  fmt.Sprintf("set, clear, toggle or cycle any property of a %s by name", noun),
		Children: children,
	}
}
