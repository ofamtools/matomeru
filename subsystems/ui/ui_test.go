package ui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
	"ofam.dev/ochazuke/core"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// ---- fake graph ---------------------------------------------------------------

type fakeGraph struct {
	schemas map[string]values.Schema
	raw     map[values.Ref]values.Map
	order   []values.Ref
	edges   map[values.Ref][]values.Ref
}

func newFakeGraph() *fakeGraph {
	g := &fakeGraph{
		schemas: map[string]values.Schema{
			"task": {Kind: "task", Title: "Task", Plural: "Tasks", Fields: []values.Field{
				{Name: "title", Label: "Title", Kind: values.FieldText},
				{Name: "status", Label: "Status", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "open", Label: "Open"}, {Value: "done", Label: "Done"}}},
				{Name: "starStatus", Label: "Star", Kind: values.FieldChoice},
			}},
			"pane": {Kind: "pane", Title: "Pane", Plural: "Panes", Fields: []values.Field{{Name: "title", Kind: values.FieldText}}},
			"lane": {Kind: "lane", Title: "Lane", Plural: "Lanes", Fields: []values.Field{{Name: "title", Kind: values.FieldText}, {Name: "laneStatus", Kind: values.FieldChoice}}},
		},
		raw:   map[values.Ref]values.Map{},
		edges: map[values.Ref][]values.Ref{},
	}
	g.add("task", "t1", values.Map{"title": "Write ui", "status": "open", "starStatus": "starred", "createdAt": "2026-12-06", "extraNote": "x"})
	g.add("task", "t2", values.Map{"title": "Test ui", "status": "done", "pinStatus": "pinned", "snoozedUntil": "tomorrow"})
	g.add("pane", "p1", values.Map{"title": "agent pane", "agentState": "needs_input"})
	g.add("lane", "l1", values.Map{"title": "sub-ui lane", "laneStatus": "running", "done": 2, "total": 4})
	g.add("ui.page", "pg1", values.Map{"title": "Dash"})
	g.edges[values.Ref{Kind: "pane", ID: "p1"}] = []values.Ref{{Kind: "lane", ID: "l1"}, {Kind: "ui.page", ID: "pg1"}}
	return g
}

func (g *fakeGraph) add(kind, id string, raw values.Map) {
	ref := values.Ref{Kind: kind, ID: id}
	g.raw[ref] = raw
	g.order = append(g.order, ref)
}

func (g *fakeGraph) Load(ref values.Ref) (values.Record, error) {
	raw, ok := g.raw[ref]
	if !ok {
		return values.Record{}, fmt.Errorf("no %s", ref)
	}
	return values.NewRecord(ref, g.schemas[ref.Kind], raw, g, nil), nil
}

func (g *fakeGraph) Query(spec values.QuerySpec) (values.RecordSet, error) {
	var out []values.Record
	for _, ref := range g.order {
		if spec.Kind == "" || ref.Kind == spec.Kind {
			rec, _ := g.Load(ref)
			out = append(out, rec)
		}
	}
	return values.NewRecordSet(out, g), nil
}

func (g *fakeGraph) Related(from values.Ref, kind string) ([]values.Record, error) {
	var out []values.Record
	for _, to := range g.edges[from] {
		if to.Kind == kind {
			rec, _ := g.Load(to)
			out = append(out, rec)
		}
	}
	return out, nil
}

func (g *fakeGraph) Schema(kind string) (values.Schema, bool) { s, ok := g.schemas[kind]; return s, ok }
func (g *fakeGraph) Rev() int64                               { return 1 }

type mapSettings map[string]any

func (m mapSettings) String(k, fb string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return fb
}
func (m mapSettings) Bool(k string, fb bool) bool {
	if v, ok := m[k].(bool); ok {
		return v
	}
	return fb
}
func (m mapSettings) Int(k string, fb int) int {
	if v, ok := m[k].(int); ok {
		return v
	}
	return fb
}

func setup(t *testing.T) (*fakeGraph, *ViewRegistry, *Loader, *Projector) {
	t.Helper()
	g := newFakeGraph()
	views := NewViewRegistry(NewDecoratorRegistry())
	return g, views, NewLoader(g, nil, views), NewProjector(views, nil)
}

func load(t *testing.T, g *fakeGraph, kind, id string) values.Record {
	t.Helper()
	rec, err := g.Load(values.Ref{Kind: kind, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func jsonOf(t *testing.T, n ochazukeui.ViewNode) string {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatalf("node %s does not marshal: %v", n.ID, err)
	}
	return string(b)
}

func findNode(n ochazukeui.ViewNode, id string) (ochazukeui.ViewNode, bool) {
	if n.ID == id {
		return n, true
	}
	for _, c := range n.Children {
		if f, ok := findNode(c, id); ok {
			return f, true
		}
	}
	return ochazukeui.ViewNode{}, false
}

// ---- adapters -----------------------------------------------------------------

func TestEveryAdapterBuildsValidNode(t *testing.T) {
	g, views, _, _ := setup(t)
	rec := load(t, g, "task", "t1")
	pane := load(t, g, "pane", "p1")
	set, _ := g.Query(values.QuerySpec{Kind: "task"})
	nav := values.NewNav("Tasks", set)
	wantKinds := map[string]string{
		"show": ochazukeui.KindTable, "edit": ochazukeui.KindForm, "table": ochazukeui.KindTable,
		"tree": ochazukeui.KindTree, "grouped": ochazukeui.KindTree, "tabs": ochazukeui.KindTabs,
		"chips": ochazukeui.KindHStack, "picker": ochazukeui.KindTable, "markdown": ochazukeui.KindScroll,
		"rich": ochazukeui.KindVStack, "cards": ochazukeui.KindScroll, "screen": ochazukeui.KindTerminal,
		"confirm": ochazukeui.KindCard, "help": ochazukeui.KindTable, "inspect": ochazukeui.KindTree,
		"code": ochazukeui.KindMarkdown, "diff": ochazukeui.KindVStack, "composer": ochazukeui.KindVStack,
		"toast": ochazukeui.KindCard, "theme-samples": ochazukeui.KindHStack,
	}
	if got := views.Keys(); len(got) != len(wantKinds) {
		t.Fatalf("registered adapters = %v, want %d", got, len(wantKinds))
	}
	for key, kind := range wantKinds {
		in := values.ViewInput{Record: &rec, Nav: &nav, Decorators: []string{"flag_gutter"}, Params: values.Map{
			"diff":    "@@\n+a\n-b",
			"samples": []map[string]any{{"label": "Text", "node": ochazukeui.ViewNode{Kind: ochazukeui.KindText}}},
		}}
		if key == "screen" {
			in.Record = &pane
		}
		n, err := views.Build(key, in)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if n.Kind != kind {
			t.Errorf("%s: kind = %q, want %q", key, n.Kind, kind)
		}
		jsonOf(t, n)
	}
}

func TestShowRendersEveryFieldInEveryLayout(t *testing.T) {
	g, views, _, _ := setup(t)
	rec := load(t, g, "task", "t1")
	for _, layout := range []string{"classic", "ledger", "stacked"} {
		n, err := views.Build("show", values.ViewInput{Record: &rec, Params: values.Map{"layout": layout}})
		if err != nil {
			t.Fatal(err)
		}
		got := n.Props["fieldNames"].([]string)
		for _, f := range rec.Fields() {
			if !slices.Contains(got, f.Name) {
				t.Errorf("%s: field %s omitted", layout, f.Name)
			}
		}
		if layout == "stacked" && len(n.Children) != len(rec.Fields()) {
			t.Errorf("stacked: %d cards for %d fields", len(n.Children), len(rec.Fields()))
		}
		if layout != "stacked" && len(n.Props["rows"].([]ochazukeui.TableRowSpec)) != len(rec.Fields()) {
			t.Errorf("%s: row count differs from field count", layout)
		}
	}
	if _, err := views.Build("show", values.ViewInput{Record: &rec, Params: values.Map{"layout": "nope"}}); err == nil {
		t.Error("unknown layout should fail")
	}
}

func TestEditFormHasEveryField(t *testing.T) {
	g, views, _, _ := setup(t)
	rec := load(t, g, "task", "t1")
	n, err := views.Build("edit", values.ViewInput{Record: &rec})
	if err != nil {
		t.Fatal(err)
	}
	specs := n.Props["fields"].([]core.ParamSpec)
	if len(specs) != len(rec.Fields()) {
		t.Fatalf("form has %d fields, record has %d", len(specs), len(rec.Fields()))
	}
	for i, f := range rec.Fields() {
		if specs[i].Name != f.Name {
			t.Errorf("field %d = %s, want %s", i, specs[i].Name, f.Name)
		}
	}
	if specs[1].Name != "status" || len(specs[1].Enum) != 2 {
		t.Errorf("choice field lost its enum: %+v", specs[1])
	}
}

func TestTableColumnsRowsDecoratorsAndFilter(t *testing.T) {
	g, views, _, _ := setup(t)
	set, _ := g.Query(values.QuerySpec{Kind: "task"})
	n, err := views.Build("table", values.ViewInput{Set: &set, Decorators: []string{"flag_gutter"}, Params: values.Map{"id": "tbl"}})
	if err != nil {
		t.Fatal(err)
	}
	if n.Filter == nil || n.Filter.ID != "tbl" {
		t.Fatal("table must declare a filter spec")
	}
	cols := n.Props["columns"].([]string)
	if cols[0] != "flags" || !slices.Contains(cols, "extraNote") || !slices.Contains(cols, "pinStatus") {
		t.Errorf("columns = %v: want flags plus the union of fields", cols)
	}
	rows := n.Props["rows"].([]ochazukeui.TableRowSpec)
	if len(rows) != 2 || rows[0].Cells[0] != "★" {
		t.Errorf("rows = %+v", rows)
	}
}

func TestGroupedAndRichUseNavGroups(t *testing.T) {
	g, views, _, _ := setup(t)
	set, _ := g.Query(values.QuerySpec{Kind: "task"})
	nav := values.NewGroupedNav("by status", set.GroupBy("status")...)
	n, _ := views.Build("grouped", values.ViewInput{Nav: &nav})
	nodes := n.Props["nodes"].([]ochazukeui.TreeNode)
	if len(nodes) != 2 || nodes[0].Label != "open" || len(nodes[0].Children) != 1 {
		t.Errorf("grouped nodes = %+v", nodes)
	}
	rich, _ := views.Build("rich", values.ViewInput{Nav: &nav, Params: values.Map{"id": "r"}})
	if rich.Children[0].Kind != ochazukeui.KindTree || rich.Children[1].Kind != ochazukeui.KindScroll {
		t.Fatalf("rich children = %s, %s", rich.Children[0].Kind, rich.Children[1].Kind)
	}
	card := rich.Children[1].Children[0]
	if card.Kind != ochazukeui.KindCard || card.Props["seam"] != "collapsed" {
		t.Errorf("cards unit = %+v", card)
	}
}

func TestChipsPickerAndDiff(t *testing.T) {
	g, views, _, _ := setup(t)
	g.raw[values.Ref{Kind: "task", ID: "t1"}]["description"] = "Build the view"
	set, _ := g.Query(values.QuerySpec{Kind: "task"})
	chips, _ := views.Build("chips", values.ViewInput{Set: &set, Params: values.Map{"field": "status"}})
	if len(chips.Children) != 2 || chips.Children[0].Badges[0].Text != "1" {
		t.Errorf("chips = %+v", chips.Children)
	}
	picker, err := views.Build("picker", values.ViewInput{Set: &set, Hints: values.NewHintManager("w")})
	if err != nil {
		t.Fatal(err)
	}
	if cols, _ := picker.Props["columns"].([]string); !slices.Equal(cols, []string{"label", "desc", "badge"}) {
		t.Errorf("picker columns = %v", cols)
	}
	if refs, _ := picker.Props["rowRefs"].([]string); !slices.Equal(refs, []string{"task:t1", "task:t2"}) {
		t.Errorf("picker refs = %v", refs)
	}
	rows, _ := picker.Props["rows"].([]ochazukeui.TableRowSpec)
	if len(rows) != 2 || len(rows[0].Cells) != 3 || len(rows[1].Cells) != 3 {
		t.Fatalf("expected two picker rows with three cells each, got %+v", rows)
	}
	if !slices.Equal(rows[0].Cells[:2], []any{"Write ui", "Build the view"}) ||
		!slices.Equal(rows[1].Cells[:2], []any{"Test ui", "task:t2"}) {
		t.Errorf("picker labels and descriptions = %v, %v", rows[0].Cells[:2], rows[1].Cells[:2])
	}
	firstBadge, secondBadge := rows[0].Cells[2], rows[1].Cells[2]
	if firstBadge == "" || secondBadge == "" || firstBadge == "w" || secondBadge == "w" || firstBadge == secondBadge {
		t.Errorf("picker hints must be distinct and unreserved, got %v and %v", firstBadge, secondBadge)
	}
	diff, _ := views.Build("diff", values.ViewInput{Params: values.Map{"diff": "+a\n-b"}})
	if diff.Children[0].Tone != "success" || diff.Children[1].Tone != "error" {
		t.Errorf("diff tones = %s %s", diff.Children[0].Tone, diff.Children[1].Tone)
	}
}

func TestRegisterCustomAdapter(t *testing.T) {
	_, views, _, _ := setup(t)
	views.Register(AdapterFunc{Name: "mine", Fn: func(values.ViewInput) (ochazukeui.ViewNode, error) {
		return textNode("m", "hi", ""), nil
	}})
	if n, err := views.Build("mine", values.ViewInput{}); err != nil || n.ID != "m" {
		t.Fatalf("custom adapter: %v %+v", err, n)
	}
	if _, err := views.Build("missing", values.ViewInput{}); err == nil {
		t.Error("missing adapter should fail")
	}
}

// ---- decorators ---------------------------------------------------------------

func TestDecoratorRegistry(t *testing.T) {
	g := newFakeGraph()
	d := NewDecoratorRegistry()
	if got := d.Keys(); !slices.Equal(got, []string{"flag_gutter", "lane_bars", "lane_strip", "needs_me_strip"}) {
		t.Fatalf("keys = %v", got)
	}
	cases := []struct {
		key, kind, id string
		want          []string
	}{
		{"flag_gutter", "task", "t1", []string{"★"}},
		{"flag_gutter", "task", "t2", []string{"▲", "z"}},
		{"lane_strip", "lane", "l1", []string{"running"}},
		{"lane_bars", "lane", "l1", []string{"▰▰▱▱ 2/4"}},
		{"needs_me_strip", "pane", "p1", []string{"needs you"}},
		{"needs_me_strip", "task", "t1", nil},
	}
	for _, c := range cases {
		rec := load(t, g, c.kind, c.id)
		var got []string
		for _, b := range d.Decorate([]string{c.key, "unknown"}, rec) {
			got = append(got, b.Text)
			if b.Tone == "" {
				t.Errorf("%s: badge %q has no tone", c.key, b.Text)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s(%s) = %v, want %v", c.key, c.id, got, c.want)
		}
	}
}

// ---- pages and projection -----------------------------------------------------

func TestOpenIndexSplitsListAndFollowingDetail(t *testing.T) {
	_, _, loader, proj := setup(t)
	page, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	regions := page.Regions()
	if len(regions) != 2 || regions[1].Follows() != regions[0].ID() || page.Title() != "Tasks" {
		t.Fatalf("index regions = %+v", regions)
	}
	tree := proj.Project(loader.Mount(page))
	body, ok := findNode(tree.Root(), "z0/regions")
	if !ok || body.Kind != ochazukeui.KindSplit {
		t.Fatalf("index body = %+v", body.Kind)
	}
	detail, _ := findNode(tree.Root(), "z0/"+regions[1].ID()+"/view")
	if detail.Ref == nil || detail.Ref.ID != "t1" || detail.Facts["view"] != "show" {
		t.Errorf("detail follows the first row: %+v", detail.Ref)
	}
	if tree.FocusID() != "z0/"+regions[0].ID()+"/view" {
		t.Errorf("focus = %s", tree.FocusID())
	}
	if _, ok := findNode(tree.Root(), "tabs"); !ok {
		t.Error("base layer has no tab strip")
	}
	if trail, _ := findNode(tree.Root(), "trail"); !strings.Contains(trail.Props["text"].(string), "Write ui") {
		t.Errorf("trail = %v", trail.Props["text"])
	}
}

func TestOpenRecordViews(t *testing.T) {
	_, _, loader, proj := setup(t)
	cases := map[string]values.Ref{"show": {Kind: "task", ID: "t1"}, "edit": {Kind: "task", ID: "t1"}, "screen": {Kind: "pane", ID: "p1"}, "markdown": {Kind: "task", ID: "t1"}, "inspect": {Kind: "task", ID: "t2"}}
	for view, ref := range cases {
		page, err := loader.Open(values.Route{View: view, Ref: &ref})
		if err != nil {
			t.Fatalf("%s: %v", view, err)
		}
		if len(page.Regions()) != 1 || page.Record().Ref() != ref {
			t.Fatalf("%s: page = %+v", view, page)
		}
		tree := proj.Project(loader.Mount(page))
		if len(tree.Warnings()) > 0 {
			t.Errorf("%s: warnings %v", view, tree.Warnings())
		}
	}
	if _, err := loader.Open(values.Route{View: "nothing"}); err == nil {
		t.Error("route with no opener and no record should fail")
	}
}

func TestTabHostProjectsSelectedChildWithLocalScrollKey(t *testing.T) {
	_, _, loader, projector := setup(t)
	page, err := loader.Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	nav, host := page.Regions()[0], page.Regions()[1]
	screen := loader.Mount(page)
	view := func(screen values.Screen) ochazukeui.ViewNode {
		t.Helper()
		host, _ := screen.Top().Page().RegionByID(host.ID())
		child, ok := host.InnerTabs().ActivePage()
		if !ok {
			t.Fatal("inner tab host is empty")
		}
		region, _ := child.FocusedRegion()
		id := values.InnerRegionPrefix(values.RegionNodeID(0, host.ID())) + region.ID() + "/view"
		node, ok := findNode(projector.Project(screen).Root(), id)
		if !ok {
			t.Fatalf("no nested view at %s", id)
		}
		return node
	}
	terminal := view(screen)
	if got := terminal.Facts["view"]; got != "screen" {
		t.Fatalf("initial inner view = %v, want screen", got)
	}
	pty := screen.MountedResources()
	if len(pty) != 1 || pty[0].PaneID != "p1" {
		t.Fatalf("initial tab should mount pane p1: %+v", pty)
	}

	screen = screen.UpdateRegion(nav.ID(), func(r values.Region) values.Region {
		return r.Move(values.Motion{Direction: values.DirDown, Unit: values.UnitItem, Count: 1})
	})
	nav, _ = screen.Top().Page().RegionByID(nav.ID())
	var open values.Capability
	for _, capability := range nav.Capabilities() {
		if capability.Name == "region.openTab" {
			open = capability
			break
		}
	}
	if open.Apply == nil {
		t.Fatal("nav did not offer inner tab open")
	}
	state := open.Apply(values.NewRunState(screen, nil), nil)
	if state.Err() != nil {
		t.Fatal(state.Err())
	}
	show := view(state.Screen())
	if got := show.Facts["view"]; got != "show" {
		t.Fatalf("selected inner view = %v, want show", got)
	}
	if terminal.Props["scrollKey"] == show.Props["scrollKey"] {
		t.Errorf("scroll key shared across child views: %v", show.Props["scrollKey"])
	}
}

func TestOpenRich(t *testing.T) {
	_, _, loader, proj := setup(t)
	page, err := loader.Open(values.Route{View: "rich", Params: values.Map{"kind": "task", "groupBy": "status"}})
	if err != nil {
		t.Fatal(err)
	}
	tree := proj.Project(loader.Mount(page))
	n, _ := findNode(tree.Root(), "z0/"+page.Regions()[0].ID()+"/view")
	if n.Facts["view"] != "rich" || len(n.Children) != 2 {
		t.Errorf("rich = %+v", n)
	}
}

func overlayScreen(t *testing.T, loader *Loader) values.Screen {
	t.Helper()
	base, _ := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	ref := values.Ref{Kind: "task", ID: "t2"}
	modal, _ := loader.Open(values.Route{View: "edit", Ref: &ref})
	return loader.Mount(base).Push(modal)
}

func TestOverlayIsolatesContextChain(t *testing.T) {
	_, _, loader, proj := setup(t)
	tree := proj.Project(overlayScreen(t, loader))
	overlay, ok := findNode(tree.Root(), "z1")
	if !ok || overlay.Kind != ochazukeui.KindOverlay || overlay.Facts["isolate"] != true {
		t.Fatalf("z1 overlay = %+v", overlay)
	}
	if !strings.HasPrefix(tree.FocusID(), "z1/") {
		t.Fatalf("focus %s should be inside the top layer", tree.FocusID())
	}
	var scopes []string
	for _, f := range tree.ContextChain() {
		scopes = append(scopes, f.Scope)
	}
	if !slices.Contains(scopes, "trait.overlay") {
		t.Errorf("chain has no overlay frame: %v", scopes)
	}
	if !slices.Equal(scopes[len(scopes)-2:], []string{"screen", "app"}) {
		t.Errorf("chain leaks past the overlay: %v", scopes)
	}
	for _, frame := range tree.ContextChain() {
		if strings.HasPrefix(frame.NodeID, "z0/") {
			t.Errorf("chain contains a background node: %+v", frame)
		}
	}
}

func TestToastsAndChordPaintAfterLayers(t *testing.T) {
	_, _, loader, proj := setup(t)
	screen := overlayScreen(t, loader).
		Notify(values.Toast{Message: "saved", Tone: "success"}).
		Notify(values.Toast{Message: "odd", Tone: "weird"}).
		WithChord(values.Chord{}.Extend("g", nil, nil))
	tree := proj.Project(screen)
	kids := tree.Root().Children
	ids := make([]string, len(kids))
	for i, k := range kids {
		ids[i] = k.ID
	}
	if !slices.Equal(ids, []string{"z0/page", "z1", "chord", "toasts"}) {
		t.Fatalf("root order = %v", ids)
	}
	toasts := kids[3]
	if toasts.Children[0].Tone != "success" || toasts.Children[1].Tone != "info" {
		t.Errorf("toast tones = %s, %s", toasts.Children[0].Tone, toasts.Children[1].Tone)
	}
	for _, n := range (viewtree.New(toasts, "", nil, nil, screen)).Nodes() {
		if n.Focusable {
			t.Errorf("toast node %s is focusable", n.ID)
		}
	}
}

func TestFilterInputTakesFocus(t *testing.T) {
	_, _, loader, proj := setup(t)
	page, _ := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	listID := page.Regions()[0].ID()
	screen := loader.Mount(page).UpdateRegion(listID, func(r values.Region) values.Region {
		return r.OpenFilter().UpdateInput(func(in values.TextInput) values.TextInput {
			return in.Insert("Test")
		})
	})
	tree := proj.Project(screen)
	if tree.FocusID() != "z0/"+listID+"/input" {
		t.Errorf("focus = %s", tree.FocusID())
	}
	table, _ := findNode(tree.Root(), "z0/"+listID+"/view")
	if rows := table.Props["rows"].([]ochazukeui.TableRowSpec); len(rows) != 1 {
		t.Errorf("filter keeps %d rows, want 1", len(rows))
	}
}

func TestTerminalBadgesSetting(t *testing.T) {
	_, views, loader, _ := setup(t)
	ref := values.Ref{Kind: "pane", ID: "p1"}
	page, err := loader.Open(values.Route{View: "terminal", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := loader.Mount(page).WithTerminalBuffer(
		values.NewTerminalBuffer(ref.ID, []string{"shell output"}, nil, nil, values.Size{Width: 40, Height: 6}).
			WithStatus("Shell", true, "", ""),
	)
	region := page.Regions()[0]
	for _, enabled := range []bool{true, false} {
		projector := NewProjector(views, mapSettings{"terminal.badges": enabled})
		tree := projector.Project(screen)
		panel, found := findNode(tree.Root(), values.RegionNodeID(0, region.ID()))
		if !found || (len(panel.Badges) > 0) != enabled {
			t.Fatalf("terminal.badges=%t, panel badges=%+v", enabled, panel.Badges)
		}
		node, _ := findNode(tree.Root(), values.RegionViewID(0, region.ID()))
		if node.Kind != ochazukeui.KindTerminal || !slices.Equal(node.Props["lines"].([]string), []string{"shell output"}) {
			t.Fatalf("terminal.badges=%t changed the terminal output: %+v", enabled, node)
		}
	}
}

func TestFocusPreviewUsesFrameworkPresetMetadata(t *testing.T) {
	graph, views, _, _ := setup(t)
	presets := ochazukeui.FocusColorPresets()
	options := make([]string, len(presets))
	for i, preset := range presets {
		options[i] = preset.Name
	}
	graph.add("setting", "focus.color", values.Map{"options": options, "value": options[0]})
	page, err := NewLoader(graph, nil, views).Open(values.Route{View: "focus_preview"})
	if err != nil {
		t.Fatal(err)
	}
	region, _ := page.FocusedRegion()
	rows := region.Nav().VisibleItems().Items()
	if len(rows) != len(presets) {
		t.Fatalf("selector has %d rows, framework supplies %d", len(rows), len(presets))
	}
	for i, preset := range presets {
		row := rows[i]
		if row.Field("id").DisplayText() != preset.Name || row.Title() != preset.Label ||
			row.Field("description").DisplayText() != preset.Description {
			t.Errorf("row %d = %v, want %v", i+1, row.Raw(), preset.Name)
		}
	}
}
