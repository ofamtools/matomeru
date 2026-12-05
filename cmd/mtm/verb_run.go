package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"ofam.dev/matomeru/app"
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

var paramVerbArgs = oden.Parameter{Name: "args", Type: "string", Description: `the verb's args as a JSON object ({"tweak": "ui.tweak:working"})`}

// mtmDoCommand is `mtm do VERB [REF] [--args JSON]`: any verb, run through
// the app's one trigger over the store with no terminal (app.RunVerb), on
// the record REF names ("kind:id") or none.
func mtmDoCommand(g globalOpts) oden.Command {
	params := []oden.Parameter{paramVerbArgs, paramFormat}
	return oden.Command{
		Name:       "do",
		Summary:    "run any verb (a key's, the palette's, a composed verb) on a record, with no TUI",
		Usage:      "VERB [kind:id] [--args JSON]",
		Category:   "Records",
		Parameters: params,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(params)
			if err != nil {
				return err
			}
			pos := p.Positional()
			if len(pos) < 1 || len(pos) > 2 {
				return fmt.Errorf("usage: mtm do VERB [kind:id] [--args JSON]")
			}
			var target *core.Ref
			if len(pos) == 2 {
				refs, err := data.ParseRefs(pos[1])
				if err != nil || len(refs) != 1 {
					return fmt.Errorf("mtm do: %q is not one kind:id", pos[1])
				}
				target = &refs[0]
			}
			return runVerbCLI(c, g, p, pos[0], target)
		},
	}
}

// nounVerbCommands are the composed verbs named after kind (ui.tweak.load)
// as `mtm <noun> <name> [<id>] [--args JSON]`, each run like mtm do.
func nounVerbCommands(kind string, g globalOpts) []oden.Command {
	var out []oden.Command
	for _, v := range app.NounVerbs(kind) {
		params := []oden.Parameter{paramVerbArgs, paramFormat}
		for _, sp := range v.Params {
			params = append(params, oden.Parameter{Name: sp.Name, Type: "string", Description: sp.Description})
		}
		out = append(out, oden.Command{
			Name:       v.Name,
			Summary:    v.Description + " (" + v.ID + ")",
			Usage:      "[<id>] [--<param> VALUE] [--args JSON]",
			Parameters: params,
			Handle: func(c *oden.Ctx) error {
				p, err := c.Parse(params)
				if err != nil {
					return err
				}
				pos := p.Positional()
				if len(pos) > 1 {
					return fmt.Errorf("usage: mtm %s %s [<id>]", kind, v.Name)
				}
				var target *core.Ref
				if len(pos) == 1 {
					target = &core.Ref{Kind: kind, ID: pos[0]}
				}
				extra := map[string]any{}
				for _, sp := range v.Params {
					if p.Has(sp.Name) {
						extra[sp.Name] = p.String(sp.Name)
					}
				}
				return runVerbCLI(c, g, p, v.ID, target, extra)
			},
		})
	}
	return out
}

// runVerbCLI builds the app over the store and runs verb on target.
func runVerbCLI(c *oden.Ctx, g globalOpts, p oden.Parsed, verb string, target *core.Ref, extra ...map[string]any) error {
	args := map[string]any{}
	if raw := strings.TrimSpace(p.String("args")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			return fmt.Errorf("--args: %w", err)
		}
	}
	for _, m := range extra {
		for k, v := range m {
			args[k] = v
		}
	}
	store, err := openStoreWithSeed(g)
	if err != nil {
		return err
	}
	defer store.Close()
	a, err := app.New(store, app.Options{ConfigDir: configDir()})
	if err != nil {
		return err
	}
	// New installs the app's own reader, which serves what a running UI
	// loop has read; with no loop, serve the sources the CLI's way again.
	app.ServeSources(store, configDir())
	status, err := a.RunVerb(verb, target, args, cliActor)
	if err != nil {
		return err
	}
	out := map[string]any{"verb": verb, "status": status}
	if target != nil {
		out["target"] = data.RefText(*target)
	}
	if p.Format() == "json" {
		return printJSON(c.Stdout, out)
	}
	if status == "" {
		status = verb + ": done"
	}
	fmt.Fprintln(c.Stdout, status)
	return nil
}
