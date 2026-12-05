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
	var b strings.Builder
	b.WriteString(recordMapTreeLabel(root) + "\n")
	shown := map[core.Ref]bool{m.Root: true}
	type child struct {
		edge  data.RecordMapEdge
		other data.RecordMapNode
		out   bool
	}
	var walk func(at data.RecordMapNode, via *data.RecordMapEdge, prefix string)
	walk = func(at data.RecordMapNode, via *data.RecordMapEdge, prefix string) {
		var kids []child
		for _, e := range m.Edges {
			if via != nil && e == *via {
				continue
			}
			var c child
			switch at.Ref {
			case e.From:
				c = child{edge: e, out: true}
				c.other, _ = m.Node(e.To)
			case e.To:
				c = child{edge: e}
				c.other, _ = m.Node(e.From)
			default:
				continue
			}
			kids = append(kids, c)
		}
		slices.SortStableFunc(kids, func(a, b child) int {
			return cmp.Or(cmp.Compare(order[a.other.Ref], order[b.other.Ref]), cmp.Compare(a.edge.Kind, b.edge.Kind))
		})
		// A record is walked under the first parent one hop above it; every
		// other mention is a back reference.
		expand := make([]bool, len(kids))
		for i, c := range kids {
			if !shown[c.other.Ref] && c.other.Depth == at.Depth+1 {
				shown[c.other.Ref] = true
				expand[i] = true
			}
		}
		for i, c := range kids {
			branch, next := "├─ ", "│  "
			if i == len(kids)-1 {
				branch, next = "└─ ", "   "
			}
			arrow := "←"
			if c.out {
				arrow = "→"
			}
			line := prefix + branch + c.edge.Kind + " " + arrow + " " + recordMapTreeLabel(c.other)
			if !expand[i] {
				line = prefix + branch + c.edge.Kind + " " + arrow + " " + data.RefText(c.other.Ref) + " " + RecordMapBackRef
			}
			b.WriteString(line + "\n")
			if expand[i] {
				walk(c.other, &c.edge, prefix+next)
			}
		}
	}
	walk(root, nil, "")
	if m.Truncated {
		fmt.Fprintf(&b, "… truncated at %d records\n", len(m.Nodes))
	}
	return b.String()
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
