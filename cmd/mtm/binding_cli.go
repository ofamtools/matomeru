package main

import (
	"errors"
	"fmt"
	"io"

	"ofam.dev/matomeru/app"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// mtmBindingCommand is `mtm binding`: the effective key bindings as the
// keymap reads them (list) and their check. Every other verb of the binding
// noun (get, star, archive, ...) is the generic noun command's.
func mtmBindingCommand() oden.Command {
	listParams := []oden.Parameter{
		{Name: "all", Type: "bool", Description: "Include hidden and class bindings"},
	}
	return oden.Command{
		Name:     "binding",
		Aliases:  []string{"bindings"},
		Summary:  "list and check key bindings",
		Category: "Configuration",
		Children: []oden.Command{
			{
				Name:       "list",
				Summary:    "list effective key bindings",
				Usage:      "[--all] [--json]",
				Parameters: listParams,
				Handle: func(sc *oden.Ctx) error {
					p, err := sc.Parse(listParams)
					if err != nil {
						return err
					}
					if len(p.Positional()) != 0 {
						return errors.New("usage: mtm binding list [--all] [--json]")
					}
					v, err := app.Inspect(app.InspectBindings, configDir())
					if err != nil {
						return err
					}
					rows, _ := v.([]core.Binding)
					if !p.Bool("all") {
						filtered := make([]core.Binding, 0, len(rows))
						for _, b := range rows {
							if (b.Hint == "" && b.As == "") || b.Class != "" {
								continue
							}
							filtered = append(filtered, b)
						}
						rows = filtered
					}
					if p.Format() == "json" {
						return printJSON(sc.Stdout, rows)
					}
					_, err = io.WriteString(sc.Stdout, app.InspectText(rows))
					return err
				},
			},
			{
				Name:    "check",
				Summary: "validate key bindings and report errors",
				Usage:   "[--json]",
				Handle: func(sc *oden.Ctx) error {
					p, err := sc.Parse(nil)
					if err != nil {
						return err
					}
					if len(p.Positional()) != 0 {
						return errors.New("usage: mtm binding check [--json]")
					}
					rep, err := app.CheckBindings(configDir())
					if err != nil {
						return err
					}
					if p.Format() == "json" {
						if err := printJSON(sc.Stdout, rep); err != nil {
							return err
						}
					} else {
						fmt.Fprintf(sc.Stdout, "bindings: %d total, %d errors, %d warnings\n", rep.Total, len(rep.Errors), len(rep.Warnings))
						for _, e := range rep.Errors {
							fmt.Fprintf(sc.Stdout, "ERROR [%s %s %s] %s: %s\n", e.Mode, e.Scope, e.Keys, e.Command, e.Message)
						}
					}
					if len(rep.Errors) > 0 {
						return fmt.Errorf("binding check found %d error(s)", len(rep.Errors))
					}
					return nil
				},
			},
		},
	}
}
