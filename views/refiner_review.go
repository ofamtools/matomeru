package views

import (
	"cmp"
	"fmt"
	"strings"

	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

// RefinerReviewRow is one proposal as seen under one of its raw sources.
type RefinerReviewRow struct {
	Group, Source, Title, Change string
	Checked                      bool
	Flags                        RowFlags // the proposal's flags, drawn in the left flag gutter
}

// RefinerReviewBody projects the grouped proposal summary alongside the
// focused proposal's editable form.
func RefinerReviewBody(id string, rows []RefinerReviewRow, active, checked int, features []string, actions []ui.ActionHint, edit ui.ViewNode, style StyleOptions) ui.ViewNode {
	summary := refinerReviewTable(id+".proposals", rows, active, style)
	message := fmt.Sprintf("%d checked · ctrl+p / ctrl+n change proposal", checked)
	if len(features) > 0 {
		message += " · Features " + strings.Join(features, ", ")
	}
	footer := refinerReviewText(id+".actions", refinerActionKeys(actions))
	footer.Actions = actions
	note := refinerReviewText(id+".leaveRaw", "Leave raw dismisses all open proposals for the checked items’ sources.")
	return ui.ViewNode{
		ID: id + ".body", Kind: ui.KindPanel, Gap: 1,
		Facts:    map[string]any{"hasCheckedProposals": checked > 0},
		Children: []ui.ViewNode{summary, refinerReviewText(id+".selection", message), edit, footer, note},
	}
}

func refinerReviewTable(id string, rows []RefinerReviewRow, active int, style StyleOptions) ui.ViewNode {
	columns := []table.Column{
		{Key: "check", Title: "✓", Width: 2},
		{Key: "source", Title: "Raw source", Width: 26},
		{Key: "proposal", Title: "Proposal"},
		{Key: "change", Title: "Change", Width: 9},
	}
	entries := make([]table.Row, 0, len(rows))
	pageSize := min(len(rows), 5)
	offset := max(0, active-pageSize+1)
	for i, row := range rows {
		source := row.Source
		if i > 0 && i != offset && rows[i-1].Group == row.Group {
			source = ""
		}
		check := "☐"
		if row.Checked {
			check = "☑"
		}
		entry := table.Row{ID: fmt.Sprint(i), Cells: map[string]any{
			"check": check, "source": source, "proposal": row.Title, "change": row.Change,
		}}
		if i == active {
			entry.Tone = "accent"
		}
		SetRowFlagGutter(&entry, row.Flags, style)
		entries = append(entries, entry)
	}
	model := table.New(columns, entries)
	ApplyFlagGutter(model, style)
	model.SelectedIdx, model.PageSize, model.Offset = active, pageSize, offset
	node := model.View(id)
	node.Focusable = false
	node.Box.MaxH = model.PageSize + 2
	return node
}

func refinerActionKeys(actions []ui.ActionHint) string {
	keys := make([]string, 0, len(actions))
	for _, action := range actions {
		keys = append(keys, action.Key+" "+action.Label)
	}
	return strings.Join(keys, "  ·  ")
}

// RefinerPromptBody presents the dispatch identity above the full prompt form.
func RefinerPromptBody(id, profile, segment string, edit ui.ViewNode) ui.ViewNode {
	return ui.ViewNode{
		ID: id + ".body", Kind: ui.KindPanel, Gap: 1,
		Children: []ui.ViewNode{
			refinerReviewText(id+".dispatch", "Profile "+profile+" · Segment "+cmp.Or(segment, "profile prompt")),
			edit,
		},
	}
}

func refinerReviewText(id, text string) ui.ViewNode {
	return ui.ViewNode{ID: id, Kind: ui.KindText, Tone: "muted", Props: map[string]any{"text": text, "wrap": true}}
}
