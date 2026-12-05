package views

import (
	"testing"

	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
)

// HighlightMatches marks tree labels and table cells of the filtered surface
// alone, on a copy: the tree it was given (a memo's) keeps its nodes, and
// the marked nodes get new cache keys.
func TestHighlightMatchesCopiesAndMarksTheFilteredSurface(t *testing.T) {
	tree := ui.ViewNode{ID: "work.tree", Kind: ui.KindTree, CacheKey: 7, Props: map[string]any{"nodes": []ui.TreeNode{
		{Label: "Alpha", Children: []ui.TreeNode{{Label: "Token Rotator"}}},
		{Label: "Beta"},
	}}}
	other := ui.ViewNode{ID: "other.table", Kind: ui.KindTable, CacheKey: 9, Props: map[string]any{"rows": []any{[]any{"Token"}}}}
	memo := ui.ViewNode{ID: "page", Kind: ui.KindVStack, CacheKey: 3, Children: []ui.ViewNode{
		{ID: "panel", Kind: ui.KindPanel, Filter: &ui.FilterSpec{ID: "work.tree"}, Children: []ui.ViewNode{tree}},
		other,
	}}

	h, ok := NewMatchHighlight("work.tree", "token", traits.MatchSubstring, 0)
	if !ok {
		t.Fatal("no highlight for a plain query")
	}
	root := memo
	if !HighlightMatches(&root, h) {
		t.Fatal("nothing marked")
	}
	nodes := root.Find("work.tree").Props["nodes"].([]ui.TreeNode)
	got := nodes[0].Children[0].LabelSpans
	if len(got) != 1 || got[0] != (ui.ToneSpan{From: 0, To: 5, Tone: MatchTone}) {
		t.Errorf("Token Rotator spans = %+v", got)
	}
	if len(nodes[0].LabelSpans) != 0 || len(nodes[1].LabelSpans) != 0 {
		t.Errorf("labels that do not match are marked: %+v", nodes)
	}
	if root.CacheKey == memo.CacheKey || root.Find("work.tree").CacheKey == tree.CacheKey {
		t.Error("the marked nodes kept their cache keys")
	}
	if _, isSpec := root.Find("other.table").Props["rows"].([]any)[0].(ui.TableRowSpec); isSpec || root.Find("other.table").CacheKey != other.CacheKey {
		t.Error("a table outside the filtered surface is marked")
	}
	if kept := memo.Find("work.tree").Props["nodes"].([]ui.TreeNode); len(kept[0].Children[0].LabelSpans) != 0 || memo.Find("work.tree").CacheKey != tree.CacheKey {
		t.Error("the tree it was given changed")
	}

	if !MatchHighlightable(memo, "work.tree") || MatchHighlightable(memo, "panel") || MatchHighlightable(memo, "nowhere") {
		t.Error("MatchHighlightable: want the tree's surface alone")
	}
	if _, ok := NewMatchHighlight("work.tree", "(", traits.MatchRegex, 0); ok {
		t.Error("a query that does not compile marks")
	}
}

// A table row is marked only when every clause of the query matches it, in
// the cells that hold the text; rows past the window are left alone.
func TestHighlightMatchesTableRows(t *testing.T) {
	table := ui.ViewNode{ID: "t", Kind: ui.KindTable, Props: map[string]any{"offset": 0, "rows": []any{
		[]any{"Widgets", "12"},
		ui.TableRowSpec{Cells: []any{"Gadgets", "12"}, CellSpans: [][]ui.ToneSpan{{{From: 0, To: 1, Tone: "muted"}}}},
		[]any{"Widgets", "12"},
	}}}
	h, _ := NewMatchHighlight("t", "gadg 12", traits.MatchSubstring, 2)
	if !HighlightMatches(&table, h) {
		t.Fatal("nothing marked")
	}
	rows := table.Props["rows"].([]any)
	if _, isSpec := rows[0].(ui.TableRowSpec); isSpec {
		t.Errorf("a row that matches one clause of two is marked: %+v", rows[0])
	}
	spec, _ := rows[1].(ui.TableRowSpec)
	want := [][]ui.ToneSpan{
		{{From: 0, To: 1, Tone: "muted"}, {From: 0, To: 4, Tone: MatchTone}},
		{{From: 0, To: 2, Tone: MatchTone}},
	}
	if len(spec.CellSpans) != 2 || len(spec.CellSpans[0]) != 2 || spec.CellSpans[0][1] != want[0][1] || len(spec.CellSpans[1]) != 1 || spec.CellSpans[1][0] != want[1][0] {
		t.Errorf("Gadgets spans = %+v, want %+v", spec.CellSpans, want)
	}
}
