package views

import (
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

// The rich Index header has a badge for every active view control and a hint
// for each of their keys; the plain header is unchanged.
func TestIndexViewWithRichHeader(t *testing.T) {
	w := build(t)
	schema := w.schema(data.KindTask)
	tbl := TableFromRecordsColumns(schema, w.all(t, data.KindTask), []string{"title", "updatedAt"}, DefaultStyleOptions())
	if keys := []string{tbl.Columns[0].Key, tbl.Columns[1].Key}; !slices.Equal(keys, []string{"title", "updatedAt"}) || tbl.Columns[1].Title != FieldTitle(schema, "updatedAt") {
		t.Fatalf("TableFromRecordsColumns columns: %+v", tbl.Columns)
	}
	tbl.Query, tbl.FilterField = "a", "title"
	tbl.SortField, tbl.SortDir = "title", table.SortDesc
	tbl.GroupField = "workStatus"

	badge := func(n ui.ViewNode, text, tone string) bool {
		return slices.ContainsFunc(n.Badges, func(b ui.Badge) bool { return b.Text == text && b.Tone == tone })
	}
	rich := IndexViewWith(schema, tbl, "idx", IndexOptions{RichHeader: true, QuerySummary: "status is open", Preset: "mine",
		CustomColumns: true, TotalColumns: 12, Hierarchical: true})
	for _, want := range [][2]string{
		{"title /a (substring)", "accent"}, {"status is open", "accent"}, {"↓ " + FieldTitle(schema, "title"), "info"},
		{"by " + FieldTitle(schema, "workStatus"), "accent"}, {"cols 2/12", "info"}, {"preset mine", "success"},
	} {
		if !badge(rich, want[0], want[1]) {
			t.Errorf("rich header lacks badge %q (%s): %+v", want[0], want[1], rich.Badges)
		}
	}
	keys := map[string]string{}
	for _, a := range rich.Actions {
		keys[a.Key] = a.Command
	}
	for key, cmd := range map[string]string{"enter": CmdOpen, "n": CmdNew, "e": CmdEdit, "f": CmdIndexFilter, "g s": CmdIndexSort,
		"g b": CmdIndexGroup, "g ,": CmdIndexColumns, "g v": CmdIndexPresets, "g n": CmdIndexNouns, "g t": CmdIndexLayout} {
		if keys[key] != cmd {
			t.Errorf("rich header hint %q = %q, want %q", key, keys[key], cmd)
		}
	}
	tbl.SortDir = table.SortAsc
	if up := IndexViewWith(schema, tbl, "idx", IndexOptions{RichHeader: true}); !badge(up, "↑ "+FieldTitle(schema, "title"), "info") || keys["g t"] == "" {
		t.Errorf("ascending sort badge missing: %+v", up.Badges)
	}

	plain := IndexView(schema, tbl, "idx")
	if len(plain.Actions) != 6 || slices.ContainsFunc(plain.Badges, func(b ui.Badge) bool { return b.Tone == "info" }) {
		t.Errorf("plain header changed: actions %+v badges %+v", plain.Actions, plain.Badges)
	}
}
