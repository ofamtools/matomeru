package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// cliClipboardText reads the clipboard for context.extract's clipboard
// target. Tests swap it.
var cliClipboardText = mcpui.SystemClipboardText

// contextExtractParams are the flags context extraction takes besides its
// target.
var contextExtractParams = []oden.Parameter{
	{Name: "pane", Type: "string", Description: "Pane the results are related to (default $MTM_PANE_ID)"},
	{Name: "task", Type: "string", Description: "Task (project) the results are related to (default the pane's task)"},
	{Name: "dry-run", Type: "bool", Description: "Report what the rules find; write nothing"},
}

// mtmContextExtractSubcmd is `mtm context extract`: the context.extract
// verb with its target as a flag or the one positional word.
func mtmContextExtractSubcmd(g globalOpts) oden.Command {
	params := append([]oden.Parameter{
		{Name: "target", Type: "string", Description: "clipboard, a record ref (kind:id), or a file or directory path"},
	}, contextExtractParams...)
	use := "usage: mtm context extract --target clipboard|KIND:ID|PATH [--pane ID] [--task ID] [--dry-run] [--json]"
	return oden.Command{
		Name:       "extract",
		Summary:    "run the context extraction rules over the clipboard, a record or a path and store what they find as context (idempotent)",
		Usage:      "--target clipboard|KIND:ID|PATH [--pane ID] [--task ID] [--dry-run] [--json]",
		Parameters: params,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(params)
			if err != nil {
				return err
			}
			target := p.String("target")
			if pos := p.Positional(); len(pos) == 1 && target == "" {
				target = pos[0]
			} else if len(pos) != 0 || target == "" {
				return errors.New(use)
			}
			return runContextExtract(c, g, p, target)
		},
	}
}

// mtmExtractContextVerb is `mtm <noun> extract-context <id>`: context.extract
// with that record as its target, on every noun.
func mtmExtractContextVerb(noun, kind string, g globalOpts) oden.Command {
	use := fmt.Sprintf("usage: mtm %s extract-context <id> [--pane ID] [--task ID] [--dry-run] [--json]", noun)
	return oden.Command{
		Name:       "extract-context",
		Summary:    fmt.Sprintf("run the context extraction rules over a %s's text and store what they find as context (idempotent)", noun),
		Usage:      "[<id>] [--pane ID] [--task ID] [--dry-run] [--json]",
		Parameters: contextExtractParams,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(contextExtractParams)
			if err != nil {
				return err
			}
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
			id, err := resolveRecordID(c.Context, store, kind, query, c.Stdin, use)
			store.Close()
			if err != nil {
				return err
			}
			return runContextExtract(c, g, p, data.RefText(core.Ref{Kind: kind, ID: id}))
		},
	}
}

// runContextExtract calls context.extract through the CLI toolbox (the same
// call MCP makes) and prints what it found.
func runContextExtract(c *oden.Ctx, g globalOpts, p oden.Parsed, target string) error {
	store, err := openStoreWithSeed(g)
	if err != nil {
		return err
	}
	defer store.Close()
	args := mcpui.ContextExtractArgs{Target: target, Pane: p.String("pane"), Task: p.String("task"), DryRun: p.Bool("dry-run")}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	box := newCLIToolbox(g, store)
	actor := cliActor
	if pane := os.Getenv(mcpui.EnvPaneID); pane != "" {
		actor = core.Actor{Kind: "agent", ID: pane, Label: "mtm context extract"}
	}
	out, err := box.Call(c.Context, actor, mcpui.ToolContextExtract, raw)
	if err != nil {
		return err
	}
	res, ok := out.(*mcpui.ContextExtractResult)
	if !ok || p.Format() == "json" {
		return printJSON(c.Stdout, out)
	}
	return printContextExtract(c, store, res)
}

// printContextExtract is the text form: a summary line, then one row per
// value found (kind, value, its context record, new or not), then notes.
func printContextExtract(c *oden.Ctx, store *data.Store, res *mcpui.ContextExtractResult) error {
	verb := "extracted"
	if res.DryRun {
		verb = "would extract"
	}
	from := res.TargetKind + " " + res.Target
	switch {
	case res.Source != nil && res.TargetKind == mcpui.ExtractFromRecord:
		from = res.TargetKind + " " + refLabel(store, *res.Source)
	case res.Source != nil:
		from += " (" + data.RefText(*res.Source) + ")" // a path's own context record
	}
	fmt.Fprintf(c.Stdout, "%s %d from %s: %d new, %d related\n", verb, res.Found, from, res.Created, res.Related)
	tw := tabwriter.NewWriter(c.Stdout, 0, 2, 2, ' ', 0)
	for _, it := range res.Items {
		rec, state := "", ""
		if it.Context != nil {
			rec = data.RefText(it.Context.Ref())
			state = "seen"
			if it.Created {
				state = "new"
			}
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", it.Kind, oneLine(it.Value, 80), rec, state)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	for _, n := range res.Notes {
		fmt.Fprintf(c.Stdout, "note: %s\n", n)
	}
	return nil
}

// refLabel is r's chip label with its kind:id beside it.
func refLabel(store *data.Store, r core.Ref) string {
	return store.ResolveRefsFor([]core.Ref{r}).Presentation(r, data.FormChip).Label + " (" + data.RefText(r) + ")"
}

// oneLine is s on one line, clipped to n runes.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
