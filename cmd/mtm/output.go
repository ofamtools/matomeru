package main

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"

	"ofam.dev/matomeru/data"
	"ofam.dev/oden"
)

// emit is the mtm CLI's one output path (oden.Print): readable text unless
// the command line asks for JSON (--json, --format json), and then exactly
// the bytes printJSON writes. The default comes from the oden App's Format
// ($ODEN_FORMAT), never from a command.
func emit(w io.Writer, p oden.Parsed, v any, view oden.View) error {
	view.JSON = printJSON
	return oden.Print(w, p, v, view)
}

// printJSON is the JSON every command prints: two-space indented, one value.
func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// recordProperties is every property of rec the way people read it: its id
// and noun first (people and agents copy them), then the noun's own fields
// and the universal properties in the schema's order (an unset one too),
// then any field no schema declares, by name. A field of its own whose name
// a universal property already has is keyed by its full property key.
func recordProperties(store *data.Store, rec data.Record) oden.Object {
	schema := schemaOf(store, rec.Kind)
	statuses, _ := store.WorkspaceStatusValues(rec.Ref())
	universal := data.UniversalValues(rec, statuses)
	merged := rec.MergedFields()
	out := oden.Object{}
	seen := map[string]bool{}
	add := func(key string, v any) {
		if seen[key] {
			key = data.PropertyKey(rec.Kind, key)
		}
		seen[key] = true
		out = append(out, oden.Field{Key: key, Value: v})
	}
	add(data.ColID, rec.ID)
	add(data.ColRecordKind, rec.Kind)
	delete(universal, data.ColID)
	delete(universal, data.ColRecordKind)
	for _, f := range schema.AllFields() {
		if v, ok := merged[f.Name]; ok {
			add(f.Name, v)
			delete(merged, f.Name)
		} else if v, ok := universal[f.Name]; ok {
			add(f.Name, v)
			delete(universal, f.Name)
		} else if !seen[f.Name] {
			add(f.Name, nil)
		}
	}
	for _, rest := range []map[string]any{merged, universal} {
		keys := make([]string, 0, len(rest))
		for k := range rest {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			add(k, rest[k])
		}
	}
	return out
}

// recordColumns are the columns a list of kind's records shows in text:
// the id, the schema's default columns and the two statuses every list
// filters on. --columns names others; --columns all shows every property.
func recordColumns(store *data.Store, kind string) []string {
	cols := []string{data.ColID}
	if kind == "" { // every noun's records: say which noun each is
		cols = append(cols, data.ColRecordKind)
	}
	defaults := schemaOf(store, kind).DefaultColumns
	if len(defaults) == 0 {
		defaults = []string{"title"}
	}
	for _, c := range append(slices.Clone(defaults), data.ColStarStatus, data.ColArchiveStatus) {
		if !slices.Contains(cols, c) {
			cols = append(cols, c)
		}
	}
	return cols
}

// recordsView is the text view of records: each as recordProperties, in
// recordColumns.
func recordsView(store *data.Store, kind string, recs []data.Record) oden.View {
	return oden.View{
		Columns: recordColumns(store, kind),
		Text: func() (any, error) {
			rows := make([]oden.Object, len(recs))
			for i, rec := range recs {
				rows[i] = recordProperties(store, rec)
			}
			labelRefProperties(store, recs, rows)
			return rows, nil
		},
	}
}

// recordView is the text view of one record: every property as a line.
func recordView(store *data.Store, rec data.Record) oden.View {
	return oden.View{Text: func() (any, error) {
		rows := []oden.Object{recordProperties(store, rec)}
		labelRefProperties(store, []data.Record{rec}, rows)
		return rows[0], nil
	}}
}

// wroteView is the text view of a write: one line naming what changed, the
// record's kind:id and its summary (title). The record's every property is
// one `get` (or --json) away.
func wroteView(store *data.Store, verb string, rec data.Record) oden.View {
	line := fmt.Sprintf("%s %s", verb, data.RefText(rec.Ref()))
	summary := schemaOf(store, rec.Kind).SummaryField
	if summary == "" {
		summary = "title"
	}
	if title := rec.Text(summary); title != "" {
		line += "  " + title
	}
	return oden.View{Line: line}
}

// changeView is the text view of a write that answers with its change set:
// one line naming what changed and the change set (`mtm change show N`
// shows every change in it).
func changeView(verb, subject string, cs *data.ChangeSet) oden.View {
	line := verb
	if subject != "" {
		line += " " + subject
	}
	if cs != nil {
		line += fmt.Sprintf("  change set %d", cs.Number)
		if cs.Summary != "" {
			line += ": " + cs.Summary
		}
	}
	return oden.View{Line: line}
}
