package views

import (
	"hash/fnv"
	"maps"
	"slices"
	"strings"

	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
)

// MatchTone is the theme token that marks text a filter matches.
const MatchTone = "match"

// MatchHighlight is a filter that is typed but not yet applied: the surface
// it would narrow (FilterID), the compiled query and a stamp that changes
// with the query. Rows is how many rows of a table, from its offset, can be
// on screen (0 marks every row).
type MatchHighlight struct {
	FilterID string
	Matcher  traits.MultiMatcher
	Stamp    uint64
	Rows     int
}

// NewMatchHighlight compiles query for the surface that filters under
// filterID. It reports false when there is nothing to mark: an empty query
// or one that does not compile.
func NewMatchHighlight(filterID, query string, mode traits.MatchMode, rows int) (MatchHighlight, bool) {
	if filterID == "" || strings.TrimSpace(query) == "" {
		return MatchHighlight{}, false
	}
	mm, errMsg := traits.CompileMultiTerm(query, mode, traits.FilterConfig{})
	if errMsg != "" {
		return MatchHighlight{}, false
	}
	h := fnv.New64a()
	h.Write([]byte(filterID))
	h.Write([]byte{0})
	h.Write([]byte(query))
	h.Write([]byte{0})
	h.Write([]byte(mode))
	return MatchHighlight{FilterID: filterID, Matcher: mm, Stamp: h.Sum64() | 1, Rows: rows}, true
}

// HighlightMatches marks, in the list that filters under h.FilterID (the
// table or tree of that ID), the text h matches, in MatchTone. It hides no
// row and moves no cursor. Nodes are copied on the way, so a tree shared
// with a memo stays as it was, and every changed node with a CacheKey gets a
// new one. It reports whether anything was marked.
func HighlightMatches(root *ui.ViewNode, h MatchHighlight) bool {
	if root == nil || h.FilterID == "" {
		return false
	}
	return h.walk(root)
}

// MatchHighlightable reports whether the surface that filters under
// filterID is a list HighlightMatches can mark (a table or a tree), so its
// filter can be typed as a preview. Any other surface (a form, a picker, a
// page of text) has nothing to show for a typed filter but the narrowed
// rows.
func MatchHighlightable(root ui.ViewNode, filterID string) bool {
	if filterID == "" {
		return false
	}
	n := root.Find(filterID)
	return n != nil && matchMarkers[n.Kind] != nil
}

func (h MatchHighlight) walk(n *ui.ViewNode) bool {
	changed := false
	if mark := matchMarkers[n.Kind]; n.ID == h.FilterID && mark != nil {
		changed = mark(h, n)
	}
	var kids []ui.ViewNode
	for i := range n.Children {
		ch := n.Children[i]
		if !h.walk(&ch) {
			continue
		}
		if kids == nil {
			kids = slices.Clone(n.Children)
		}
		kids[i] = ch
	}
	if kids != nil {
		n.Children, changed = kids, true
	}
	if changed && n.CacheKey != 0 {
		n.CacheKey = (n.CacheKey*1099511628211 ^ h.Stamp) | 1
	}
	return changed
}

// matchMarkers are the node kinds HighlightMatches marks, each with how.
var matchMarkers = map[string]func(MatchHighlight, *ui.ViewNode) bool{
	ui.KindTable: MatchHighlight.table,
	ui.KindTree:  MatchHighlight.tree,
}

func matchSpans(rs []traits.RuneRange) []ui.ToneSpan {
	out := make([]ui.ToneSpan, 0, len(rs))
	for _, r := range rs {
		out = append(out, ui.ToneSpan{From: r.Start, To: r.End, Tone: MatchTone})
	}
	return out
}

func (h MatchHighlight) tree(n *ui.ViewNode) bool {
	nodes, _ := n.Props["nodes"].([]ui.TreeNode)
	marked, changed := h.treeNodes(nodes)
	if !changed {
		return false
	}
	props := maps.Clone(n.Props)
	props["nodes"] = marked
	n.Props = props
	return true
}

func (h MatchHighlight) treeNodes(nodes []ui.TreeNode) ([]ui.TreeNode, bool) {
	var out []ui.TreeNode
	for i := range nodes {
		nd := nodes[i]
		hit := false
		// A label drawn from runs has no plain text to mark.
		if len(nd.LabelRuns) == 0 {
			if rs := h.Matcher.MatchRanges(nd.Label); len(rs) > 0 {
				nd.LabelSpans = append(slices.Clone(nd.LabelSpans), matchSpans(rs)...)
				hit = true
			}
		}
		if kids, ok := h.treeNodes(nd.Children); ok {
			nd.Children, hit = kids, true
		}
		if !hit {
			continue
		}
		if out == nil {
			out = slices.Clone(nodes)
		}
		out[i] = nd
	}
	return out, out != nil
}

func (h MatchHighlight) table(n *ui.ViewNode) bool {
	rows, _ := n.Props["rows"].([]any)
	from, _ := n.Props["offset"].(int)
	from = min(max(from, 0), len(rows))
	to := len(rows)
	if h.Rows > 0 {
		to = min(to, from+h.Rows)
	}
	var out []any
	for i := from; i < to; i++ {
		row, ok := h.tableRow(rows[i])
		if !ok {
			continue
		}
		if out == nil {
			out = slices.Clone(rows)
		}
		out[i] = row
	}
	if out == nil {
		return false
	}
	props := maps.Clone(n.Props)
	props["rows"] = out
	n.Props = props
	return true
}

// tableRowSpec reads a table row in either form it is drawn from.
func tableRowSpec(row any) (ui.TableRowSpec, bool) {
	switch x := row.(type) {
	case ui.TableRowSpec:
		return x, true
	case *ui.TableRowSpec:
		if x != nil {
			return *x, true
		}
	case []any:
		return ui.TableRowSpec{Cells: x}, true
	}
	return ui.TableRowSpec{}, false
}

// tableRow marks the string cells of one row. The cells are matched as one
// text (a line per cell), so a row is marked only when every clause of the
// query matches it, the way the filter keeps it.
func (h MatchHighlight) tableRow(row any) (any, bool) {
	spec, ok := tableRowSpec(row)
	if !ok {
		return nil, false
	}
	var b strings.Builder
	starts := make([]int, len(spec.Cells))
	lens := make([]int, len(spec.Cells))
	pos := 0
	for i, c := range spec.Cells {
		s, _ := c.(string)
		starts[i], lens[i] = pos, len([]rune(s))
		b.WriteString(s)
		b.WriteByte('\n')
		pos += lens[i] + 1
	}
	rs := h.Matcher.MatchRanges(b.String())
	spans := make([][]ui.ToneSpan, len(spec.Cells))
	hit := false
	for i := range spans {
		if i < len(spec.CellSpans) {
			spans[i] = slices.Clone(spec.CellSpans[i])
		}
		for _, r := range rs {
			if from, to := max(r.Start-starts[i], 0), min(r.End-starts[i], lens[i]); from < to {
				spans[i] = append(spans[i], ui.ToneSpan{From: from, To: to, Tone: MatchTone})
				hit = true
			}
		}
	}
	if !hit {
		return nil, false
	}
	spec.CellSpans = spans
	return spec, true
}
