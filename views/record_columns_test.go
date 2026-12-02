package views

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
)

// A noun with a columnsField shows its records' own columns after its
// default columns, each once, in the order the records list them.
func TestColumnsOfRecordsFollowColumnsField(t *testing.T) {
	schema := data.Schema{Kind: "db.row", DefaultColumns: []string{"rowKey"}, ColumnsField: "columns"}
	recs := []data.Record{
		{Fields: map[string]any{"columns": []any{"id", "title"}}},
		{Fields: map[string]any{"columns": []string{"id", "qty"}}},
	}
	var keys []string
	for _, c := range ColumnsOfRecords(schema, recs, StyleOptions{FlagsOnLeft: true}) {
		keys = append(keys, c.Key)
	}
	if got, want := strings.Join(keys, " "), "rowKey id title qty"; got != want {
		t.Fatalf("columns = %q, want %q", got, want)
	}
}
