package main

import (
	"encoding/json"
	"fmt"
	"io"

	"ofam.dev/matomeru/mcpui"
	"ofam.dev/oden"
)

func mtmRefinerCommand(g globalOpts) oden.Command {
	proposeParams := []oden.Parameter{{Name: "json", Type: "bool", Description: "Read proposal JSON from stdin and print the created items"}}
	return oden.Command{
		Name: "refiner", Summary: "refine raw work and settle proposals", Category: "Work",
		Children: []oden.Command{
			{
				Name: "propose", Summary: "submit refinement proposals from JSON on stdin", Usage: "--json",
				Parameters: proposeParams,
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse(proposeParams)
					if err != nil {
						return err
					}
					if !p.Bool("json") || len(p.Positional()) != 0 {
						return fmt.Errorf("usage: mtm refiner propose --json")
					}
					raw, err := io.ReadAll(c.Stdin)
					if err != nil {
						return err
					}
					return runRefinerCLI(c, p, g, mcpui.ToolRefinerPropose, raw)
				},
			},
			mtmRefinerIDsCommand(g, "run", mcpui.ToolRefinerRun, "dispatch raw work to the configured refiner", "sources", " [--project ID]", []oden.Parameter{
				{Name: "project", Type: "string", Description: "Project task ID when no raw IDs are supplied"},
			}),
			mtmRefinerIDsCommand(g, "approve", mcpui.ToolRefinerApprove, "approve refinement proposals", "items", "", nil),
			mtmRefinerIDsCommand(g, "approve-queue", mcpui.ToolRefinerApproveQueue, "approve proposals and add them to a queue", "items", " [--queue NAME]", []oden.Parameter{
				{Name: "queue", Type: "string", Description: "Queue name or ID (empty uses the default queue)"},
			}),
			mtmRefinerIDsCommand(g, "deny", mcpui.ToolRefinerDeny, "deny and archive refinement proposals", "items", "", nil),
			mtmRefinerIDsCommand(g, "leave-raw", mcpui.ToolRefinerLeaveRaw, "dismiss open proposals for raw sources", "sources", "", nil),
		},
	}
}

func mtmRefinerIDsCommand(g globalOpts, name, tool, summary, field, options string, params []oden.Parameter) oden.Command {
	usage := "ID [ID...]"
	if tool == mcpui.ToolRefinerRun {
		usage = "[ID...]"
	}
	usage += options
	return oden.Command{
		Name: name, Summary: summary, Usage: usage, Parameters: params,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(params)
			if err != nil {
				return err
			}
			if tool != mcpui.ToolRefinerRun && len(p.Positional()) == 0 {
				return fmt.Errorf("usage: mtm refiner %s %s", name, usage)
			}
			args := map[string]any{field: p.Positional()}
			for _, param := range params {
				args[param.Name] = p.String(param.Name)
			}
			raw, err := json.Marshal(args)
			if err != nil {
				return err
			}
			return runRefinerCLI(c, p, g, tool, raw)
		},
	}
}

func runRefinerCLI(c *oden.Ctx, p oden.Parsed, g globalOpts, tool string, raw json.RawMessage) error {
	store, err := openStoreWithSeed(g)
	if err != nil {
		return err
	}
	defer store.Close()
	actor := cliActor
	if tool == mcpui.ToolRefinerPropose {
		actor = cliLineageActor()
	}
	out, err := newCLIToolbox(g, store).Call(c.Context, actor, tool, raw)
	if err != nil {
		return err
	}
	if result, ok := out.(mcpui.RefinerRunResult); ok {
		for _, warning := range result.Warnings {
			fmt.Fprintf(c.Stderr, "mtm: warning: %s\n", warning)
		}
	}
	return emit(c.Stdout, p, out, oden.View{})
}
