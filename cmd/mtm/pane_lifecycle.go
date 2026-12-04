package main

import (
	"errors"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/oden"
)

// mtmPaneLifecycleCommands are `mtm pane deprecate|undeprecate|handoff
// refresh|rotate`: the CLI face of the pane.deprecate, pane.undeprecate,
// pane.handoff.refresh and pane.rotate verbs, through the same PaneTools the
// MCP gateway serves.
func mtmPaneLifecycleCommands(g globalOpts) []oden.Command {
	// onePane runs fn over the store's PaneTools with the one pane the
	// command line names.
	onePane := func(c *oden.Ctx, p oden.Parsed, use string, fn func(tools *mcpui.PaneTools, paneID string) (any, error)) error {
		pos := p.Positional()
		if len(pos) != 1 {
			return errors.New(use)
		}
		store, err := openStoreWithSeed(g)
		if err != nil {
			return err
		}
		defer store.Close()
		id, err := resolveRecordID(c.Context, store, data.KindPane, pos[0], c.Stdin, use)
		if err != nil {
			return err
		}
		res, err := fn(newCLIToolbox(g, store).Panes, id)
		if err != nil {
			return err
		}
		return emit(c.Stdout, p, res, oden.View{})
	}
	plain := func(name, summary, use string, fn func(tools *mcpui.PaneTools, c *oden.Ctx, paneID string) (any, error)) oden.Command {
		return oden.Command{
			Name: name, Summary: summary, Usage: "<pane-id>",
			Handle: func(c *oden.Ctx) error {
				p, err := c.Parse(nil)
				if err != nil {
					return err
				}
				return onePane(c, p, use, func(tools *mcpui.PaneTools, id string) (any, error) {
					return fn(tools, c, id)
				})
			},
		}
	}
	rotateParams := []oden.Parameter{
		{Name: "harness", Type: "string", Description: "Harness of the new pane (defaults to the old pane's)"},
		{Name: "title", Type: "string", Description: "Title of the new pane (defaults to the old pane's)"},
		{Name: "prompt", Type: "string", Description: "Extra instruction appended to the continuation prompt"},
		{Name: "no-refresh", Type: "bool", Description: "Use the handoff document as it stands instead of running the summarizer first"},
		{Name: "no-launch", Type: "bool", Description: "Create the new pane record and relations without spawning a live PTY"},
		{Name: "on-done-notify", Type: "string", Description: "Pane ID mailed on the new pane's agent.done/needs_input/blocked"},
	}
	return []oden.Command{
		plain("deprecate", "mark a pane deprecated: still listed and readable, replaced by the pane that continues it",
			"usage: mtm pane deprecate <pane-id>",
			func(tools *mcpui.PaneTools, _ *oden.Ctx, id string) (any, error) {
				return tools.Deprecate(cliActor, mcpui.PaneStateArgs{Pane: id})
			}),
		plain("undeprecate", "clear a pane's deprecated state",
			"usage: mtm pane undeprecate <pane-id>",
			func(tools *mcpui.PaneTools, _ *oden.Ctx, id string) (any, error) {
				return tools.Undeprecate(cliActor, mcpui.PaneStateArgs{Pane: id})
			}),
		{
			Name:    "handoff",
			Summary: "the pane's rolling handoff document, kept current by a cheap background model",
			Children: []oden.Command{
				plain("refresh", "bring the pane's handoff document up to date now",
					"usage: mtm pane handoff refresh <pane-id>",
					func(tools *mcpui.PaneTools, c *oden.Ctx, id string) (any, error) {
						return tools.HandoffRefresh(c.Context, cliActor, mcpui.PaneHandoffRefreshArgs{Pane: id})
					}),
			},
		},
		{
			Name:       "rotate",
			Summary:    "replace a pane with a fresh one that continues from its handoff document",
			Usage:      "<pane-id> [--harness H] [--title T] [--prompt TEXT] [--no-refresh] [--no-launch]",
			Parameters: rotateParams,
			Handle: func(c *oden.Ctx) error {
				p, err := c.Parse(rotateParams)
				if err != nil {
					return err
				}
				use := "usage: mtm pane rotate <pane-id> [--harness H]"
				return onePane(c, p, use, func(tools *mcpui.PaneTools, id string) (any, error) {
					args := mcpui.PaneRotateArgs{
						Pane:      id,
						Harness:   p.String("harness"),
						Title:     p.String("title"),
						Prompt:    p.String("prompt"),
						NoRefresh: p.Bool("no-refresh"),
						NoLaunch:  p.Bool("no-launch"),
					}
					if notify := strings.TrimSpace(p.String("on-done-notify")); notify != "" {
						args.OnDone = &mcpui.PaneOnDone{NotifyPane: notify}
					}
					return tools.Rotate(c.Context, cliActor, args)
				})
			},
		},
	}
}
