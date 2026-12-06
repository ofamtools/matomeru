package app

import (
	"fmt"
	"testing"

	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// flatListKind is a view kind whose items are a flat list (no nested
// children), as the kind table names it.
func flatListKind(t *testing.T) (string, ui.KindSpec) {
	t.Helper()
	spec, ok := ui.KindTraits[ui.KindTable]
	if !ok || spec.Items == "" || spec.Children != "" {
		t.Fatalf("the table kind is not a flat list in the kind table: %+v", spec)
	}
	return ui.KindTable, spec
}

// node.exportItemLimit: a flat list longer than the limit exports only the
// items drawn on screen, each under its index in the full list, with the
// full count on the node; 0, or a list within the limit, exports it whole.
func TestViewExportItemLimitSetting(t *testing.T) {
	a, _ := viewApp(t)
	kind, spec := flatListKind(t)
	const total = 1000
	rows := make([]any, total)
	for i := range rows {
		rows[i] = map[string]any{"id": fmt.Sprintf("row-%d", i)}
	}
	n := ui.ViewNode{ID: "big", Kind: kind, Props: map[string]any{spec.Items: rows}}
	d := drawnNode{n: &n, id: "big"}
	solved := layout.Solved{Items: map[string]layout.ItemSet{"big": {Items: []layout.Item{{Index: 701}, {Index: 700}}}}}

	for _, limit := range []int{0, total} {
		if _, win := windowItems(d, solved, limit); win != nil {
			t.Fatalf("limit %d cut a list of %d items", limit, total)
		}
	}
	cut, win := windowItems(d, solved, 500)
	if win == nil || win.total != total || len(win.indexes) != 2 {
		t.Fatalf("window = %+v, want the 2 drawn items of %d", win, total)
	}
	if len(rows) != total || len(n.Props[spec.Items].([]any)) != total {
		t.Fatal("cutting the export changed the drawn node")
	}
	def, items := a.nodeDefinition(cut, solved, nil, win)
	if def.Fields[fieldNodeItemCount] != total {
		t.Fatalf("itemCount = %v, want %d", def.Fields[fieldNodeItemCount], total)
	}
	if len(items) != 2 || items[0].ID != "big#700" || items[1].ID != "big#701" || items[0].Fields["id"] != "row-700" {
		t.Fatalf("exported items = %+v, want big#700 and big#701", items)
	}
	props, _ := def.Fields["props"].(map[string]any)
	if got, _ := props[spec.Items].([]any); len(got) != 2 {
		t.Fatalf("the node's own %s property holds %d rows, want the 2 drawn", spec.Items, len(got))
	}
}
