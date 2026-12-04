package views

import (
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

// Commands the Index header names in its action hints. A host binds them.
const (
	CmdIndexFilter  = "table.filter.field.pick"
	CmdIndexSort    = "table.sort.field.pick"
	CmdIndexGroup   = "table.group.field.pick"
	CmdIndexColumns = "table.columns.pick"
	CmdIndexPresets = "table.preset.pick"
	CmdIndexNouns   = "nouns.pick"
	CmdIndexLayout  = "work.layout.toggle"
)

// IndexOptions carry what the Index header shows beyond the table's own
// state. The zero value draws the plain header.
type IndexOptions struct {
	// RichHeader shows a badge for every active view control (filter, sort,
	// group, columns, preset) and an action hint for each of their keys.
	RichHeader bool
	// QuerySummary is the applied Zero-Field query in words; empty is none.
	QuerySummary string
	// Preset is the name of the saved preset that is applied; empty is none.
	Preset string
	// CustomColumns reports that the columns are the user's own choice;
	// TotalColumns is how many the table could show.
	CustomColumns bool
	TotalColumns  int
	// Hierarchical reports that the noun also has a tree layout.
	Hierarchical bool
}

// IndexView renders the Index page of a schema around its table. The table
// node is id+".table"; when focused, the context chain is the focused row's
// record (its kind and Ref), then the index, then the app.
func IndexView(schema data.Schema, tbl *table.Model, id string) ui.ViewNode {
	return IndexViewWith(schema, tbl, id, IndexOptions{})
}

// sortBadges are one badge per active sort key: an arrow and the field title.
func sortBadges(schema data.Schema, tbl *table.Model) []ui.Badge {
	keys := tbl.SortKeys
	if len(keys) == 0 && tbl.SortField != "" {
		keys = []table.SortKey{{Field: tbl.SortField, Dir: tbl.SortDir}}
	}
	var out []ui.Badge
	for _, k := range keys {
		arrow := ""
		switch k.Dir {
		case table.SortAsc:
			arrow = "↑ "
		case table.SortDesc:
			arrow = "↓ "
		default:
			continue
		}
		out = append(out, ui.Badge{Text: arrow + fieldTitle(schema, k.Field), Tone: "info"})
	}
	return out
}

// filterBadges are the count of shown rows and the filter that narrows them.
func filterBadges(tbl *table.Model, shown int, opts IndexOptions) []ui.Badge {
	count := fmt.Sprintf("%d", shown)
	if shown != len(tbl.Rows) {
		count = fmt.Sprintf("%d of %d", shown, len(tbl.Rows))
	}
	badges := []ui.Badge{{Text: count}}
	if tbl.Query != "" {
		mode := tbl.MatchMode
		if mode == "" {
			mode = table.MatchSubstring
		}
		filter := "/" + tbl.Query
		if tbl.FilterField != "" && tbl.FilterField != AnyField {
			filter = tbl.FilterField + " " + filter
		}
		badges = append(badges, ui.Badge{Text: filter + " (" + string(mode) + ")", Tone: "accent"})
	}
	if tbl.FilterErr != "" {
		badges = append(badges, ui.Badge{Text: "invalid regex, matching as text", Tone: "error"})
	}
	if opts.RichHeader && opts.QuerySummary != "" {
		badges = append(badges, ui.Badge{Text: opts.QuerySummary, Tone: "accent"})
	}
	return badges
}

// shapeBadges are the sort, group, columns and preset the table is shown in.
func shapeBadges(schema data.Schema, tbl *table.Model, opts IndexOptions) []ui.Badge {
	var badges []ui.Badge
	if opts.RichHeader {
		badges = sortBadges(schema, tbl)
	}
	if tbl.GroupField != "" {
		group := ui.Badge{Text: "by " + fieldTitle(schema, tbl.GroupField)}
		if opts.RichHeader {
			group.Tone = "accent"
		}
		badges = append(badges, group)
	}
	if opts.RichHeader && opts.CustomColumns {
		badges = append(badges, ui.Badge{Text: fmt.Sprintf("cols %d/%d", len(tbl.Columns), max(opts.TotalColumns, len(tbl.Columns))), Tone: "info"})
	}
	if opts.RichHeader && opts.Preset != "" {
		badges = append(badges, ui.Badge{Text: "preset " + opts.Preset, Tone: "success"})
	}
	return badges
}

// selectionBadges are the visual selection and the marked rows.
func selectionBadges(tbl *table.Model) []ui.Badge {
	var badges []ui.Badge
	if tbl.VisualActive {
		badges = append(badges, ui.Badge{Text: fmt.Sprintf("VISUAL · %d", len(tbl.VisualRows())), Tone: "accent"})
	}
	if n := len(tbl.Marked); n > 0 {
		badges = append(badges, ui.Badge{Text: fmt.Sprintf("%d marked", n), Tone: "warning"})
	}
	return badges
}

// indexActions are the header's key hints.
func indexActions(schema data.Schema, opts IndexOptions) []ui.ActionHint {
	actions := []ui.ActionHint{
		{Key: "enter", Label: "open", Command: CmdOpen},
		{Key: "n", Label: "new", Command: CmdNew, Args: map[string]any{"kind": schema.Kind}},
		{Key: "e", Label: "edit", Command: CmdEdit},
	}
	if opts.RichHeader {
		actions = append(actions,
			ui.ActionHint{Key: "f", Label: "filter", Command: CmdIndexFilter},
			ui.ActionHint{Key: "g s", Label: "sort", Command: CmdIndexSort},
			ui.ActionHint{Key: "g b", Label: "group", Command: CmdIndexGroup},
			ui.ActionHint{Key: "g ,", Label: "columns", Command: CmdIndexColumns},
			ui.ActionHint{Key: "g v", Label: "presets", Command: CmdIndexPresets},
			ui.ActionHint{Key: "g n", Label: "nouns", Command: CmdIndexNouns},
		)
	}
	if opts.RichHeader && opts.Hierarchical {
		actions = append(actions, ui.ActionHint{Key: "g t", Label: "table/tree", Command: CmdIndexLayout})
	}
	return append(actions,
		ui.ActionHint{Key: "s", Label: "star", Command: CmdStar},
		ui.ActionHint{Key: "a", Label: "archive", Command: CmdArchive},
		ui.ActionHint{Key: "Z", Label: "snooze", Command: CmdSnooze},
	)
}

// IndexViewWith is IndexView with the header the options ask for.
func IndexViewWith(schema data.Schema, tbl *table.Model, id string, opts IndexOptions) ui.ViewNode {
	node := tbl.View(id + ".table")
	if node.Facts == nil {
		node.Facts = map[string]any{}
	}
	node.Facts["hasFilter"] = tbl.Query != ""
	if node.Scope == "" {
		// No row is focused (an empty list): the context is the type alone.
		node.Scope, node.Ref = schema.Kind, &core.Ref{Kind: schema.Kind}
	}
	shown := len(tbl.Filtered())
	badges := append(filterBadges(tbl, shown, opts), shapeBadges(schema, tbl, opts)...)
	badges = append(badges, selectionBadges(tbl)...)
	title := schema.Plural
	if title == "" {
		title = schema.Kind
	}
	return ui.ViewNode{
		ID: id, Kind: ui.KindPanel, Scope: ScopeIndex, Filter: &ui.FilterSpec{ID: node.ID}, Title: title, Border: true, Badges: badges,
		Facts:    map[string]any{"kind": schema.Kind, "rowCount": shown, "hasFilter": tbl.Query != ""},
		Actions:  indexActions(schema, opts),
		Children: []ui.ViewNode{node},
	}
}
