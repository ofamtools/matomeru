package mcpui

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// ToolMap is data.map: the graph of relations around any record, as JSON,
// linked Markdown, a Mermaid flowchart or a text tree, optionally published
// as a markdown ui.page.
const ToolMap = "data.map"

// Record map output formats.
const (
	MapFormatJSON    = "json"
	MapFormatMD      = "md"
	MapFormatMermaid = "mermaid"
	MapFormatTree    = "tree"
)

// MapFormats are the formats data.map renders.
var MapFormats = []string{MapFormatJSON, MapFormatMD, MapFormatMermaid, MapFormatTree}

// MapArgs are the arguments of data.map. The root is ref ("kind:id" or
// {kind, id}), or kind and id.
type MapArgs struct {
	Ref             json.RawMessage `json:"ref,omitempty"`
	Kind            string          `json:"kind,omitempty"`
	ID              string          `json:"id,omitempty"`
	Depth           int             `json:"depth,omitempty"`
	Dir             string          `json:"dir,omitempty"`
	MaxNodes        int             `json:"maxNodes,omitempty"`
	IncludeArchived bool            `json:"includeArchived,omitempty"`
	Format          string          `json:"format,omitempty"`
	PublishPage     bool            `json:"publishPage,omitempty"`
	Pane            string          `json:"pane,omitempty"`
	Task            string          `json:"task,omitempty"`
	Slug            string          `json:"slug,omitempty"`
	Title           string          `json:"title,omitempty"`
	By              string          `json:"by,omitempty"`
}

// MapResult is what data.map returns: the map, its text in the asked
// format (none for json) and the page it was published to.
type MapResult struct {
	Map    data.RecordMap `json:"map"`
	Format string         `json:"format"`
	Text   string         `json:"text,omitempty"`
	Page   *PageResult    `json:"page,omitempty"`
}

func mapToolSpecs() []ToolSpec {
	return []ToolSpec{{
		Name: ToolMap,
		Description: "Map the relations around any record, several hops deep, in either or both directions: every record it reaches once (cycles end there), every relation once. " +
			"format json (the default) returns {map}; md, mermaid and tree also return the rendering as text (md is a linked Markdown report with a Mermaid flowchart). " +
			"publishPage writes the Markdown map to a ui.page (updated in place when its slug exists) linked to the pane and to the task given, or the root's task. Returns {map, format, text, page}.",
		InputSchema: object(nil, props{
			"ref":             props{"description": "root record: \"kind:id\" string or {kind, id} object (or give kind and id)"},
			"kind":            text("root record kind (with id)"),
			"id":              text("root record ID (with kind)"),
			"depth":           count(fmt.Sprintf("hops to follow (default %d, at most %d)", data.RecordMapDefaultDepth, data.RecordMapMaxDepth)),
			"dir":             props{"type": "string", "enum": []string{data.MapDirBoth, data.MapDirOut, data.MapDirIn}, "description": "relations to follow from each record (default both)"},
			"maxNodes":        count(fmt.Sprintf("most records on the map (default %d, at most %d)", data.RecordMapDefaultMaxNodes, data.RecordMapMaxNodes)),
			"includeArchived": props{"type": "boolean", "description": "map archived records too"},
			"format":          props{"type": "string", "enum": MapFormats, "description": "rendering returned as text (default json: none)"},
			"publishPage":     props{"type": "boolean", "description": "publish the Markdown map as a ui.page"},
			"pane":            text("pane the page belongs to; default $" + EnvPaneID),
			"task":            text("task the page is linked to; default the root record's task, else $" + EnvTaskID),
			"slug":            text("page slug (default map-<kind>-<id>); an existing page with it is updated"),
			"title":           text("page title (default Map: <kind>:<id> — <title>)"),
			"by":              text("agent ID recorded as the page's writer"),
		}),
	}}
}

// RenderRecordMap is m in format: "" for json, else its text.
func RenderRecordMap(m data.RecordMap, format string) (string, error) {
	switch cmp.Or(format, MapFormatJSON) {
	case MapFormatJSON:
		return "", nil
	case MapFormatMD:
		return views.RecordMapMarkdown(m), nil
	case MapFormatMermaid:
		return views.RecordMapMermaid(m), nil
	case MapFormatTree:
		return views.RecordMapTree(m), nil
	}
	return "", fmt.Errorf("format %q is not one of %s", format, strings.Join(MapFormats, ", "))
}

// callMap is data.map over the toolbox: the pane and task default from the
// call's environment.
func (b *Toolbox) callMap(ctx context.Context, actor core.Actor, raw json.RawMessage, getenv func(string) string) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var args MapArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	res, err := b.Map(agentActor(actor, args.By), args, getenv)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ToolMap, err)
	}
	return res, nil
}

// Map builds the map args name, renders it and, with PublishPage, writes it
// to a page. getenv (nil is no environment) gives the default pane and task.
func (b *Toolbox) Map(actor core.Actor, args MapArgs, getenv func(string) string) (*MapResult, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	root, err := mapRoot(args)
	if err != nil {
		return nil, err
	}
	store := b.Data.store
	m, err := store.BuildRecordMap(root, data.RecordMapOptions{
		Depth: args.Depth, Direction: args.Dir, MaxNodes: args.MaxNodes, IncludeArchived: args.IncludeArchived,
	})
	if err != nil {
		return nil, err
	}
	out := &MapResult{Map: m, Format: cmp.Or(args.Format, MapFormatJSON)}
	if out.Text, err = RenderRecordMap(m, args.Format); err != nil {
		return nil, err
	}
	if !args.PublishPage {
		return out, nil
	}
	pane := cmp.Or(strings.TrimSpace(args.Pane), getenv(EnvPaneID))
	task := strings.TrimSpace(args.Task)
	if task == "" {
		if rec, err := store.Get(root); err == nil {
			if ref, ok := rec.RefField("task"); ok {
				task = ref.ID
			}
		}
	}
	task = cmp.Or(task, getenv(EnvTaskID))
	rootNode, _ := m.Node(root)
	title := cmp.Or(strings.TrimSpace(args.Title), fmt.Sprintf("Map: %s — %s", data.RefText(root), rootNode.Title))
	slug := cmp.Or(strings.TrimSpace(args.Slug), config.PageDefinition{Title: "map " + root.Kind + " " + root.ID}.Route())
	body := ui.ViewNode{ID: "map", Kind: ui.KindMarkdown, Props: map[string]any{"markdown": views.RecordMapMarkdown(m)}}
	page, err := b.Router.findPage(pane, slug)
	switch {
	case err == nil:
		saved, err := b.Router.savePage(page, body, map[string]any{"title": title}, actor)
		if err != nil {
			return nil, err
		}
		out.Page = result(saved)
	case errors.Is(err, data.ErrNotFound):
		if out.Page, err = b.Router.CreatePage(actor, CreatePageArgs{Pane: pane, Task: task, Title: title, Slug: slug, Root: body}); err != nil {
			return nil, err
		}
	default:
		return nil, err
	}
	return out, nil
}

// mapRoot is the root record data.map names.
func mapRoot(args MapArgs) (core.Ref, error) {
	if len(bytes.TrimSpace(args.Ref)) > 0 {
		return parseFlexibleRef(args.Ref)
	}
	if args.Kind == "" || args.ID == "" {
		return core.Ref{}, errors.New("ref is required: \"kind:id\", {kind, id}, or kind and id")
	}
	return core.Ref{Kind: args.Kind, ID: args.ID}, nil
}
