package views

import (
	"maps"
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// Record page cells (ShowOptions.CellFocus). A row of cells is an HStack of
// focusable text nodes that share the fact cellRow (the row's ID) and number
// their column in cellCol: a field row's name is column 0 and its value
// column 1; a relation line's title is column 1 and its summary column 2, so
// the value and the title line up as the column the focus starts in.
const (
	// FactCellRow names the row a cell belongs to.
	FactCellRow = "cellRow"
	// FactCellCol is a cell's column in its row.
	FactCellCol = "cellCol"
	// CellColName is a field row's name cell; CellColValue its value cell
	// and a relation line's title cell; CellColMeta a relation line's
	// summary cell.
	CellColName  = 0
	CellColValue = 1
	CellColMeta  = 2
	// KindField is the noun of field records (one per property of a noun),
	// which a name cell opens.
	KindField = "field"
	// labelColumn is the cells a Props row gives its label and the space
	// after it (the rows' "%-14s ").
	labelColumn = 15
)

// fieldCellRows splits every focusable field row of rows (facts.field set)
// at valueAt cells into a name cell and a value cell when on; other rows and
// every row when off stay as they are.
func fieldCellRows(rows []ui.ViewNode, kind string, valueAt int, on bool) []ui.ViewNode {
	if !on {
		return rows
	}
	for i, row := range rows {
		field, _ := row.Facts["field"].(string)
		if !row.Focusable || field == "" || row.Kind != ui.KindText {
			continue
		}
		rows[i] = fieldCells(row, kind, field, valueAt)
	}
	return rows
}

// fieldCells is one field row as its name cell (the margin and the label,
// opening the field's record) and its value cell (the row itself, with its
// ID, scope, facts and keys, holding the value).
func fieldCells(row ui.ViewNode, kind, field string, valueAt int) ui.ViewNode {
	line, _ := row.Props["text"].(string)
	spans, _ := row.Props["spans"].([]ui.ToneSpan)
	label, _ := row.Facts["label"].(string)
	// A label longer than its column pushes the value right (as one row
	// did): the name cell holds the whole label.
	valueAt = max(valueAt, valueAt-labelColumn+runeLen(label)+1)
	nameText, valueText := splitCellText(line, valueAt)
	sub, _ := row.Facts["subField"].(string)
	if sub == "" {
		sub = field
	}
	key, _ := row.Facts["key"].(string)
	ref := core.Ref{Kind: KindField, ID: kind + "." + field}
	name := ui.ViewNode{
		ID:        "show.name." + sub,
		Kind:      ui.KindText,
		Scope:     KindField,
		Ref:       &ref,
		Focusable: true,
		Title:     label,
		Box:       fixedWidth(valueAt),
		Props:     map[string]any{"text": nameText, "wrap": false, "spans": cutSpans(spans, 0, valueAt)},
		Facts: map[string]any{
			"kind": "token", "tokenType": "fieldName", "field": field, "label": label, "key": key,
			"copy": key, "crumb": label, "enterOpensShow": true, "hasRef": true,
			FactCellRow: row.ID, FactCellCol: CellColName,
		},
	}
	value := row
	value.Box.Flex = 1
	value.Props = cloneProps(row.Props)
	value.Props["text"] = valueText
	value.Props["spans"] = cutSpans(spans, valueAt, -1)
	value.Facts = cloneProps(row.Facts)
	value.Facts[FactCellRow], value.Facts[FactCellCol] = row.ID, CellColValue
	return ui.ViewNode{Kind: ui.KindHStack, Children: []ui.ViewNode{name, value}}
}

// entryCells is a one-column relation line as its title cell (the line up
// to metaAt, the row itself) and its summary cell (the record's summary
// columns, the same record and keys); a line with no summary stays whole.
func entryCells(row ui.ViewNode, metaAt int, on bool) ui.ViewNode {
	line, _ := row.Props["text"].(string)
	if !on || metaAt <= 0 || metaAt >= runeLen(line) {
		return row
	}
	spans, _ := row.Props["spans"].([]ui.ToneSpan)
	titleText, metaText := splitCellText(line, metaAt)
	title := row
	title.Box.Flex = 1
	title.Props = cloneProps(row.Props)
	title.Props["text"] = strings.TrimRight(titleText, " ")
	title.Props["spans"] = cutSpans(spans, 0, metaAt)
	title.Facts = cloneProps(row.Facts)
	title.Facts[FactCellRow], title.Facts[FactCellCol] = row.ID, CellColValue
	meta := row
	meta.ID = row.ID + ".meta"
	meta.Box = fixedWidth(runeLen(metaText) + 1)
	meta.Props = map[string]any{"text": metaText, "wrap": false, "spans": []ui.ToneSpan{{From: 0, Tone: "muted"}}}
	meta.Facts = cloneProps(row.Facts)
	meta.Facts[FactCellRow], meta.Facts[FactCellCol] = row.ID, CellColMeta
	pad := ui.ViewNode{Kind: ui.KindText, Box: fixedWidth(1), Props: map[string]any{"text": " "}}
	return ui.ViewNode{Kind: ui.KindHStack, Children: []ui.ViewNode{title, meta, pad}}
}

// splitCellText cuts a row's text at cell at: the first line's cells before
// it, and the rest of every line (continuation lines lose their indent).
func splitCellText(text string, at int) (left, right string) {
	lines := strings.Split(text, "\n")
	first := []rune(lines[0])
	at = min(at, len(first))
	left = string(first[:at])
	parts := []string{string(first[at:])}
	for _, l := range lines[1:] {
		r := []rune(l)
		parts = append(parts, string(r[min(at, len(r)):]))
	}
	return left, strings.Join(parts, "\n")
}

// cutSpans is spans moved into the cells [from, to) of a row (to < 0: to
// the end), counted from the cut.
func cutSpans(spans []ui.ToneSpan, from, to int) []ui.ToneSpan {
	var out []ui.ToneSpan
	for _, sp := range spans {
		end := sp.To
		if end == 0 {
			end = -1
		}
		if (to >= 0 && sp.From >= to) || (end >= 0 && end <= from) {
			continue
		}
		next := ui.ToneSpan{From: max(sp.From-from, 0), Tone: sp.Tone}
		switch {
		case end >= 0 && (to < 0 || end <= to):
			next.To = end - from
		case to >= 0:
			next.To = to - from
		}
		out = append(out, next)
	}
	return out
}

func fixedWidth(w int) layout.Constraints { return layout.Constraints{FixedW: w} }

func cloneProps(m map[string]any) map[string]any {
	out := make(map[string]any, len(m)+2)
	maps.Copy(out, m)
	return out
}
