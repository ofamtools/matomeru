package views

import "ofam.dev/ochazuke/widgets/tree"

// AlignGutterColumns gives every row of a tree the same cols gutter cells, so
// titles line up whatever a row is. A row that already has its cells is left
// alone. Any other row gets blank cells, with its single gutter glyph (a
// thread or Extras rail) moved into the last column, next to the row.
func AlignGutterColumns(nodes []tree.Node, cols int) {
	if cols <= 0 {
		return
	}
	for i := range nodes {
		nd := &nodes[i]
		AlignGutterColumns(nd.Children, cols)
		if len(nd.Gutters) >= cols {
			continue
		}
		cells := make([]tree.GutterCell, cols)
		for c := range cells {
			cells[c].Glyph = " "
		}
		copy(cells, nd.Gutters)
		if nd.Gutter != "" && len(nd.Gutters) == 0 {
			cells[cols-1] = tree.GutterCell{Glyph: nd.Gutter, Tone: nd.GutterTone}
			nd.Gutter, nd.GutterTone = "", ""
		}
		nd.Gutters = cells
	}
}
