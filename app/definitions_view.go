package app

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// The node noun (recordSource registry:view) serves the screen as records:
// one per node of the last tree View returned, and one per item (row, entry,
// field) inside a table, tree, picker or form. A node's properties are its
// ViewNode JSON, one property per JSON field (a generic marshal, so a field
// ochazuke adds later shows with no change here), with its effective traits,
// its drawn rect and whether it has the focus. An item is node
// "<node>#<index>" of kind "item", its properties the row object's own keys;
// items are found through the kind table (ui.KindTraits: Items, Children,
// Open), with no per-kind code. A process that draws no screen (the CLI,
// `mtm mcp serve`) serves the tree the TUI last exported (view_export.go).
//
//	node      -contains->  node       a child node or item
//	node      -in->        node       its parent (the reverse of contains)
//	node      -shows->     any        the record the node or item stands for
//	node      -isA->       component  its view kind
//	node      -has->       trait      each trait it carries (effective traits and trait frames)
//	node      -scopedBy->  scope      its own scope
//	node      -firesHere-> binding    each row whose scope is one of the node's own frames

const (
	kindNode      = "node"
	kindScope     = "scope"
	kindComponent = "component"
	// viewSourceName is the registry the node noun names (data/nouns/node.json).
	viewSourceName = "view"
	// itemKind is the kind property of an item node.
	itemKind = "item"

	relContains  = "contains"
	relIn        = "in"
	relShows     = "shows"
	relIsA       = "isA"
	relHas       = "has"
	relScopedBy  = "scopedBy"
	relFiresHere = "firesHere"
)

// drawnView is the last tree View returned and the focus it was drawn for.
// seq moves on every View; the walk and the shape hash are made once per seq.
type drawnView struct {
	root   ui.ViewNode
	focus  string
	seq    uint64
	nodes  []drawnNode
	walked uint64
	sum    uint64
	summed uint64
	fires  firesIndex
	fireAt []any // the keymap stamp fires was read at
	export viewExportState
}

func (a *App) noteDrawn(root ui.ViewNode, focus string) {
	a.drawn.root, a.drawn.focus = root, focus
	a.drawn.seq++
	a.scheduleViewExport()
}

// drawnNode is one node of the drawn tree with the identity the node noun
// gives it: its ID, else its path ("@0.2.1"), made unique by a suffix.
type drawnNode struct {
	n      *ui.ViewNode
	id     string
	path   string
	parent string
	depth  int
	order  int
	frames []core.ContextFrame // the node's own frames (scope, then traits)
	onPath bool                // the focus is the node or inside it
}

// drawnNodes walks the drawn tree in drawing order (once per View).
func (a *App) drawnNodes() []drawnNode {
	if a.drawn.walked == a.drawn.seq && a.drawn.nodes != nil {
		return a.drawn.nodes
	}
	out := []drawnNode{}
	if a.drawn.seq > 0 {
		out = walkDrawn(&a.drawn.root, a.drawn.focus)
	}
	a.drawn.nodes, a.drawn.walked = out, a.drawn.seq
	return out
}

// walkDrawn lists root's nodes in drawing order with their node record
// identity, focus being the focused node's ID.
func walkDrawn(root *ui.ViewNode, focus string) []drawnNode {
	out := []drawnNode{}
	path := map[*ui.ViewNode]bool{}
	for _, n := range root.Ancestors(focus) {
		path[n] = true
	}
	seen := map[string]int{}
	var walk func(n *ui.ViewNode, parent, at string, depth int)
	walk = func(n *ui.ViewNode, parent, at string, depth int) {
		id := n.ID
		if id == "" {
			id = "@" + at
		}
		base := id
		if k := seen[base]; k > 0 {
			id = base + "~" + strconv.Itoa(k+1)
		}
		seen[base]++
		out = append(out, drawnNode{n: n, id: id, path: at, parent: parent, depth: depth, order: len(out),
			frames: n.ContextFrames(), onPath: path[n]})
		for i := range n.Children {
			walk(&n.Children[i], id, at+"."+strconv.Itoa(i), depth+1)
		}
	}
	walk(root, "", "0", 0)
	return out
}

// drawnShape hashes what makes the drawn tree the tree it is: each node's
// identity, kind, scope, traits, record and focusability, and the focus.
// Titles, facts and props (where a list keeps its rows) are left out, so a
// page that lists the nodes settles after one read instead of moving its
// own stamp; items are read again when the shape or the focus moves.
func (a *App) drawnShape() uint64 {
	if a.drawn.summed == a.drawn.seq && a.drawn.seq != 0 {
		return a.drawn.sum
	}
	h := fnv.New64a()
	fmt.Fprint(h, a.drawn.focus)
	for _, d := range a.drawnNodes() {
		ref := ""
		if d.n.Ref != nil {
			ref = data.RefText(*d.n.Ref)
		}
		fmt.Fprint(h, "\x00", d.id, "\x01", d.parent, "\x01", d.n.Kind, "\x01", d.n.Scope, "\x01",
			strings.Join(d.n.Traits, ","), "\x01", ref, "\x01", d.n.Focusable)
	}
	a.drawn.sum, a.drawn.summed = h.Sum64(), a.drawn.seq
	return a.drawn.sum
}

func (a *App) registerViewDefinitions() {
	a.registerDefinitionSource(viewSourceName, (*App).viewDefinitions, (*App).viewStamp)
}

// viewStamp moves with the drawn tree's shape, or, where nothing is drawn,
// with the exported tree's file.
func (a *App) viewStamp() []any {
	if a.drawn.seq == 0 {
		return []any{a.viewExportStamp()}
	}
	return append(a.keymapStamp(), a.drawnShape(), a.tweakRevision())
}

// viewDefinitions lists every drawn node and item in drawing order, or the
// exported tree where this process draws none.
func (a *App) viewDefinitions() []definition {
	if a.drawn.seq == 0 {
		return a.readViewExport()
	}
	return a.drawnDefinitions(0)
}

// drawnDefinitions lists every drawn node and item in drawing order. With
// an itemLimit above 0, a flat list node holding more items than that gives
// only the items the renderer drew (itemWindow, view_export.go).
func (a *App) drawnDefinitions(itemLimit int) []definition {
	solved := a.solvedLayout()
	fires := a.firesIndex()
	nodes := a.drawnNodes()
	tweak := a.activeTweakRef()
	out := make([]definition, 0, len(nodes))
	for _, d := range nodes {
		d, win := windowItems(d, solved, itemLimit)
		def, items := a.nodeDefinition(d, solved, fires, win)
		out = append(append(out, def), items...)
	}
	for _, def := range out {
		def.Fields[fieldNodeTweak] = tweak // the tweak an edit of the node writes to
	}
	return out
}

// fieldNodeTweak is the node property naming the tweak its edits go to, so
// the draft verbs run from a node's page with tweak: $subject.tweak.
const fieldNodeTweak = "tweak"

// solvedLayout is the last frame's solved layout.
func (a *App) solvedLayout() layout.Solved {
	if a.Shell == nil {
		return layout.Solved{}
	}
	return a.Shell.State.Layout
}

// nodeDefinition is one drawn node as a record, with its items.
func (a *App) nodeDefinition(d drawnNode, solved layout.Solved, fires firesIndex, win *itemWindow) (definition, []definition) {
	scope, traitNames := nodeTraits(d)
	fields := a.nodeFields(d, solved, traitNames)
	rels := nodeRelations(d, scope, traitNames, fires)
	from := core.Ref{Kind: kindNode, ID: d.id}
	items := a.itemDefinitionsIn(d, solved, win)
	if win != nil {
		fields[fieldNodeItemCount] = win.total
	}
	for i, it := range items {
		rels = append(rels, servedRelation(from, relContains, core.Ref{Kind: kindNode, ID: it.ID}, d.order+i+1))
	}
	return definition{ID: d.id, Fields: fields, Source: registerProvenance, DefinedIn: appPackage, Relations: rels}, items
}

// nodeTraits is a node's own scope and every trait it carries: its trait
// frames, then its effective traits.
func nodeTraits(d drawnNode) (string, []string) {
	scope, frameTraits := frameScopes(d.frames)
	traitNames := slices.Clone(frameTraits)
	for _, t := range d.n.EffectiveTraits() {
		if name := strings.TrimPrefix(t, traitScopePrefix); !slices.Contains(traitNames, name) {
			traitNames = append(traitNames, name)
		}
	}
	return scope, traitNames
}

// nodeFields is the node's ViewNode JSON with what the screen adds: its
// traits, focus, place in the tree and drawn rect.
func (a *App) nodeFields(d drawnNode, solved layout.Solved, traitNames []string) map[string]any {
	n := d.n
	fields := viewNodeFields(n)
	fields["effectiveTraits"] = stringList(traitNames)
	fields["focused"] = n.ID != "" && n.ID == a.drawn.focus
	fields["onFocusPath"] = d.onPath
	fields["depth"], fields["order"] = d.depth, d.order
	if r, ok := solved.Rects[n.ID]; ok && n.ID != "" {
		fields["rect"] = rectValue(r)
	}
	if n.ID == "" || ui.IsSyntheticID(n.ID) {
		fields["path"] = d.path
	}
	return fields
}

// nodeRelations are the relations a node serves (the noun's header lists
// them), its items' contains left to nodeDefinition.
func nodeRelations(d drawnNode, scope string, traitNames []string, fires firesIndex) []data.Relation {
	n, from := d.n, core.Ref{Kind: kindNode, ID: d.id}
	var rels []data.Relation
	if d.parent != "" {
		parent := core.Ref{Kind: kindNode, ID: d.parent}
		rels = append(rels, servedRelation(from, relIn, parent, 0), servedRelation(parent, relContains, from, d.order))
	}
	if ref, ok := data.AsRef(n.Ref); ok {
		rels = append(rels, servedRelation(from, relShows, ref, 0))
	}
	if n.Kind != "" {
		rels = append(rels, servedRelation(from, relIsA, core.Ref{Kind: kindComponent, ID: n.Kind}, 0))
	}
	for i, name := range traitNames {
		rels = append(rels, servedRelation(from, relHas, core.Ref{Kind: kindTrait, ID: name}, i))
	}
	if scope != "" {
		rels = append(rels, servedRelation(from, relScopedBy, core.Ref{Kind: kindScope, ID: scope}, 0))
	}
	pos := 0
	for _, f := range d.frames {
		for _, id := range fires[f.Scope] {
			rels = append(rels, servedRelation(from, relFiresHere, core.Ref{Kind: kindBinding, ID: id}, pos))
			pos++
		}
	}
	return rels
}

// viewNodeFields is the node's own ViewNode JSON as properties, its
// children left out (they are nodes of their own).
func viewNodeFields(n *ui.ViewNode) map[string]any {
	shallow := *n
	shallow.Children = nil
	raw, err := json.Marshal(shallow)
	fields := map[string]any{}
	if err == nil {
		_ = json.Unmarshal(raw, &fields)
	}
	fields["childCount"] = len(n.Children)
	return fields
}

func rectValue(r layout.Rect) map[string]any {
	return map[string]any{"x": r.X, "y": r.Y, "w": r.W, "h": r.H}
}

// itemDefinitions are the items a node holds, as its kind's row of the kind
// table names them (Items, with Children nested under an item whose Open key
// is not false), in drawing order, each with its drawn rect when the
// renderer drew it.
func (a *App) itemDefinitions(d drawnNode, solved layout.Solved) []definition {
	return a.itemDefinitionsIn(d, solved, nil)
}

// itemDefinitionsIn is itemDefinitions of a node whose items list was cut
// to win (nil: the whole list): each item keeps its index in the full list.
func (a *App) itemDefinitionsIn(d drawnNode, solved layout.Solved, win *itemWindow) []definition {
	spec, ok := ui.KindTraits[d.n.Kind]
	if !ok || spec.Items == "" || d.n.Props == nil {
		return nil
	}
	w := itemWalk{node: d.id, spec: spec, drawn: map[int]layout.Rect{}}
	if win != nil {
		w.indexes = win.indexes
	}
	for _, it := range solved.Items[d.n.ID].Items {
		w.drawn[it.Index] = it.Rect
	}
	w.walk(d.n.Props[spec.Items], 0)
	return w.out
}

// itemWalk gathers a node's items in drawing order.
type itemWalk struct {
	node  string
	spec  ui.KindSpec
	drawn map[int]layout.Rect
	out   []definition
	// indexes are the items' places in the full list when the walked list is
	// a window of it (itemWindow); nil: the walk's own order.
	indexes []int
}

func (w *itemWalk) walk(list any, depth int) {
	values, _ := plainValue(list).([]any)
	for _, v := range values {
		fields, _ := v.(map[string]any)
		if fields == nil {
			fields = map[string]any{"value": v}
		}
		index := len(w.out)
		if index < len(w.indexes) {
			index = w.indexes[index]
		}
		w.out = append(w.out, w.item(fields, index, depth))
		if w.spec.Children != "" && fields[w.spec.Open] != false {
			w.walk(fields[w.spec.Children], depth+1)
		}
	}
}

// item is one item as a node record: the row object's own keys (its nested
// items left out; its own kind key kept as rowKind), with kind item, its
// index, depth and drawn rect, in its node, showing the record it stands for.
func (w *itemWalk) item(fields map[string]any, index, depth int) definition {
	id := w.node + "#" + strconv.Itoa(index)
	props := make(map[string]any, len(fields)+4)
	for k, val := range fields {
		props[k] = val
	}
	delete(props, w.spec.Children)
	if k, ok := props["kind"]; ok {
		props["rowKind"] = k
	}
	props["kind"], props["index"], props["depth"] = itemKind, index, depth
	if r, ok := w.drawn[index]; ok {
		props["rect"] = rectValue(r)
	}
	from := core.Ref{Kind: kindNode, ID: id}
	rels := []data.Relation{servedRelation(from, relIn, core.Ref{Kind: kindNode, ID: w.node}, 0)}
	if ref, ok := itemRef(fields, 2); ok {
		rels = append(rels, servedRelation(from, relShows, ref, 0))
	}
	return definition{ID: id, Fields: props, Source: registerProvenance, DefinedIn: appPackage, Relations: rels}
}

// firesIndex lists the binding records of each scope, by the binding
// noun's IDs, read again only when the keymap changes.
type firesIndex map[string][]string

func (a *App) firesIndex() firesIndex {
	stamp := a.keymapStamp()
	if a.drawn.fires != nil && slices.Equal(stamp, a.drawn.fireAt) {
		return a.drawn.fires
	}
	out := firesIndex{}
	for _, def := range a.bindingDefinitions() {
		if scope, _ := def.Fields["scope"].(string); scope != "" && def.Fields["active"] == true {
			out[scope] = append(out[scope], def.ID)
		}
	}
	a.drawn.fires, a.drawn.fireAt = out, stamp
	return out
}

// frameScopes splits a node's own frames into its own scope (the frame
// before the trait frames, when it has one) and the names of its traits.
func frameScopes(frames []core.ContextFrame) (string, []string) {
	own := ""
	var traitNames []string
	for _, f := range frames {
		if name, ok := strings.CutPrefix(f.Scope, traitScopePrefix); ok {
			if !slices.Contains(traitNames, name) {
				traitNames = append(traitNames, name)
			}
			continue
		}
		if own == "" {
			own = f.Scope
		}
	}
	return own, traitNames
}

// itemRef is the record an item stands for: the item itself when it is a
// {kind, id} object, else the value of its "ref" key (in any case), else
// the same in an object it holds, depth levels down (a table item keeps its
// ref on its row, a tree node its record's kind and id in its fields).
func itemRef(fields map[string]any, depth int) (core.Ref, bool) {
	if ref, ok := data.AsRef(fields); ok {
		return ref, true
	}
	for k, v := range fields {
		if strings.EqualFold(k, "ref") {
			if ref, ok := data.AsRef(v); ok {
				return ref, true
			}
		}
	}
	if depth <= 1 {
		return core.Ref{}, false
	}
	for _, v := range fields {
		if m, ok := v.(map[string]any); ok {
			if ref, ok := itemRef(m, depth-1); ok {
				return ref, true
			}
		}
	}
	return core.Ref{}, false
}
