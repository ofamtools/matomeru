package values

import (
	"cmp"
	"maps"
	"slices"
)

// Outline is an immutable projection of a collection's configured hierarchy.
// Record changes replace the snapshot without resetting its fold or focus state.
type Outline struct {
	parentField string
	orderField  string
	source      RecordSet
	items       map[Ref]Record
	parents     map[Ref]Ref
	treeParent  map[Ref]Ref
	siblings    map[Ref][]Ref
	children    map[Ref][]Ref
	depths      map[Ref]int
	focus       Ref
	unfoldFocus bool
	foldAll     bool
	folds       map[Ref]bool
}

// NewOutline arranges set using the named parent and order properties.
func NewOutline(set RecordSet, parentField, orderField string) Outline {
	return (Outline{parentField: parentField, orderField: orderField}).WithRecords(set)
}

// WithRecords replaces the backing collection, retaining fold choices by ref.
func (o Outline) WithRecords(set RecordSet) Outline {
	o.source = set
	o.items = make(map[Ref]Record, set.Len())
	o.parents = make(map[Ref]Ref, set.Len())
	o.siblings = make(map[Ref][]Ref)
	refs := make([]Ref, 0, set.Len())
	for _, rec := range set.Items() {
		ref := rec.Ref()
		if _, seen := o.items[ref]; ref.IsZero() || seen {
			continue
		}
		o.items[ref] = rec
		refs = append(refs, ref)
		if o.parentField != "" {
			o.parents[ref], _ = rec.Field(o.parentField).AsRef()
		}
		parent := o.parents[ref]
		o.siblings[parent] = append(o.siblings[parent], ref)
	}
	o.buildTree(refs)
	if _, present := o.items[o.focus]; !present {
		o.focus, o.unfoldFocus = Ref{}, false
	}
	return o
}

// buildTree gives missing parents and each cycle a visible root while
// preserving the actual parent properties for hierarchy edits.
func (o *Outline) buildTree(refs []Ref) {
	o.treeParent = o.treeParents(refs)
	o.children = make(map[Ref][]Ref)
	for _, ref := range refs {
		parent := o.treeParent[ref]
		o.children[parent] = append(o.children[parent], ref)
	}
	o.sortSiblings(o.children)
	o.sortSiblings(o.siblings)
	o.depths = make(map[Ref]int, len(refs))
	o.walk(o.children[Ref{}], false, func(ref Ref, depth int) {
		o.depths[ref] = depth
	})
}

func (o Outline) treeParents(refs []Ref) map[Ref]Ref {
	parents := maps.Clone(o.parents)
	seen := make(map[Ref]Ref, len(refs))
	for _, start := range refs {
		for ref := start; !ref.IsZero(); ref = parents[ref] {
			if _, present := o.items[ref]; !present {
				break
			}
			if first, visited := seen[ref]; visited {
				if first == start {
					delete(parents, ref)
				}
				break
			}
			seen[ref] = start
			if parent := parents[ref]; !parent.IsZero() {
				if _, present := o.items[parent]; !present {
					delete(parents, ref)
				}
			}
		}
	}
	return parents
}

func (o Outline) sortSiblings(groups map[Ref][]Ref) {
	if o.orderField == "" {
		return
	}
	for _, group := range groups {
		slices.SortStableFunc(group, o.compareOrder)
	}
}

func (o Outline) compareOrder(a, b Ref) int {
	left, leftOK := outlineOrder(o.items[a].Field(o.orderField).Value)
	right, rightOK := outlineOrder(o.items[b].Field(o.orderField).Value)
	switch {
	case leftOK && rightOK:
		return cmp.Compare(left, right)
	case leftOK:
		return -1
	case rightOK:
		return 1
	default:
		return 0
	}
}

func outlineOrder(value any) (float64, bool) {
	switch number := value.(type) {
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case float64:
		return number, true
	default:
		return 0, false
	}
}

// Visible returns the records in visible depth-first order.
func (o Outline) Visible() RecordSet {
	var items []Record
	roots := o.children[Ref{}]
	if !o.focus.IsZero() {
		roots = []Ref{o.focus}
	}
	o.walk(roots, true, func(ref Ref, _ int) {
		items = append(items, o.items[ref])
	})
	return o.source.furtherProjection(items)
}

func (o Outline) walk(roots []Ref, respectFolds bool, visit func(Ref, int)) {
	var visitChildren func([]Ref, int)
	visitChildren = func(children []Ref, depth int) {
		for _, ref := range children {
			visit(ref, depth)
			if !respectFolds || !o.Folded(ref) {
				visitChildren(o.children[ref], depth+1)
			}
		}
	}
	visitChildren(roots, 0)
}

// Depth returns ref's depth relative to the current focus.
func (o Outline) Depth(ref Ref) int {
	return max(0, o.depths[ref]-o.depths[o.focus])
}

// Parent returns the projected parent of ref, or zero at a root.
func (o Outline) Parent(ref Ref) Ref {
	if ref == o.focus {
		return Ref{}
	}
	return o.treeParent[ref]
}

// HasChildren reports whether the outline has child records of ref.
func (o Outline) HasChildren(ref Ref) bool { return len(o.children[ref]) > 0 }

// Folded reports whether ref's children are collapsed.
func (o Outline) Folded(ref Ref) bool {
	if !o.HasChildren(ref) || (ref == o.focus && o.unfoldFocus) {
		return false
	}
	if folded, overridden := o.folds[ref]; overridden {
		return folded
	}
	return o.foldAll
}

// Fold returns the outline after applying a fold action.
func (o Outline) Fold(ref Ref, action string) Outline {
	switch action {
	case "openAll", "closeAll":
		o.foldAll, o.folds, o.unfoldFocus = action == "closeAll", nil, false
	case "toggle", "open", "close":
		if !o.HasChildren(ref) {
			return o
		}
		closed := action == "close" || (action == "toggle" && !o.Folded(ref))
		if ref == o.focus {
			o.unfoldFocus = false
		}
		o.folds = maps.Clone(o.folds)
		if closed == o.foldAll {
			delete(o.folds, ref)
		} else {
			if o.folds == nil {
				o.folds = make(map[Ref]bool)
			}
			o.folds[ref] = closed
		}
	}
	return o
}

// Focus makes ref the sole root and temporarily unfolds it. Zero clears the focus.
func (o Outline) Focus(ref Ref) Outline {
	if _, present := o.items[ref]; ref.IsZero() || present {
		o.focus, o.unfoldFocus = ref, !ref.IsZero()
	}
	return o
}

// Plan computes one hierarchy edit from the current sibling order.
// Persistence can apply all its patches together in one change set.
func (o Outline) Plan(ref Ref, action string) []PropertyPatch {
	if _, exists := o.items[ref]; !exists {
		return nil
	}
	parent := o.parents[ref]
	siblings := o.siblings[parent]
	index := slices.Index(siblings, ref)
	switch action {
	case "promote":
		if _, exists := o.items[parent]; o.parentField == "" || !exists {
			return nil
		}
		nextParent := o.parents[parent]
		nextSiblings := o.siblings[nextParent]
		after := slices.Index(nextSiblings, parent)
		return o.reparent(ref, nextParent, slices.Insert(slices.Clone(nextSiblings), after+1, ref))
	case "demote":
		if o.parentField == "" || index <= 0 {
			return nil
		}
		nextParent := siblings[index-1]
		nextSiblings := append(slices.Clone(o.siblings[nextParent]), ref)
		return o.reparent(ref, nextParent, nextSiblings)
	case "moveUp":
		return o.move(ref, siblings, index, index-1)
	case "moveDown":
		return o.move(ref, siblings, index, index+1)
	default:
		return nil
	}
}

func (o Outline) move(ref Ref, siblings []Ref, from, to int) []PropertyPatch {
	if from < 0 || to < 0 || to >= len(siblings) {
		return nil
	}
	reordered := slices.Clone(siblings)
	reordered[from], reordered[to] = reordered[to], reordered[from]
	return o.changes(ref, o.parents[ref], reordered)
}

func (o Outline) reparent(ref, parent Ref, siblings []Ref) []PropertyPatch {
	seen := map[Ref]bool{ref: true}
	for ancestor := parent; !ancestor.IsZero(); ancestor = o.parents[ancestor] {
		if seen[ancestor] {
			return nil
		}
		seen[ancestor] = true
	}
	return o.changes(ref, parent, siblings)
}

func (o Outline) changes(moved, parent Ref, siblings []Ref) []PropertyPatch {
	var changes []PropertyPatch
	for i, ref := range siblings {
		fields := make(Map)
		if ref == moved && parent != o.parents[ref] {
			fields[o.parentField] = nil
			if !parent.IsZero() {
				fields[o.parentField] = parent
			}
		}
		if o.orderField != "" {
			position, present := outlineOrder(o.items[ref].Field(o.orderField).Value)
			if want := i + 1; !present || position != float64(want) {
				fields[o.orderField] = want
			}
		}
		if len(fields) > 0 {
			changes = append(changes, PropertyPatch{ref: ref, fields: fields})
		}
	}
	return changes
}
