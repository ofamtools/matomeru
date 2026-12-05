package views

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// RecordMapBackRef marks a record the tree has already shown: it is not
// walked again, so a cycle ends there.
const RecordMapBackRef = "↩"

// mermaidEscapes are the characters a Mermaid label must not hold as they
// are: they would end the label or the edge text. Each becomes its entity.
var mermaidEscapes = strings.NewReplacer(
	`"`, "#quot;", "<", "#lt;", ">", "#gt;", "[", "#91;", "]", "#93;",
	"{", "#123;", "}", "#125;", "|", "#124;",
	"\r\n", " ", "\n", " ", "\r", " ", "\t", " ",
)

// markdownEscapes keep a title's text from reading as Markdown markup.
var markdownEscapes = strings.NewReplacer(
	`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`, "|", `\|`,
	"\r\n", " ", "\n", " ", "\r", " ",
)

// recordMapLabel is a node's one-line label: kind, title and status.
func recordMapLabel(n data.RecordMapNode) string {
	label := n.Ref.Kind + ": " + n.Title
	if n.Status != "" {
		label += " (" + n.Status + ")"
	}
	return label
}

// recordMapIDs gives each node a Mermaid-safe ID, n0, n1, ... in map order.
func recordMapIDs(m data.RecordMap) map[core.Ref]string {
	ids := make(map[core.Ref]string, len(m.Nodes))
	for i, n := range m.Nodes {
		ids[n.Ref] = fmt.Sprintf("n%d", i)
	}
	return ids
}

// RecordMapMermaid is m as a Mermaid flowchart, left to right: one node per
// record, one labelled arrow per relation, from its From to its To.
func RecordMapMermaid(m data.RecordMap) string {
	ids := recordMapIDs(m)
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	for _, n := range m.Nodes {
		fmt.Fprintf(&b, "  %s[\"%s\"]\n", ids[n.Ref], mermaidEscapes.Replace(recordMapLabel(n)))
	}
	for _, e := range m.Edges {
		from, okFrom := ids[e.From]
		to, okTo := ids[e.To]
		if !okFrom || !okTo {
			continue
		}
		fmt.Fprintf(&b, "  %s -->|%s| %s\n", from, mermaidEscapes.Replace(e.Kind), to)
	}
	return b.String()
}

// RecordMapMarkdown is m as a Markdown document: a heading naming the root,
// the Mermaid diagram, then one section per hop listing each record with
// the relations that reach it from the hop before.
func RecordMapMarkdown(m data.RecordMap) string {
	root, _ := m.Node(m.Root)
	var b strings.Builder
	fmt.Fprintf(&b, "# Map: %s — %s\n\n", data.RefText(m.Root), markdownEscapes.Replace(cmp.Or(root.Title, m.Root.ID)))
	fmt.Fprintf(&b, "%d records · %d relations · depth %d · direction %s\n\n", len(m.Nodes), len(m.Edges), m.Depth, m.Direction)
	b.WriteString("```mermaid\n")
	b.WriteString(RecordMapMermaid(m))
	b.WriteString("```\n")
	for hop := 1; hop <= m.Depth; hop++ {
		var lines []string
		for _, n := range m.Nodes {
			if n.Depth != hop {
				continue
			}
			line := fmt.Sprintf("- `%s` **%s**", data.RefText(n.Ref), markdownEscapes.Replace(n.Title))
			if n.Status != "" {
				line += " `" + n.Status + "`"
			}
			if n.Archived {
				line += " _archived_"
			}
			if via := recordMapVia(m, n); len(via) > 0 {
				line += " — " + strings.Join(via, ", ")
			}
			lines = append(lines, line)
		}
		if len(lines) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n## Hop %d\n\n%s\n", hop, strings.Join(lines, "\n"))
	}
	if m.Truncated {
		fmt.Fprintf(&b, "\n> Truncated at %d records: raise maxNodes or lower depth to see the rest.\n", len(m.Nodes))
	}
	return b.String()
}

// recordMapVia is the relations that join n to the hop before it, read from
// that record: `kind:id --rel-->` when it points at n, `kind:id <--rel--`
// when n points at it.
func recordMapVia(m data.RecordMap, n data.RecordMapNode) []string {
	var out []string
	for _, e := range m.Edges {
		var other core.Ref
		arrow := ""
		switch n.Ref {
		case e.To:
			other, arrow = e.From, "--"+e.Kind+"-->"
		case e.From:
			other, arrow = e.To, "<--"+e.Kind+"--"
		default:
			continue
		}
		if o, ok := m.Node(other); ok && o.Depth == n.Depth-1 {
			out = append(out, fmt.Sprintf("`%s %s`", data.RefText(other), arrow))
		}
	}
	return out
}

type recordMapTreeChild struct {
	edge  data.RecordMapEdge
	other data.RecordMapNode
	out   bool
}

type recordMapTreeWriter struct {
	m     data.RecordMap
	order map[core.Ref]int
	shown map[core.Ref]bool
	b     strings.Builder
}

// RecordMapTree is m as an indented text tree from its root. Each line
// names the relation (→ when the parent points at the record, ← when the
// record points at the parent), the record's kind:id, title and status. A
// record already shown is marked ↩ and not walked again.
func RecordMapTree(m data.RecordMap) string {
	order := make(map[core.Ref]int, len(m.Nodes))
	for i, n := range m.Nodes {
		order[n.Ref] = i
	}
	root, _ := m.Node(m.Root)
	w := recordMapTreeWriter{m: m, order: order, shown: map[core.Ref]bool{m.Root: true}}
	w.b.WriteString(recordMapTreeLabel(root) + "\n")
	w.walk(root, nil, "")
	if m.Truncated {
		fmt.Fprintf(&w.b, "… truncated at %d records\n", len(m.Nodes))
	}
	return w.b.String()
}

func (w *recordMapTreeWriter) children(at data.RecordMapNode, via *data.RecordMapEdge) []recordMapTreeChild {
	var kids []recordMapTreeChild
	for _, e := range w.m.Edges {
		if via != nil && e == *via {
			continue
		}
		if c, ok := w.edgeChild(at.Ref, e); ok {
			kids = append(kids, c)
		}
	}
	slices.SortStableFunc(kids, func(a, b recordMapTreeChild) int {
		return cmp.Or(cmp.Compare(w.order[a.other.Ref], w.order[b.other.Ref]), cmp.Compare(a.edge.Kind, b.edge.Kind))
	})
	return kids
}

func (w *recordMapTreeWriter) edgeChild(at core.Ref, e data.RecordMapEdge) (recordMapTreeChild, bool) {
	switch at {
	case e.From:
		other, _ := w.m.Node(e.To)
		return recordMapTreeChild{edge: e, other: other, out: true}, true
	case e.To:
		other, _ := w.m.Node(e.From)
		return recordMapTreeChild{edge: e, other: other}, true
	default:
		return recordMapTreeChild{}, false
	}
}

func (w *recordMapTreeWriter) walk(at data.RecordMapNode, via *data.RecordMapEdge, prefix string) {
	kids := w.children(at, via)
	expand := make([]bool, len(kids))
	for i, c := range kids {
		if !w.shown[c.other.Ref] && c.other.Depth == at.Depth+1 {
			w.shown[c.other.Ref] = true
			expand[i] = true
		}
	}
	for i, c := range kids {
		branch, next := "├─ ", "│  "
		if i == len(kids)-1 {
			branch, next = "└─ ", "   "
		}
		w.b.WriteString(prefix + branch + recordMapTreeEdgeLine(c, expand[i]) + "\n")
		if expand[i] {
			w.walk(c.other, &c.edge, prefix+next)
		}
	}
}

func recordMapTreeEdgeLine(c recordMapTreeChild, expanded bool) string {
	arrow := "←"
	if c.out {
		arrow = "→"
	}
	if expanded {
		return c.edge.Kind + " " + arrow + " " + recordMapTreeLabel(c.other)
	}
	return c.edge.Kind + " " + arrow + " " + data.RefText(c.other.Ref) + " " + RecordMapBackRef
}

// recordMapTreeLabel is a node on one tree line: kind:id, title, [status].
func recordMapTreeLabel(n data.RecordMapNode) string {
	line := data.RefText(n.Ref) + "  " + strings.Join(strings.Fields(n.Title), " ")
	if n.Status != "" {
		line += "  [" + n.Status + "]"
	}
	if n.Archived {
		line += "  (archived)"
	}
	return line
}
