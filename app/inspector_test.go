package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/configsources"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

func runVerb(d *Driver, id string, args map[string]any) {
	d.Send(core.CommandEvent{Command: core.Command{ID: id, Args: args, Actor: User}})
}

func chainRoles(chain []subjectEntry) map[string][]core.Ref {
	out := map[string][]core.Ref{}
	for _, e := range chain {
		out[e.Role] = append(out[e.Role], e.Ref)
	}
	return out
}

// The subject chain at a focused task row: the task, the row's item, the
// table node, its component and traits, then the outer frames' nodes; ; lists
// the same records as before (the chain filtered to records).
func TestInspectSubjectChainRecordAndItem(t *testing.T) {
	a, task := viewApp(t)
	s := a.Shell.State
	chain := a.subjectChain(s, core.Command{}, "")
	roles := chainRoles(chain)
	if len(roles[subjectRoleRecord]) == 0 || roles[subjectRoleRecord][0] != task {
		t.Fatalf("first record %v, want %v (chain %v)", roles[subjectRoleRecord], task, chain)
	}
	if len(roles[subjectRoleItem]) != 1 || !strings.Contains(roles[subjectRoleItem][0].ID, "#") {
		t.Fatalf("item entries %v", roles[subjectRoleItem])
	}
	if len(roles[subjectRoleNode]) < 2 || len(roles[subjectRoleComponent]) != 1 || len(roles[subjectRoleTrait]) == 0 {
		t.Fatalf("node %v component %v traits %v", roles[subjectRoleNode], roles[subjectRoleComponent], roles[subjectRoleTrait])
	}
	itemAt := slices.IndexFunc(chain, func(e subjectEntry) bool { return e.Role == subjectRoleItem })
	nodeAt := slices.IndexFunc(chain, func(e subjectEntry) bool { return e.Role == subjectRoleNode })
	if itemAt > nodeAt || !strings.HasPrefix(chain[itemAt].Ref.ID, chain[nodeAt].Ref.ID+"#") {
		t.Fatalf("item %v should come before and inside node %v", chain[itemAt], chain[nodeAt])
	}
	if got, want := a.contextActionChain(s, core.Command{}), subjectRefs(chain, subjectRoleRecord); !slices.Equal(got, want) {
		t.Fatalf("; chain %v, want the chain's records %v", got, want)
	}
}

// A focused ref-valued property puts the record it points at and the field
// holding it first; the inspector opens on the referenced record.
func TestInspectSubjectChainRefCell(t *testing.T) {
	a, _ := definitionApp(t)
	parent, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "the parent"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	child, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "the child", "parent": map[string]any{"kind": data.KindTask, "id": parent.ID}}}, User)
	if err != nil {
		t.Fatal(err)
	}
	d := NewDriver(a, 120, 40)
	a.Shell.State = a.openRecordPage(a.Shell.State, child.Ref(), "parent")
	chain := uniqueSubjects(a.subjectChain(a.Shell.State, core.Command{}, ""))
	if len(chain) < 3 || chain[0].Ref != parent.Ref() || chain[0].Role != subjectRoleRef ||
		chain[1].Ref != (core.Ref{Kind: kindField, ID: "task.parent"}) ||
		!slices.ContainsFunc(chain, func(e subjectEntry) bool { return e.Ref == child.Ref() && e.Role == subjectRoleRecord }) {
		t.Fatalf("chain at the parent cell: %v", chain)
	}
	runVerb(d, CmdRecordInspect, nil)
	if a.nav.recordPageRef == nil || *a.nav.recordPageRef != parent.Ref() {
		t.Fatalf("inspector opened on %v, want the referenced %v", a.nav.recordPageRef, parent.Ref())
	}
}

// A node ref inspects that element: the chain starts at the node, then its
// component and traits; ( and ) step along it.
func TestInspectNodeRefAndSteps(t *testing.T) {
	a, _ := viewApp(t)
	d := NewDriver(a, 120, 40)
	focus := a.Shell.State.ActiveFrame().FocusID
	nodeRef := core.Ref{Kind: kindNode, ID: focus}
	runVerb(d, CmdRecordInspect, map[string]any{"ref": data.RefText(nodeRef)})
	if !a.inspectorOpen(a.Shell.State) || a.insp.chain[0].Ref != nodeRef || *a.nav.recordPageRef != nodeRef {
		t.Fatalf("inspector on %v, chain %v", a.nav.recordPageRef, a.insp.chain)
	}
	if a.insp.chain[1].Role != subjectRoleComponent && a.insp.chain[1].Role != subjectRoleRecord {
		t.Fatalf("after the node: %v", a.insp.chain[1])
	}
	d.Keys(")")
	if a.insp.pos != 1 || *a.nav.recordPageRef != a.insp.chain[1].Ref {
		t.Fatalf(") stepped to %d (%v)", a.insp.pos, a.nav.recordPageRef)
	}
	d.Keys("(")
	if a.insp.pos != 0 {
		t.Fatalf("( stepped back to %d (status %q)", a.insp.pos, a.status)
	}
	d.Keys("(")
	if a.insp.pos != len(a.insp.chain)-1 {
		t.Fatalf("( ( from 1 wrapped to %d, want %d", a.insp.pos, len(a.insp.chain)-1)
	}
}

// inspect.subject: record opens on the nearest record, node on the element.
// inspect.subjectStrip: on draws the chain as tabs, off draws the page alone.
// inspect.placement: opposite docks it at inspect.widthPct, center keeps
// the record page's size.
func TestInspectSettings(t *testing.T) {
	a, task := viewApp(t)
	d := NewDriver(a, 120, 40)
	inspect := func() ui.ViewNode {
		a.Shell.State.Modals = nil
		a.modals = nil
		runVerb(d, CmdRecordInspect, nil)
		return a.View(a.Shell.State)
	}
	setAppSetting(a, SetInspectSubject, "record")
	root := inspect()
	if *a.nav.recordPageRef != task || root.Find(recordPagePrefix+inspectStripID) == nil {
		t.Fatalf("subject record: on %v, strip drawn %v", a.nav.recordPageRef, root.Find(recordPagePrefix+inspectStripID) != nil)
	}
	setAppSetting(a, SetInspectSubject, "node")
	setAppSetting(a, SetInspectSubjectStrip, false)
	root = inspect()
	if a.nav.recordPageRef.Kind != kindNode || root.Find(recordPagePrefix+inspectStripID) != nil {
		t.Fatalf("subject node: on %v, strip drawn %v", a.nav.recordPageRef, root.Find(recordPagePrefix+inspectStripID) != nil)
	}
	setAppSetting(a, SetInspectPlacement, "opposite")
	if lay := a.inspectorLayout(); lay.Placement != "opposite" || lay.WidthPct != defaultInspectWidth || lay.AnchorID == "" {
		t.Fatalf("opposite layout %+v", lay)
	}
	setAppSetting(a, SetInspectPlacement, "center")
	inspect()
	if lay := a.inspectorLayout(); lay.Placement != "center" || lay.WidthPct != 0 || lay.HeightPct != 0 {
		t.Fatalf("center layout %+v", lay)
	}
}

func viewTitle(a *App, id string) string {
	root := a.View(a.Shell.State)
	if n := root.Find(id); n != nil {
		return n.Title
	}
	return "<not drawn>"
}

// tweakedNode is a drawn node with an ID and a title, as the presenter
// built it, with the node records read into the store's served cache (as a
// page showing them reads them).
func tweakedNode(t *testing.T, a *App) string {
	t.Helper()
	a.externalRecords(kindNode)
	a.WaitBackground()
	a.Shell.Update(wakeMsg())
	for _, d := range a.drawnNodes() {
		if d.n.ID != "" && d.n.Title != "" && !strings.HasPrefix(d.n.ID, "modal.") {
			return d.n.ID
		}
	}
	t.Fatal("no titled node drawn")
	return ""
}

// A node edit writes an override rule into the active tweak and the next
// frame shows it; u undoes it. tweak.enabled off draws the presenter's tree.
func TestTweakEditShowsNextFrameAndUndoes(t *testing.T) {
	a, _ := viewApp(t)
	d := NewDriver(a, 120, 40)
	id := tweakedNode(t, a)
	before := viewTitle(a, id)
	runStandard(d, "record.prop.set", core.Ref{Kind: kindNode, ID: id}, map[string]any{"prop": "title", "value": "Tweaked title"})
	if got := viewTitle(a, id); got != "Tweaked title" {
		t.Fatalf("title after the node edit %q, want the tweak's", got)
	}
	raw, err := os.ReadFile(filepath.Join(a.opts.ConfigDir, configsources.TweaksFileName))
	if err != nil || strings.Count(string(raw), `"title"`) != 1 || strings.Contains(string(raw), `"focused"`) {
		t.Fatalf("tweaks.json should hold only the title change: %s (%v)", raw, err)
	}
	setAppSetting(a, SetTweakEnabled, false)
	if got := viewTitle(a, id); got != before {
		t.Fatalf("tweak.enabled off draws %q, want %q", got, before)
	}
	setAppSetting(a, SetTweakEnabled, true)
	d.Keys("u")
	if got := viewTitle(a, id); got != before {
		t.Fatalf("u left %q, want %q", got, before)
	}
}

// P on a node's page publishes the active tweak (savedRules = rules); D
// discards later edits back to the published rules.
func TestTweakPublishAndDiscardFromNodePage(t *testing.T) {
	a, _ := viewApp(t)
	d := NewDriver(a, 120, 40)
	id := tweakedNode(t, a)
	node := core.Ref{Kind: kindNode, ID: id}
	settle := func() { // the served records are read again in the background, as between two key presses
		a.View(a.Shell.State)
		a.WaitBackground()
		a.Shell.Update(wakeMsg())
	}
	patch := func(title string) {
		runStandard(d, "record.prop.set", node, map[string]any{"prop": "title", "value": title})
		settle()
	}
	field := func(name string) any {
		recs, err := a.tweaks().Records(configsources.TweakSourceName)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			if r.ID == configsources.WorkingTweak {
				return r.Fields[name]
			}
		}
		return nil
	}
	patch("Published title")
	runVerb(d, CmdRecordInspect, map[string]any{"ref": data.RefText(node)})
	settle()
	d.Keys("P")
	settle()
	if field(configsources.TweakDirty) != false {
		t.Fatalf("after P: dirty %v, rules %v, saved %v (status %q)", field(configsources.TweakDirty), field(configsources.TweakRules), field(configsources.TweakSavedRules), a.status)
	}
	patch("Draft title")
	if field(configsources.TweakDirty) != true {
		t.Fatal("an edit after publishing is not dirty")
	}
	settle()
	d.Keys("D")
	settle()
	if field(configsources.TweakDirty) != false || viewTitle(a, id) != "Published title" {
		t.Fatalf("after D: dirty %v, title %q", field(configsources.TweakDirty), viewTitle(a, id))
	}
}
