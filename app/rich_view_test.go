package app

import (
	"encoding/json"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/query"
	"ofam.dev/ochazuke/ui"
)

// richFixture is a store with records of two nouns tagged A, C and G, and
// an agent's Rich view page (ui.create_page) over every noun grouped by
// kind, then tag A|C|G: the owner's reference case.
type richFixture struct {
	t    *testing.T
	a    *App
	d    *Driver
	task data.Record
	page string
	tree string
}

const richTestQuery = "@group:kind,tag=A|C|G"

func newRichFixture(t *testing.T) *richFixture {
	t.Helper()
	a, d := liveApp(t, false, Options{})
	f := &richFixture{t: t, a: a, d: d, page: "rich-owner", tree: "rich-owner/rich.tree"}
	create := func(kind, title string, tags ...string) data.Record {
		rec, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: map[string]any{"title": title}}, User)
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range tags {
			if _, err := a.Store.Tag(rec.Ref(), tag, User); err != nil {
				t.Fatal(err)
			}
		}
		return *rec
	}
	f.task = create(data.KindTask, "Rich view work")
	create(data.KindRun, "run alpha", "A")
	create(data.KindRun, "run gamma", "G")
	create(data.KindTask, "task both", "C", "A")
	create(data.KindTask, "task bare")
	root := map[string]any{
		"id": "rich-owner/rich.panel", "kind": "panel", "scope": "rich", "border": true, "title": "Owner rich view",
		"children": []any{map[string]any{
			"id": f.tree, "kind": "tree", "focusable": true, "traits": []any{"nav", "scroll", "filter", "select", "fold"},
			"props": map[string]any{
				"noun": "", "query": richTestQuery, "groupPlacement": "root",
				"guideStyleSetting": "rich.guideStyle", "branchTonesSetting": "rich.branchTones",
				"branchGlyphsSetting": "rich.branchGlyphs", "gapBranchesSetting": "rich.gaps",
				"emptyGroupsSetting": "rich.emptySections", "surfaceSetting": "rich.surface",
				"saveQuerySetting": "rich.saveGrouping", "exportBranches": "headings",
			},
		}},
	}
	raw, _ := json.Marshal(map[string]any{"slug": f.page, "title": "Owner rich view", "pageKind": "app", "task": f.task.ID, "root": root})
	if _, err := a.Router.Call(t.Context(), core.Actor{Kind: "agent", ID: "worker-1"}, mcpui.ToolCreatePage, raw); err != nil {
		t.Fatal(err)
	}
	wake(d)
	d.Send(core.CommandEvent{Command: core.Command{ID: core.CmdPageOpen, Args: map[string]any{"id": f.page}, Actor: User}})
	if a.Space() != f.page {
		t.Fatalf("page.open %s landed on %q", f.page, a.Space())
	}
	return f
}

// set changes a setting and redraws.
func (f *richFixture) set(name string, value any) {
	f.t.Helper()
	f.a.cfg.userSettings[name] = value
	f.a.reloadSettings()
	wake(f.d)
}

// node is the page's drawn tree node (or what replaced it).
func (f *richFixture) node() ui.ViewNode {
	f.t.Helper()
	root, ok := f.a.renderDataPage(f.page, f.a.State())
	if !ok {
		f.t.Fatalf("page %s does not render", f.page)
	}
	n := root.Find(f.tree)
	if n == nil {
		f.t.Fatalf("no node %s on the page", f.tree)
	}
	return *n
}

// richSections reads the frame's section headings (rows with the group
// icon) as each top-level section's label and the labels of the sections
// inside it, in drawing order.
func richSections(frame string) (order []string, inner map[string][]string) {
	inner = map[string][]string{}
	top, cur := -1, ""
	for _, line := range strings.Split(frame, "\n") {
		col := strings.Index(line, "⊞ ")
		if col < 0 {
			continue
		}
		fields := strings.Fields(line[col+len("⊞ "):])
		if len(fields) == 0 {
			continue
		}
		if top < 0 || col <= top {
			top, cur = col, fields[0]
			order = append(order, cur)
			continue
		}
		inner[cur] = append(inner[cur], fields[0])
	}
	return order, inner
}

// richGapRows counts the blank rows between nested sections: rows that
// hold nothing but a section rail (the blank row before a top-level item has
// no rail and is the tree's own, drawn whatever rich.gaps says).
func richGapRows(frame string) int {
	n := 0
	for _, line := range strings.Split(frame, "\n") {
		body := strings.Trim(line, "┃ ")
		if strings.HasPrefix(line, "┃") && body != "" && strings.Trim(body, "│ ") == "" {
			n++
		}
	}
	return n
}

// TestRichViewKindThenTagSections is the owner's reference case: H1 is each
// noun, H2 the tags A, C and G in that order (an empty one skipped, records
// with none of them under "other"), the records inside, with the Rich
// view's look: a rail per section, a tone per depth with the first
// inverted, and a blank line between sections.
func TestRichViewKindThenTagSections(t *testing.T) {
	f := newRichFixture(t)
	frame := f.d.Frame()
	_, inner := richSections(frame)
	for kind, want := range map[string][]string{"run": {"A", "G"}, "task": {"A", "C", "other"}} {
		if got := strings.Join(inner[kind], " "); got != strings.Join(want, " ") {
			t.Fatalf("%s sections = %q, want %q\n%s", kind, got, want, frame)
		}
	}
	if !strings.Contains(frame, "task both") || strings.Count(frame, "task both") != 2 {
		t.Fatalf("a record tagged A and C is drawn once per section:\n%s", frame)
	}
	// A tag reads as its one label for grouping (not kind:id, id and title).
	pt, _ := f.a.pageTreeFor(f.tree)
	for i, rec := range pt.source.recs {
		if rec.Text("title") != "task both" {
			continue
		}
		v, _ := pt.source.values[i]["tag"].(query.Value)
		if strings.Join(v.Texts, " ") != "c a" && strings.Join(v.Texts, " ") != "a c" {
			t.Fatalf("task both's tag values = %q, want the labels a and c", v.Texts)
		}
	}
	if richGapRows(frame) == 0 {
		t.Fatalf("no blank row between sections:\n%s", frame)
	}
	n := f.node()
	if n.Props["guideStyle"] != "bar" || n.Props["gapBranches"] != true {
		t.Fatalf("look props: guideStyle %v gapBranches %v", n.Props["guideStyle"], n.Props["gapBranches"])
	}
	if tones, _ := n.Props["branchTones"].([]string); len(tones) != 6 || tones[0] != "rich.heading.1" || tones[1] != "heading.2" {
		t.Fatalf("branchTones = %#v", n.Props["branchTones"])
	}
	// A redraw with no store change does not search again; a write does.
	searches := f.a.richTreeSearches(f.tree)
	wake(f.d)
	f.node()
	if got := f.a.richTreeSearches(f.tree); got != searches {
		t.Fatalf("a redraw searched again: %d -> %d", searches, got)
	}
	if _, _, err := f.a.Store.Create(data.CreateInput{Kind: data.KindRun, Fields: map[string]any{"title": "run late"}}, User); err != nil {
		t.Fatal(err)
	}
	f.node()
	if got := f.a.richTreeSearches(f.tree); got != searches+1 {
		t.Fatalf("a new run did not search again: %d -> %d", searches, got)
	}
}

// One test per Rich view setting value.
func TestRichViewSettings(t *testing.T) {
	f := newRichFixture(t)
	for _, style := range []string{"bar", "branch", "none"} {
		f.set("rich.guideStyle", style)
		if got := f.node().Props["guideStyle"]; got != style {
			t.Fatalf("rich.guideStyle=%s draws %v", style, got)
		}
	}
	f.set("rich.gaps", false)
	if n := richGapRows(f.d.Frame()); n != 0 {
		t.Fatalf("rich.gaps=false still draws %d blank rows", n)
	}
	f.set("rich.gaps", true)
	f.set("rich.emptySections", "show")
	if _, inner := richSections(f.d.Frame()); strings.Join(inner["task"], " ") != "A C G other" {
		t.Fatalf("rich.emptySections=show: task sections %q", inner["task"])
	}
	f.set("rich.emptySections", "skip")
	f.set("rich.surface", mtmconfig.TreeSurfaceMarkdown)
	n := f.node()
	md, _ := n.Props["markdown"].(string)
	if n.Kind != ui.KindMarkdown || !strings.Contains(md, "\n# ⊞ run") || !strings.Contains(md, "\n## ⊞ A") {
		t.Fatalf("rich.surface=markdown: kind %s\n%s", n.Kind, md)
	}
	f.set("rich.surface", mtmconfig.TreeSurfaceTree)
	if n := f.node(); n.Kind != ui.KindTree {
		t.Fatalf("rich.surface=tree draws %s", n.Kind)
	}

	// rich.saveGrouping: b regroups at once; on, the page keeps the new
	// query (a restart reads it); off, only this session has it.
	for _, save := range []bool{false, true} {
		f.set("rich.saveGrouping", save)
		f.d.Keys("b")
		m, ok := f.a.activeZeroFieldModal()
		if !ok || m.draft.Mode != data.QueryModeGroup {
			t.Fatalf("b opened %q", f.a.Modal())
		}
		f.d.Keys("<")
		f.d.Keys("esc")
		order, _ := richSections(f.d.Frame())
		if len(order) == 0 || (order[0] != "A" && order[0] != "C" && order[0] != "G" && order[0] != "other") {
			t.Fatalf("saveGrouping=%v: regroup did not put tags first: %v", save, order)
		}
		pages, err := f.a.Store.Query(data.Query{Kind: data.KindPage, FilterField: "slug", Query: f.page})
		if err != nil || len(pages.Items) != 1 {
			t.Fatalf("page record: %v %v", pages, err)
		}
		saved, _ := mtmconfig.PageFromRecord(pages.Items[0])
		props, _, _ := mtmconfig.BoundPageTree(*saved.Root.Find(f.tree))
		if got := strings.HasPrefix(props.Query, "@group:tag"); got != save {
			t.Fatalf("saveGrouping=%v: stored query %q", save, props.Query)
		}
		f.d.Keys("b", "<", "esc") // back to kind first for the next round
	}
}

// r on a section heading writes a note to the page's task (the agent that
// published it); on a task row the task's own r answers for that task.
func TestRichViewNoteReachesThePageAgent(t *testing.T) {
	f := newRichFixture(t)
	f.d.Keys("r")
	if f.a.Modal() != taskNoteComposerModalID {
		t.Fatalf("r on a heading opened %q (status %q)", f.a.Modal(), f.a.Status())
	}
	m, _ := f.a.modals.Top().(*richComposerModal)
	if m == nil || !strings.Contains(m.spec.Title, f.task.Text("title")) {
		t.Fatalf("the note does not go to the page's task %q: %+v", f.task.Text("title"), m)
	}
	f.d.Keys("esc")
}
