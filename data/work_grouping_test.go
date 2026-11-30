package data

import (
	"strings"
	"testing"
)

// outlineOf renders grouped rows as indented "kind:title-or-item" lines.
func outlineOf(nodes []GroupNode, depth int, out *[]string) {
	for _, n := range nodes {
		name := n.Title
		if name == "" {
			name = n.ItemID
		}
		*out = append(*out, strings.Repeat("  ", depth)+n.Kind+":"+name)
		outlineOf(n.Children, depth+1, out)
	}
}

func workItem(id string, kids ...TreeNode) TreeNode {
	return TreeNode{Record: Record{Kind: KindTask, ID: id}, Children: kids}
}

func TestGroupWorkItems(t *testing.T) {
	items := []TreeNode{
		workItem("nav", workItem("nav-child"), workItem("nav-styled")),
		workItem("loose", workItem("loose-child")),
		workItem("both"),
	}
	keys := WorkFeature{ID: "f-keys", Title: "Key hints", Domain: "verbs"}
	tabs := WorkFeature{ID: "f-tabs", Title: "Tab strip", Domain: "views"}
	bare := WorkFeature{ID: "f-bare", Title: "Bare"}
	features := map[string][]WorkFeature{"nav": {tabs}, "nav-styled": {bare}, "both": {tabs, keys}}
	queues := map[string]string{"nav": "ui", "loose-child": "api"}
	featuresOf := func(rec Record) []WorkFeature { return features[rec.ID] }
	queueOf := func(rec Record) string { return queues[rec.ID] }

	want := map[string]string{
		WorkGroupingDomainFeature: `
domain:verbs
  feature:Key hints
    item:both
domain:views
  feature:Tab strip
    item:nav
      item:nav-child
    alias:both
domain:No domain
  feature:Bare
    item:nav-styled
unsorted:Unsorted
  item:loose
    item:loose-child`,
		WorkGroupingProjectTree: `
item:nav
  item:nav-child
  item:nav-styled
item:loose
  item:loose-child
item:both`,
		WorkGroupingQueue: `
queue:api
  item:loose-child
queue:ui
  item:nav
    item:nav-child
    item:nav-styled
queue:Not queued
  item:loose
  item:both`,
	}
	for grouping, w := range want {
		var got []string
		outlineOf(GroupWorkItems(items, grouping, featuresOf, queueOf), 0, &got)
		if g := "\n" + strings.Join(got, "\n"); g != w {
			t.Errorf("%s:\ngot:%s\nwant:%s", grouping, g, w)
		}
	}

	// With no feature (or no queue) anywhere there is no lone leftover
	// header: every grouping draws the plain tree.
	var plain []string
	outlineOf(GroupWorkItems(items, WorkGroupingProjectTree, nil, nil), 0, &plain)
	for _, grouping := range []string{WorkGroupingDomainFeature, WorkGroupingQueue} {
		var got []string
		outlineOf(GroupWorkItems(items, grouping, nil, nil), 0, &got)
		if strings.Join(got, "\n") != strings.Join(plain, "\n") {
			t.Errorf("%s with no memberships:\n%s\nwant the plain tree:\n%s", grouping, strings.Join(got, "\n"), strings.Join(plain, "\n"))
		}
	}

	groups := GroupWorkItems(items, WorkGroupingDomainFeature, featuresOf, queueOf)
	alias := groups[1].Children[0].Children[1]
	parsed, ok := ParseWorkGroupID(alias.ID)
	if !ok || parsed.Kind != WorkGroupAlias || parsed.ItemID != "both" || parsed.FeatureID != "f-tabs" {
		t.Errorf("alias %q parsed as %+v", alias.ID, parsed)
	}
	if feature, ok := ParseWorkGroupID(groups[1].Children[0].ID); !ok || feature.FeatureID != "f-tabs" || groups[1].Count != 2 {
		t.Errorf("feature header parsed as %+v, domain count %d", feature, groups[1].Count)
	}
	if _, ok := ParseWorkGroupID("nav"); ok || IsWorkGroupID("nav") {
		t.Error("a record ID reads as a virtual row")
	}
}

func TestIsActiveWorkItem(t *testing.T) {
	rec := func(status string) Record {
		return Record{Kind: KindTask, Fields: map[string]any{"workStatus": status}}
	}
	cases := []struct {
		name   string
		rec    Record
		lanes  []LaneState
		active bool
	}{
		{"todo, no lanes", rec("todo"), nil, false},
		{"active status", rec("active"), nil, true},
		{"blocked status", rec("blocked"), nil, true},
		{"todo with running lane", rec("todo"), []LaneState{{Status: "running"}}, true},
		{"done with review lane", rec("done"), []LaneState{{Status: "merged"}, {Status: "review"}}, true},
		{"todo with finished lane", rec("todo"), []LaneState{{Status: "done"}}, false},
	}
	for _, c := range cases {
		if got := IsActiveWorkItem(c.rec, c.lanes); got != c.active {
			t.Errorf("%s: active = %v, want %v", c.name, got, c.active)
		}
	}
}
