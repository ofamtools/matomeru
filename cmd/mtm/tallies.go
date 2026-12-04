package main

import (
	"errors"
	"fmt"

	"ofam.dev/oden"
)

// mtmTalliesCommand rebuilds the usage tallies the store keeps as records
// and change sets are written (data/prop_tallies.go): prop usage per noun
// and change sets per action. A store rebuilds them on its own once per
// trigger version; this recounts on demand.
func mtmTalliesCommand(g globalOpts) oden.Command {
	params := []oden.Parameter{
		{Name: "json", Type: "bool", Description: "Output JSON"},
	}
	return oden.Command{
		Name:     "usage",
		Summary:  "usage tallies the store keeps as it is written (prop usage per noun, change sets per action)",
		Category: "Data",
		Children: []oden.Command{{
			Name:       "rebuild",
			Summary:    "recount every prop and action tally from the records, overrides, relations and change sets",
			Usage:      "[--json]",
			Parameters: params,
			Handle: func(c *oden.Ctx) error {
				p, err := c.Parse(params)
				if err != nil {
					return err
				}
				if len(p.Positional()) != 0 {
					return errors.New("usage: mtm usage rebuild [--json]")
				}
				store, err := openStoreWithSeed(g)
				if err != nil {
					return err
				}
				defer store.Close()
				rep, err := store.RebuildTallies()
				if err != nil {
					return err
				}
				if p.Format() == oden.FormatJSON {
					return printJSON(c.Stdout, rep)
				}
				_, err = fmt.Fprintf(c.Stdout, "recounted %d prop tallies and %d action tallies (version %s)\n", rep.Props, rep.Actions, rep.Version)
				return err
			},
		}},
	}
}
