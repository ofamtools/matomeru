package data

// TreeRecords lists every record of a tree, parents before children, in
// drawing order.
func TreeRecords(nodes []TreeNode) []Record {
	var out []Record
	var walk func([]TreeNode)
	walk = func(ns []TreeNode) {
		for _, nd := range ns {
			out = append(out, nd.Record)
			walk(nd.Children)
		}
	}
	walk(nodes)
	return out
}
