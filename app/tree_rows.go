package app

import (
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/tree"
)

// A tree grouped by a Zero-Field query draws virtual group nodes (ochazuke
// tree query: fact queryGroup, id "group:<field>=<value>@<parent>") and, for
// a multi-valued group field, extra copies of a record node whose ID is
// "<record id>@<group id>" and whose Ref still names the record. These
// helpers turn any drawn row or node ID back into the record it stands for,
// so every verb that reads the focus, marks, a visual range or an edit's
// parent acts on records and never on a group node.

// queryGroupIDPrefix starts every virtual group node ID (tree.GroupNodeID).
var queryGroupIDPrefix = strings.SplitN(tree.GroupNodeID("", "", ""), "=", 2)[0]

// isQueryGroupNode reports whether nd is a virtual group node.
func isQueryGroupNode(nd tree.Node) bool {
	g, _ := nd.Facts["queryGroup"].(bool)
	return g
}

// recordNodeID is the record ID a drawn node stands for: its Ref's ID for a
// copy drawn in a second group, else its own ID.
func recordNodeID(nd tree.Node) string {
	if nd.Ref != nil && nd.Ref.ID != "" && strings.HasPrefix(nd.ID, nd.Ref.ID+"@") {
		return nd.Ref.ID
	}
	return nd.ID
}

// focusedRecordRow is tm.Focused() for verbs that act on a record: a group
// node row is no record (ok false, so the verb says nothing is selected),
// and a copy drawn in a second group answers its record's ID.
func focusedRecordRow(tm *tree.Model) (tree.VisibleRow, bool) {
	row, ok := tm.Focused()
	if !ok || isQueryGroupNode(row.Node) {
		return row, false
	}
	row.ID = recordNodeID(row.Node)
	return row, true
}

// drawnRows indexes tm's drawn rows by node ID.
func drawnRows(tm *tree.Model) map[string]tree.VisibleRow {
	rows := tm.Flatten()
	out := make(map[string]tree.VisibleRow, len(rows))
	for _, r := range rows {
		out[r.ID] = r
	}
	return out
}

// treeRecordIDs maps node IDs (marks, a visual range) to record IDs: group
// nodes are dropped, copies answer their record, duplicates collapse.
func treeRecordIDs(tm *tree.Model, ids []string) []string {
	rows := drawnRows(tm)
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		if r, ok := rows[id]; ok {
			if isQueryGroupNode(r.Node) {
				continue
			}
			id = recordNodeID(r.Node)
		} else if strings.HasPrefix(id, queryGroupIDPrefix) {
			continue
		}
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// treeEditRecordIDs rewrites an inline edit's IDs to records: a parent that
// is a group node becomes the nearest record above it, and the groups
// passed on the way give the new record's values (field → value); a
// sibling or target that is a group node is dropped.
func treeEditRecordIDs(tm *tree.Model, res tree.EditResult) (tree.EditResult, map[string]string) {
	rows := drawnRows(tm)
	var groupValues map[string]string
	id := res.ParentID
	for {
		r, ok := rows[id]
		if !ok || !isQueryGroupNode(r.Node) {
			break
		}
		field, _ := r.Node.Facts["groupField"].(string)
		key, _ := r.Node.Facts["groupKey"].(string)
		if field != "" && key != "" {
			if groupValues == nil {
				groupValues = map[string]string{}
			}
			if _, set := groupValues[field]; !set {
				groupValues[field] = key
			}
		}
		id = r.ParentID
	}
	if r, ok := rows[id]; ok {
		id = recordNodeID(r.Node)
	}
	res.ParentID = id
	for _, p := range []*string{&res.TargetID, &res.AfterID, &res.BeforeID} {
		if r, ok := rows[*p]; ok {
			if isQueryGroupNode(r.Node) {
				*p = ""
			} else {
				*p = recordNodeID(r.Node)
			}
		}
	}
	return res, groupValues
}

// applyGroupValues sets, on a new record's fields, the values of the groups
// it was added under, for the fields schema declares: a reference field
// takes the kind:id value as a reference.
func applyGroupValues(fields map[string]any, schema data.Schema, values map[string]string) {
	for field, v := range values {
		for _, f := range schema.Fields {
			if f.Name != field {
				continue
			}
			if _, set := fields[field]; set {
				break
			}
			if f.Type == core.ParamRef {
				if kind, id, ok := strings.Cut(v, ":"); ok && kind != "" && id != "" {
					fields[field] = core.Ref{Kind: kind, ID: id}
				}
				break
			}
			fields[field] = v
		}
	}
}

// revealThroughGroups makes id drawn in tm when it sits inside folded
// group nodes: it opens the folded group nodes above it, trying each
// folded group in drawing order (nested groups too) and closing again the
// ones that did not lead to id. It reports whether id is drawn.
func revealThroughGroups(tm *tree.Model, id string) bool {
	drawn := func() bool {
		for _, r := range tm.Flatten() {
			if r.ID == id || recordNodeID(r.Node) == id {
				return true
			}
		}
		return false
	}
	var try func(depth int) bool
	try = func(depth int) bool {
		if drawn() {
			return true
		}
		if depth > 8 {
			return false
		}
		for _, r := range tm.Flatten() {
			if !isQueryGroupNode(r.Node) || !r.Folded {
				continue
			}
			delete(tm.Folded, r.ID)
			if try(depth + 1) {
				return true
			}
			if tm.Folded == nil {
				tm.Folded = map[string]bool{}
			}
			tm.Folded[r.ID] = true
		}
		return false
	}
	return try(0)
}

// revealTreeRecord is tree.Model.Reveal that also opens the folded group
// nodes above id, so a jump (@, a route, a search) lands on a record drawn
// inside a grouped tree. It reports whether id is in the tree.
func revealTreeRecord(tm *tree.Model, id string) bool {
	if !tm.Reveal(id) {
		return false
	}
	if len(tm.Spec.Group) > 0 && revealThroughGroups(tm, id) {
		tm.SelectedID = id
		tm.Clamp()
	}
	return true
}

// inheritSiblingParent gives a record added beside a sibling inside a
// top-level group (root placement lists records flat, away from their
// parents) the sibling's own parent, so adding below a task under "todo"
// adds a sibling task, not a new top-level record.
func (a *App) inheritSiblingParent(fields map[string]any, kind, parentField string, res tree.EditResult) {
	sib := firstNonEmpty(res.AfterID, res.BeforeID, res.TargetID)
	if sib == "" || a.Store == nil {
		return
	}
	rec, err := a.Store.Get(core.Ref{Kind: kind, ID: sib})
	if err != nil || rec == nil {
		return
	}
	if p, ok := rec.RefField(parentField); ok && p.ID != "" {
		fields[parentField] = p
	}
}

// setNewTreeRecordPlace sets a record added inline in a tree: its parent
// (the edit's parent record, or beside a sibling inside a top-level group,
// the sibling's parent) and the values of the groups it was added under.
func (a *App) setNewTreeRecordPlace(fields map[string]any, schema data.Schema, res tree.EditResult, groupValues map[string]string) {
	if h := schema.EffectiveHierarchy(); h != nil && h.ParentField != "" {
		if res.ParentID != "" {
			fields[h.ParentField] = core.Ref{Kind: schema.Kind, ID: res.ParentID}
		} else if len(groupValues) > 0 {
			a.inheritSiblingParent(fields, schema.Kind, h.ParentField, res)
		}
	}
	applyGroupValues(fields, schema, groupValues)
}
