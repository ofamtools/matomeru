package ui

import (
	"ofam.dev/matomeru/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type outlineProjection struct {
	outline values.Outline
	records []values.Record
	input   values.ViewInput
	views   *ViewRegistry
	cursor  int
}

// nodes consumes one level of the collection's visible pre-order traversal.
func (p *outlineProjection) nodes(depth int) []ochazukeui.TreeNode {
	var nodes []ochazukeui.TreeNode
	for p.cursor < len(p.records) {
		rec := p.records[p.cursor]
		ref := rec.Ref()
		if p.outline.Depth(ref) != depth {
			break
		}
		node := p.views.treeNode(p.input, rec, p.cursor)
		p.cursor++
		if p.outline.Folded(ref) {
			expanded := false
			node.Expanded = &expanded
			// A collapsed branch has a marker without projecting its hidden rows.
			node.Children = []ochazukeui.TreeNode{{}}
		} else {
			node.Children = p.nodes(depth + 1)
		}
		nodes = append(nodes, node)
	}
	return nodes
}
