package app

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/tree"
)

// groupWorkTree opens 2 Work (a tree), applies q to it, draws it and
// returns the tree model and its tree ID.
func groupWorkTree(t *testing.T, a *App, d *Driver, q data.QuerySpec) (*tree.Model, string) {
	t.Helper()
	d.Keys("2")
	id, _, ok := a.indexTree(a.State())
	if !ok {
		t.Fatal("2 Work does not start as a tree")
	}
	a.applyQuerySpec(id, q)
	a.View(a.State())
	if _, _, ok := a.indexTree(a.State()); !ok {
		t.Fatal("grouping switched 2 Work to its table")
	}
	return a.trees.indexModel(id), id
}

// groupRows are the group node rows of tm, every fold open.
func groupRows(tm *tree.Model) []tree.VisibleRow {
	tm.Folded = map[string]bool{}
	var out []tree.VisibleRow
	for _, r := range tm.Flatten() {
		if isQueryGroupNode(r.Node) {
			out = append(out, r)
		}
	}
	return out
}

func TestWorkTreeGroupsByStatusUnderParents(t *testing.T) {
	a, d := demoLegacy(t)
	tm, _ := groupWorkTree(t, a, d, data.QuerySpec{Groups: []data.GroupKey{{Field: "workStatus"}}})
	groups := groupRows(tm)
	if len(groups) == 0 {
		t.Fatal("no group nodes drawn")
	}
	if !slices.ContainsFunc(groups, func(g tree.VisibleRow) bool { return g.Depth > 0 && !strings.HasSuffix(g.ID, "@") }) {
		t.Fatalf("no group node under a parent: %v", groups)
	}
	for i, g := range groups {
		if g.Depth > 0 {
			groups[0] = groups[i]
			break
		}
	}
	// A group node is no record: focus, marks and edits skip it.
	tm.SelectedID = groups[0].ID
	if _, ok := focusedRecordRow(tm); ok {
		t.Fatal("focusedRecordRow answered a group node")
	}
	if ids := treeRecordIDs(tm, []string{groups[0].ID}); len(ids) != 0 {
		t.Fatalf("treeRecordIDs kept a group node: %v", ids)
	}
	res, values := treeEditRecordIDs(tm, tree.EditResult{ParentID: groups[0].ID})
	if res.ParentID != groups[0].ParentID || values["workStatus"] == "" {
		t.Fatalf("edit under a group: parent %q values %v, want %q and its status", res.ParentID, values, groups[0].ParentID)
	}
	// Reveal opens the folded group above a record.
	var child tree.VisibleRow
	for _, r := range tm.Flatten() {
		if r.ParentID == groups[0].ID {
			child = r
			break
		}
	}
	tm.Folded[groups[0].ID] = true
	tm.SelectedID = groups[0].ID
	if !revealTreeRecord(tm, child.ID) || tm.Folded[groups[0].ID] {
		t.Fatalf("reveal did not open group %q above %q", groups[0].ID, child.ID)
	}
}

func TestWorkTreeGroupsAtRoot(t *testing.T) {
	a, d := demoLegacy(t)
	setSettingForTest(t, a, SetQueryTreeGroupPlacement, tree.GroupPlaceRoot)
	tm, _ := groupWorkTree(t, a, d, data.QuerySpec{Groups: []data.GroupKey{{Field: "workStatus"}}})
	groups := groupRows(tm)
	if len(groups) == 0 {
		t.Fatal("no group nodes drawn")
	}
	for _, g := range groups {
		if g.Depth != 0 || !strings.HasSuffix(g.ID, "@") {
			t.Fatalf("group %q at depth %d: want at the root", g.ID, g.Depth)
		}
	}
}

func TestWorkTreeGroupsByTagsAndRoot(t *testing.T) {
	a, d := demoLegacy(t)
	nodes, err := a.Store.RecordTree(data.KindTask, false)
	if err != nil || len(nodes) == 0 || len(nodes[0].Children) < 2 {
		t.Fatalf("demo tasks: %v", err)
	}
	tag := core.Ref{Kind: "tag", ID: "urgent"}
	for _, n := range nodes[0].Children[:2] {
		rec := n.Record
		if _, _, err := a.Store.Relate(data.RelateInput{From: core.Ref{Kind: rec.Kind, ID: rec.ID}, Kind: "tag", To: tag}, User); err != nil {
			t.Fatal(err)
		}
	}
	tm, id := groupWorkTree(t, a, d, data.QuerySpec{Groups: []data.GroupKey{{Field: "tag"}}})
	if !slices.ContainsFunc(groupRows(tm), func(r tree.VisibleRow) bool { return strings.Contains(r.ID, "=tag:urgent@") }) {
		t.Fatalf("no tag:urgent group drawn: %v", groupRows(tm))
	}
	a.applyQuerySpec(id, data.QuerySpec{Groups: []data.GroupKey{{Field: data.QueryRootField}}})
	a.View(a.State())
	if len(groupRows(tm)) == 0 {
		t.Fatal("grouping by root drew no group nodes")
	}
}

func TestQueryFieldSetHasRelationsAndRoot(t *testing.T) {
	s := data.Schema{
		Kind:      "task",
		Fields:    []data.FieldSpec{{Name: "title", Type: core.ParamString}, {Name: "parent", Type: core.ParamRef, RefKinds: []string{"task"}}},
		Relations: []data.RelationSpec{{Kind: "tag", Title: "Tags"}},
	}
	byName := map[string]data.QueryFieldDef{}
	for _, fd := range data.QueryFieldSet(s) {
		byName[fd.Name] = fd
	}
	if fd := byName["tag"]; !fd.Multi || fd.Type != string(core.ParamRef) {
		t.Fatalf("tag field = %+v", fd)
	}
	if _, ok := byName[data.QueryRootField]; !ok {
		t.Fatal("no root field")
	}
	recs := []data.Record{
		{ID: "p", Kind: "task"},
		{ID: "c", Kind: "task", Fields: map[string]any{"parent": core.Ref{Kind: "task", ID: "p"}}},
	}
	ex := data.QueryExtras{Relations: map[string]map[string][]string{"c": {"tag": {"tag:a", "tag:b"}}}}
	ex.Root = (*data.Store)(nil).QueryExtrasFor(s, recs).Root
	vals := data.QueryFieldValues(data.WithQueryExtras(recs, ex)[1], data.QueryFieldSet(s))
	if vals[data.QueryRootField] != "task:p" || !slices.Equal(vals["tag"].([]string), []string{"tag:a", "tag:b"}) {
		t.Fatalf("values = %v", vals)
	}
}
