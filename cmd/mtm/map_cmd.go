package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/oden"
)

// mtmMapCommand is `mtm map <kind:id>`: the graph of relations around any
// record, the same data.map the MCP gateway serves, as a text tree,
// linked Markdown, a Mermaid flowchart or JSON; --publish writes the
// Markdown map to a ui.page.
func mtmMapCommand(g globalOpts) oden.Command {
	use := "usage: mtm map <kind:id> [--depth 2] [--dir both|out|in] [--max-nodes 80] [--format tree|md|mermaid|json] [--publish] [--pane ID]"
	params := []oden.Parameter{
		{Name: "depth", Type: "int", Default: fmt.Sprint(data.RecordMapDefaultDepth), Description: fmt.Sprintf("Hops to follow (at most %d)", data.RecordMapMaxDepth)},
		{Name: "dir", Type: "string", Default: data.MapDirBoth, Enum: []string{data.MapDirBoth, data.MapDirOut, data.MapDirIn}, Description: "Relations to follow from each record"},
		{Name: "max-nodes", Type: "int", Default: fmt.Sprint(data.RecordMapDefaultMaxNodes), Description: fmt.Sprintf("Most records on the map (at most %d)", data.RecordMapMaxNodes)},
		{Name: "archived", Type: "bool", Description: "Map archived records too"},
		{Name: "format", Type: "string", Default: mcpui.MapFormatTree, Enum: mcpui.MapFormats, Description: "tree (default), md (linked Markdown with a Mermaid diagram), mermaid or json (--json is the same)"},
		{Name: "publish", Type: "bool", Description: "Publish the Markdown map as a ui.page (updated in place when its slug exists)"},
		{Name: "pane", Type: "string", Description: "Pane the published page belongs to (default $" + mcpui.EnvPaneID + ")"},
		{Name: "task", Type: "string", Description: "Task the published page is linked to (default the root's task, else $" + mcpui.EnvTaskID + ")"},
		{Name: "slug", Type: "string", Description: "Published page slug (default map-<kind>-<id>)"},
		{Name: "title", Type: "string", Description: "Published page title"},
	}
	return oden.Command{
		Name:       "map",
		Summary:    "map the relations around any record, several hops deep: a tree, linked Markdown, Mermaid or JSON",
		Category:   "Records",
		Usage:      "<kind:id> [--depth N] [--dir both|out|in] [--max-nodes N] [--format tree|md|mermaid|json] [--publish] [--pane ID]",
		Parameters: params,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(params)
			if err != nil {
				return err
			}
			pos := p.Positional()
			if len(pos) != 1 {
				return errors.New(use)
			}
			root, err := parseRefArg(pos[0])
			if err != nil {
				return err
			}
			format := p.String("format")
			if p.Bool("json") {
				format = mcpui.MapFormatJSON
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			res, err := mcpui.NewToolbox(store, nil).Map(cliActor, mcpui.MapArgs{
				Kind: root.Kind, ID: root.ID, Depth: p.Int("depth"), Dir: p.String("dir"), MaxNodes: p.Int("max-nodes"),
				IncludeArchived: p.Bool("archived"), Format: format, PublishPage: p.Bool("publish"),
				Pane: p.String("pane"), Task: p.String("task"), Slug: p.String("slug"), Title: p.String("title"),
			}, os.Getenv)
			if err != nil {
				return err
			}
			if format == mcpui.MapFormatJSON {
				return printJSON(c.Stdout, res)
			}
			text := res.Text
			if res.Page != nil {
				text = strings.TrimRight(text, "\n") + fmt.Sprintf("\n\npublished %s (slug %s)\n", data.RefText(res.Page.Ref), res.Page.Slug)
			}
			_, err = fmt.Fprint(c.Stdout, text)
			return err
		},
	}
}
