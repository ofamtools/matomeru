package refiner

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"ofam.dev/matomeru/subsystems/values"
)

// SelectedNode is one record with its immediate parent, including a parent
// outside the selection.
type SelectedNode struct {
	record      values.Record
	parent      values.Ref
	parentField string
}

// Record returns the complete selected record.
func (n SelectedNode) Record() values.Record { return n.record }

// Parent returns the original parent reference, if present.
func (n SelectedNode) Parent() values.Ref { return n.parent }

// ParentField returns the ordinary property holding the original parent.
func (n SelectedNode) ParentField() string { return n.parentField }

// Selection is an ordered, deduplicated forest.
type Selection struct {
	nodes  []SelectedNode
	reader values.GraphReader
}

// Nodes returns the selected nodes in tree order.
func (s Selection) Nodes() []SelectedNode { return slices.Clone(s.nodes) }

// Records returns the forest as an ordered record set.
func (s Selection) Records() values.RecordSet {
	records := make([]values.Record, len(s.nodes))
	for i, node := range s.nodes {
		records[i] = node.Record()
	}
	return values.NewRecordSet(records, s.reader)
}

type treeWalk struct {
	reader     values.GraphReader
	nodes      map[values.Ref]SelectedNode
	children   map[values.Ref][]values.Ref
	visited    map[values.Ref]bool
	childKinds map[string][]string
}

func (e *engine) collect(roots []values.Ref, currentOnly bool) (Selection, error) {
	walk := treeWalk{
		reader: e.reader, nodes: map[values.Ref]SelectedNode{},
		children: map[values.Ref][]values.Ref{}, visited: map[values.Ref]bool{},
		childKinds: childKinds(e.reader),
	}
	for _, root := range uniqueRefs(roots) {
		rec, err := e.reader.Load(root)
		if err != nil {
			return Selection{}, fmt.Errorf("refiner: load selection root %s: %w", root, err)
		}
		if err := walk.visit(rec, currentOnly && currentRecord(rec)); err != nil {
			return Selection{}, err
		}
	}
	return walk.selection(roots), nil
}

// childKinds inverts the reader's declared hierarchy if it exposes one.
// Those kinds can have a parent property even when no edge was written.
func childKinds(reader values.GraphReader) map[string][]string {
	graph, ok := reader.(interface {
		Hierarchy() map[string]values.HierarchySpec
	})
	if !ok {
		return nil
	}
	hierarchy := graph.Hierarchy()
	children := map[string][]string{}
	for _, kind := range slices.Sorted(maps.Keys(hierarchy)) {
		parent := hierarchy[kind].Parent
		if parent != "" && parent != kind {
			children[parent] = append(children[parent], kind)
		}
	}
	return children
}

func (w *treeWalk) visit(rec values.Record, currentOnly bool) error {
	ref := rec.Ref()
	if w.visited[ref] {
		return nil
	}
	w.visited[ref] = true
	node, err := w.node(rec)
	if err != nil {
		return err
	}
	w.nodes[ref] = node
	children, err := w.directChildren(rec)
	if err != nil {
		return err
	}
	for _, child := range children {
		if currentOnly && !currentRecord(child) {
			continue
		}
		w.children[ref] = append(w.children[ref], child.Ref())
		if err := w.visit(child, currentOnly); err != nil {
			return err
		}
	}
	return nil
}

func (w *treeWalk) node(rec values.Record) (SelectedNode, error) {
	if node, ok := w.nodes[rec.Ref()]; ok {
		return node, nil
	}
	parent, field := propertyParent(rec)
	if parent.IsZero() {
		var err error
		parent, err = w.edgeParent(rec.Ref())
		if err != nil {
			return SelectedNode{}, err
		}
	}
	node := SelectedNode{record: rec, parent: parent, parentField: field}
	w.nodes[rec.Ref()] = node
	return node, nil
}

// propertyParent reads the generic parent property, then the noun's
// configured immediate parent property when it is named after its kind.
func propertyParent(rec values.Record) (values.Ref, string) {
	if parent := refField(rec, values.EdgeParent); !parent.IsZero() {
		return parent, values.EdgeParent
	}
	field := rec.Schema().Parent
	if parent := refField(rec, field); field != "" && !parent.IsZero() {
		return parent, field
	}
	return values.Ref{}, values.EdgeParent
}

// edgeParent intersects parent hops with outgoing lineage. The parent hop
// also contains incoming edges, so a neighbor alone gives no direction.
func (w *treeWalk) edgeParent(ref values.Ref) (values.Ref, error) {
	directed, ok := w.reader.(values.LineageReader)
	if !ok {
		return values.Ref{}, nil
	}
	neighbors, err := w.reader.Related(ref, values.EdgeParent)
	if err != nil {
		return values.Ref{}, err
	}
	if len(neighbors) == 0 {
		return values.Ref{}, nil
	}
	outgoing, err := directed.Outgoing(ref)
	if err != nil {
		return values.Ref{}, err
	}
	for _, link := range outgoing {
		if link.Depth() == 0 && slices.ContainsFunc(neighbors, func(rec values.Record) bool { return rec.Ref() == link.Ref() }) {
			return link.Ref(), nil
		}
	}
	return values.Ref{}, nil
}

// directChildren combines explicit parent edges with property references
// from same-kind records and declared child kinds.
func (w *treeWalk) directChildren(rec values.Record) ([]values.Record, error) {
	ref := rec.Ref()
	seen := map[values.Ref]bool{}
	var children []values.Record
	for _, hop := range append([]string{values.EdgeParent, rec.Kind()}, w.childKinds[rec.Kind()]...) {
		neighbors, err := w.reader.Related(ref, hop)
		if err != nil {
			return nil, fmt.Errorf("refiner: find children of %s: %w", ref, err)
		}
		for _, neighbor := range neighbors {
			if seen[neighbor.Ref()] {
				continue
			}
			seen[neighbor.Ref()] = true
			node, err := w.node(neighbor)
			if err != nil {
				return nil, err
			}
			if node.Parent() == ref {
				children = append(children, neighbor)
			}
		}
	}
	slices.SortStableFunc(children, compareSiblings)
	return children, nil
}

func compareSiblings(a, b values.Record) int {
	orderA, errA := strconv.ParseFloat(a.Field("order").DisplayText(), 64)
	orderB, errB := strconv.ParseFloat(b.Field("order").DisplayText(), 64)
	if errA == nil && errB == nil && orderA != orderB {
		return cmp.Compare(orderA, orderB)
	}
	if errA == nil && errB != nil {
		return -1
	}
	if errA != nil && errB == nil {
		return 1
	}
	return cmp.Compare(a.Field("createdAt").DisplayText(), b.Field("createdAt").DisplayText())
}

func (w *treeWalk) selection(roots []values.Ref) Selection {
	selection := Selection{reader: w.reader}
	remaining := maps.Clone(w.visited)
	var appendTree func(values.Ref)
	appendTree = func(ref values.Ref) {
		if !remaining[ref] {
			return
		}
		delete(remaining, ref)
		selection.nodes = append(selection.nodes, w.nodes[ref])
		for _, child := range w.children[ref] {
			appendTree(child)
		}
	}
	for _, root := range roots {
		if !w.visited[w.nodes[root].Parent()] {
			appendTree(root)
		}
	}
	// A cycle has no root. Preserve its stored parent links and visit it once.
	for _, root := range roots {
		appendTree(root)
	}
	return selection
}

func uniqueRefs(refs []values.Ref) []values.Ref {
	seen := map[values.Ref]bool{}
	result := make([]values.Ref, 0, len(refs))
	for _, ref := range refs {
		if !seen[ref] {
			result = append(result, ref)
			seen[ref] = true
		}
	}
	return result
}
