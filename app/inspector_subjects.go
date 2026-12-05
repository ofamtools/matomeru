package app

import (
	"strconv"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// The inspector's subject chain: every thing at a node of the screen that
// can be inspected, as records, innermost first. For the target node (the
// focus, or the node record.inspect names) it is the record a focused
// ref-valued cell points at and the field holding it, then, for each
// context frame from the inside out, the frame's record and the frame's
// node; the target node also adds the item under its cursor before it, and
// its component and traits after it. Every entry is an ordinary record
// (task:T-12, field:task.owner, node:work.table#3, node:work.table,
// component:table, trait:filter), shown by the same record page.
//
// The record actions picker (;) lists the chain's records: the same walk
// filtered to role record (contextActionChain), so it is unchanged.

// Roles of a subject chain entry.
const (
	subjectRoleRef       = "ref"       // the record a focused ref-valued cell points at
	subjectRoleField     = "field"     // the field definition of the focused cell
	subjectRoleRecord    = "record"    // a context frame's record (the command's target first)
	subjectRoleItem      = "item"      // the item under the target node's cursor
	subjectRoleNode      = "node"      // a context frame's screen element
	subjectRoleComponent = "component" // the target node's view kind
	subjectRoleTrait     = "trait"     // a trait the target node carries
)

// subjectEntry is one thing the inspector can show.
type subjectEntry struct {
	Ref  core.Ref
	Role string
}

// subjectChain is the chain at the node target (the focus when ""), with
// the command's target first. A ref may come twice in different roles
// (uniqueSubjects drops the later one for the strip).
func (a *App) subjectChain(s core.State, c core.Command, target string) []subjectEntry {
	root := a.View(s)
	if target == "" {
		target = s.ActiveFrame().FocusID
	}
	frames := ui.ContextChain(root, target, a.Shell.AppFacts(s))
	b := &chainBuilder{}
	if c.Target != nil {
		b.add(*c.Target, subjectRoleRecord)
	}
	n := root.Find(target)
	if n != nil {
		if ref, field, ok := a.focusedCell(n, frames); ok {
			b.add(ref, subjectRoleRef)
			b.add(field, subjectRoleField)
		}
	}
	ids := a.nodeNounIDs()
	inner := n
	for _, f := range frames {
		if f.Subject != nil {
			b.add(*f.Subject, subjectRoleRecord)
		}
		if id, drawn := ids[nodeNounKey(f.NodeID)]; drawn {
			b.addNode(id, inner)
			inner = nil // only the target node adds its item, component and traits
		}
	}
	return b.out
}

// chainBuilder gathers subject chain entries.
type chainBuilder struct{ out []subjectEntry }

func (b *chainBuilder) add(ref core.Ref, role string) {
	if ref.ID != "" {
		b.out = append(b.out, subjectEntry{Ref: ref, Role: role})
	}
}

// addNode adds node id; for the target node n (nil for an outer frame's)
// also the item under its cursor before it, and its component and traits
// after it.
func (b *chainBuilder) addNode(id string, n *ui.ViewNode) {
	if n == nil {
		b.add(core.Ref{Kind: kindNode, ID: id}, subjectRoleNode)
		return
	}
	if idx, ok := itemCursor(n); ok {
		b.add(core.Ref{Kind: kindNode, ID: id + "#" + strconv.Itoa(idx)}, subjectRoleItem)
	}
	b.add(core.Ref{Kind: kindNode, ID: id}, subjectRoleNode)
	b.add(core.Ref{Kind: kindComponent, ID: n.Kind}, subjectRoleComponent)
	for _, t := range n.EffectiveTraits() {
		b.add(core.Ref{Kind: kindTrait, ID: strings.TrimPrefix(t, traitScopePrefix)}, subjectRoleTrait)
	}
}

// focusedCell is the record a focused property points at and that
// property's field record, from the node's facts.field. The property's
// owner is the frame record whose value of the field is the node's own
// record (a ref row stands for the record it points at), else the
// innermost frame record; the target is that value when it is a ref. ok
// reports a field was found; the target is empty when the property holds
// no ref.
func (a *App) focusedCell(n *ui.ViewNode, frames []core.ContextFrame) (core.Ref, core.Ref, bool) {
	field, _ := n.Facts["field"].(string)
	if field == "" {
		return core.Ref{}, core.Ref{}, false
	}
	owners := frameRecords(frames)
	if len(owners) == 0 {
		return core.Ref{}, core.Ref{}, false
	}
	fieldOf := func(owner core.Ref) core.Ref { return core.Ref{Kind: kindField, ID: owner.Kind + "." + field} }
	if n.Ref != nil {
		for _, owner := range owners {
			if owner == *n.Ref {
				continue
			}
			if ref, ok := a.refValue(owner, field); ok && ref == *n.Ref {
				return ref, fieldOf(owner), true
			}
		}
	}
	ref, _ := a.refValue(owners[0], field)
	return ref, fieldOf(owners[0]), true
}

// frameRecords lists the frames' records, innermost first.
func frameRecords(frames []core.ContextFrame) []core.Ref {
	var out []core.Ref
	for _, f := range frames {
		if f.Subject != nil && f.Subject.ID != "" {
			out = append(out, *f.Subject)
		}
	}
	return out
}

// refValue is owner's value of field when it is a ref.
func (a *App) refValue(owner core.Ref, field string) (core.Ref, bool) {
	rec, err := a.Store.GetCurrent(owner)
	if err != nil || rec == nil {
		return core.Ref{}, false
	}
	return data.AsRef(a.Store.PropertyValue(*rec, field))
}

// itemCursor is the index of the item under n's cursor, as the kind table
// names its cursor prop (ui.KindTraits Cursor), when n lists items.
func itemCursor(n *ui.ViewNode) (int, bool) {
	spec, ok := ui.KindTraits[n.Kind]
	if !ok || spec.Cursor == "" || spec.Items == "" || n.Props == nil {
		return 0, false
	}
	switch v := n.Props[spec.Cursor].(type) {
	case int:
		return v, v >= 0
	case float64:
		return int(v), v >= 0
	}
	return 0, false
}

// nodeNounIDs maps each drawn node's key (its ID, or its path for a node
// with none) to its node record's ID.
func (a *App) nodeNounIDs() map[string]string {
	out := map[string]string{}
	for _, d := range a.drawnNodes() {
		key := d.n.ID
		if key == "" {
			key = "@" + d.path
		}
		if _, dup := out[key]; !dup {
			out[key] = d.id
		}
	}
	return out
}

// nodeNounKey is the nodeNounIDs key of a context frame's node ID: the ID,
// or for a synthetic path ID ("~/0/2") the drawn path ("@0.0.2").
func nodeNounKey(id string) string {
	if !ui.IsSyntheticID(id) {
		return id
	}
	path, _, _ := strings.Cut(id, "#")
	return "@0" + strings.ReplaceAll(strings.TrimPrefix(path, "~"), "/", ".")
}

// uniqueSubjects keeps the first entry of each ref.
func uniqueSubjects(chain []subjectEntry) []subjectEntry {
	seen := map[core.Ref]bool{}
	out := make([]subjectEntry, 0, len(chain))
	for _, e := range chain {
		if !seen[e.Ref] {
			seen[e.Ref] = true
			out = append(out, e)
		}
	}
	return out
}

// subjectRefs lists the refs of the chain's entries of role, once each.
func subjectRefs(chain []subjectEntry, role string) []core.Ref {
	var out []core.Ref
	seen := map[core.Ref]bool{}
	for _, e := range chain {
		if e.Role == role && !seen[e.Ref] {
			seen[e.Ref] = true
			out = append(out, e.Ref)
		}
	}
	return out
}

// subjectStart is the chain entry the inspector opens on: for subject
// "node" the first screen element (item or node), else the first record
// (referenced or framed), else the first entry.
func subjectStart(chain []subjectEntry, subject string) int {
	want := map[string]bool{subjectRoleRef: true, subjectRoleRecord: true}
	if subject == subjectRoleNode {
		want = map[string]bool{subjectRoleItem: true, subjectRoleNode: true}
	}
	for i, e := range chain {
		if want[e.Role] {
			return i
		}
	}
	return 0
}

// subjectCrumb is a chain entry as the strip draws it: the noun's icon (or
// its kind when it has none) and the record's title.
func (a *App) subjectCrumb(e subjectEntry) ui.Crumb {
	c := ui.Crumb{Label: a.title(e.Ref), Icon: a.schema(e.Ref.Kind).Icon, Ref: &e.Ref}
	if c.Icon == "" {
		c.Label = e.Ref.Kind + " " + c.Label
	}
	return c
}
