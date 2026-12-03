package app

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// contextActionsFixture is a Show page of task with the focus on its child
// row, so the context chain is [child, task]. task has a ref field (parent),
// an outgoing relation (plan -> doc) and an incoming one (note -about->).
type contextActionsFixture struct {
	app                            *App
	driver                         *Driver
	parent, task, child, doc, note data.Record
}

func (f contextActionsFixture) chainID(rec data.Record) string {
	return "chain/" + data.RefText(rec.Ref())
}

func (f contextActionsFixture) relID(owner, rec data.Record) string {
	return "rel/" + data.RefText(owner.Ref()) + "/" + data.RefText(rec.Ref())
}

func setupContextActions(t *testing.T) contextActionsFixture {
	t.Helper()
	a, d := demo(t)
	f := contextActionsFixture{app: a, driver: d}
	f.parent = mkRec(t, a, data.KindTask, map[string]any{"title": "Chain parent"})
	f.task = mkRec(t, a, data.KindTask, map[string]any{"title": "Chain task", "parent": f.parent.Ref()})
	f.child = mkRec(t, a, data.KindTask, map[string]any{"title": "Chain child", "parent": f.task.Ref()})
	f.doc = mkRec(t, a, data.KindDocument, map[string]any{"title": "Chain doc"})
	f.note = mkRec(t, a, data.KindNote, map[string]any{"title": "Chain note", "body": "about the task"})
	for _, in := range []data.RelateInput{
		{From: f.task.Ref(), Kind: "plan", To: f.doc.Ref()},
		{From: f.note.Ref(), Kind: data.RelAbout, To: f.task.Ref()},
	} {
		if _, _, err := a.Store.Relate(in, User); err != nil {
			t.Fatal(err)
		}
	}
	ref := f.task.Ref()
	d.Send(core.CommandEvent{Command: core.Command{ID: views.CmdOpen, Target: &ref, Actor: User}})
	for range 60 {
		if sub, ok := a.subject(a.State(), core.Command{}); ok && sub == f.child.Ref() {
			return f
		}
		d.Keys("j")
	}
	t.Fatalf("could not focus the child row on the Show page of the task (focus %q)", a.Focus())
	return f
}

func setContextActionsSetting(a *App, name string, value any) {
	a.cfg.userSettings[name] = value
	a.reloadSettings()
	a.applySettings()
}

// selectTarget puts the level 1 selection on the row with id.
func selectTarget(t *testing.T, a *App, id string) {
	t.Helper()
	pm := a.activePicker(recordActionsModalID)
	if pm == nil {
		t.Fatalf("no level 1 picker (modal %q)", a.Modal())
	}
	selectPickerItemByID(pm.Model(), id)
	if it, ok := pm.Model().Focused(); !ok || it.ID != id {
		t.Fatalf("level 1 has no row %q: %v", id, pickerIDs(a, recordActionsModalID))
	}
	a.viewMemo.overlayGen++
}

func focusedTargetID(a *App) string {
	if pm := a.activePicker(recordActionsModalID); pm != nil {
		if it, ok := pm.Model().Focused(); ok {
			return it.ID
		}
	}
	return ""
}

func TestContextActionsListsChainAndDirectRelations(t *testing.T) {
	f := setupContextActions(t)
	a, d := f.app, f.driver

	chain := ui.ContextChain(a.View(a.State()), a.Focus(), a.Shell.AppFacts(a.State()))
	var subjects []core.Ref
	for _, fr := range chain {
		if fr.Subject != nil {
			subjects = append(subjects, *fr.Subject)
		}
	}
	// A node with a Ref also yields its trait.ref frame: one subject per record.
	subjects = slices.Compact(subjects)
	if want := []core.Ref{f.child.Ref(), f.task.Ref()}; !slices.Equal(subjects, want) {
		t.Fatalf("fixture context chain = %v, want %v", subjects, want)
	}

	d.Keys(";")
	if a.Modal() != recordActionsModalID || a.Mode() != ModePicker {
		t.Fatalf("; opened modal %q in mode %q", a.Modal(), a.Mode())
	}
	if sc := a.modals.Top().Scope(); sc != recordActionsTargetsScope {
		t.Fatalf("level 1 scope = %q, want %q", sc, recordActionsTargetsScope)
	}
	// The chain innermost first; under each item its ref fields, then its
	// relation edges in both directions.
	want := []string{
		f.chainID(f.child),
		f.relID(f.child, f.task),
		f.chainID(f.task),
		f.relID(f.task, f.parent),
		f.relID(f.task, f.doc),
		f.relID(f.task, f.note),
	}
	if got := pickerIDs(a, recordActionsModalID); !slices.Equal(got, want) {
		t.Fatalf("level 1 rows = %v\nwant %v", got, want)
	}
	items := a.activePicker(recordActionsModalID).Model().Items
	for i, wantRow := range []struct{ title, subtitle string }{
		{"Chain child", "focused · Task"},
		{"  └ Chain task", "parent · Task"},
		{"Chain task", "context · Task"},
		{"  └ Chain parent", "parent · Task"},
		{"  └ Chain doc", "plan → · Document"},
		{"  └ Chain note", "← about · Note"},
	} {
		// A noun's icon, when it has one, sits between the indent and the title.
		indent := strings.HasPrefix(wantRow.title, "  └ ")
		if strings.HasPrefix(items[i].Title, "  └ ") != indent || !strings.HasSuffix(items[i].Title, strings.TrimPrefix(wantRow.title, "  └ ")) {
			t.Errorf("row %d title = %q, want %q", i, items[i].Title, wantRow.title)
		}
		if items[i].Subtitle != wantRow.subtitle {
			t.Errorf("row %d subtitle = %q, want %q", i, items[i].Subtitle, wantRow.subtitle)
		}
	}
	if frame := d.Frame(); !strings.Contains(frame, "└ ") || !strings.Contains(frame, "Chain note") {
		t.Fatalf("level 1 does not draw the indented relations:\n%s", frame)
	}
	d.Keys("esc", "esc")

	// The limit caps the relations of each chain item and says what it left out.
	setContextActionsSetting(a, SetActionsContextRelationsLimit, 2)
	d.Keys(";")
	want = []string{f.chainID(f.child), f.relID(f.child, f.task), f.chainID(f.task), f.relID(f.task, f.parent), f.relID(f.task, f.doc)}
	if got := pickerIDs(a, recordActionsModalID); !slices.Equal(got, want) {
		t.Fatalf("level 1 rows at limit 2 = %v\nwant %v", got, want)
	}
	head := a.activePicker(recordActionsModalID).Model().Items[2]
	if len(head.Badges) != 1 || head.Badges[0].Text != "+1 more relations" {
		t.Fatalf("capped chain item badges = %+v", head.Badges)
	}
	d.Keys("esc", "esc")

	for value, wantLimit := range map[int]int{0: minContextRelationsLimit, -3: minContextRelationsLimit, 999: maxContextRelationsLimit, 12: 12} {
		setContextActionsSetting(a, SetActionsContextRelationsLimit, value)
		if got := a.contextRelationsLimit(); got != wantLimit {
			t.Errorf("limit setting %d clamps to %d, want %d", value, got, wantLimit)
		}
	}
}

func TestContextActionsDrillAndStepBack(t *testing.T) {
	f := setupContextActions(t)
	a, d := f.app, f.driver
	d.Keys(";")

	targets := []struct {
		name string
		id   string
		rec  data.Record
	}{
		{"chain item", f.chainID(f.task), f.task},
		{"direct relation", f.relID(f.task, f.doc), f.doc},
	}
	backs := [][]string{{"h"}, {"left"}, {"esc", "esc"}} // esc is doubled by the modal escape guard
	for _, tgt := range targets {
		for i, drill := range []string{"l", "right", "enter"} {
			back := backs[i]
			selectTarget(t, a, tgt.id)
			d.Keys(drill)
			if a.Modal() != recordActionsVerbsModalID || a.Mode() != ModePicker {
				t.Fatalf("%s: %s opened modal %q in mode %q", tgt.name, drill, a.Modal(), a.Mode())
			}
			if sc := a.modals.Top().Scope(); sc != recordActionsVerbsScope {
				t.Fatalf("level 2 scope = %q, want %q", sc, recordActionsVerbsScope)
			}
			if !a.modals.Has(recordActionsModalID) {
				t.Fatalf("%s: %s dropped level 1 from the stack", tgt.name, drill)
			}
			verbs := a.activePicker(recordActionsVerbsModalID).Model()
			if verbs.Title != "Actions · "+a.title(tgt.rec.Ref()) {
				t.Fatalf("%s: level 2 title = %q", tgt.name, verbs.Title)
			}
			wantIDs := make([]string, 0, len(verbs.Items))
			for _, it := range a.recordActionItems(a.State(), tgt.rec.Ref()) {
				wantIDs = append(wantIDs, it.ID)
			}
			gotIDs := pickerIDs(a, recordActionsVerbsModalID)
			slices.Sort(wantIDs)
			slices.Sort(gotIDs)
			if len(gotIDs) == 0 || !slices.Equal(gotIDs, wantIDs) {
				t.Fatalf("%s: level 2 actions = %v\nwant the actions of the highlighted record %v", tgt.name, gotIDs, wantIDs)
			}

			d.Keys(back...)
			if a.Modal() != recordActionsModalID || a.Mode() != ModePicker {
				t.Fatalf("%s: %v left modal %q in mode %q, want level 1", tgt.name, back, a.Modal(), a.Mode())
			}
			if got := focusedTargetID(a); got != tgt.id {
				t.Fatalf("%s: %v returned to row %q, want %q", tgt.name, back, got, tgt.id)
			}
		}
	}
}

func TestContextActionsRunOnHighlightedRef(t *testing.T) {
	f := setupContextActions(t)
	a, d := f.app, f.driver

	// The parent is neither focused nor in the chain: it is a relation of the
	// enclosing task. The action must run on it and on nothing else.
	d.Keys(";")
	selectTarget(t, a, f.relID(f.task, f.parent))
	d.Keys("l", "/")
	d.Type("record.star")
	d.Keys("enter")
	if a.Modal() != "" || a.modals.Len() != 0 {
		t.Fatalf("running an action left modal %q open (stack %v)", a.Modal(), a.modals.IDs())
	}
	for _, c := range []struct {
		rec     data.Record
		starred bool
	}{{f.parent, true}, {f.task, false}, {f.child, false}} {
		rec, err := a.Store.Get(c.rec.Ref())
		if err != nil || rec.IsStarred() != c.starred {
			t.Fatalf("%s starred = %v (err %v), want %v", c.rec.Text("title"), rec != nil && rec.IsStarred(), err, c.starred)
		}
	}

	// The same from a chain item that is not the focused record.
	d.Keys(";")
	selectTarget(t, a, f.chainID(f.task))
	d.Keys("enter", "/")
	d.Type("record.star")
	d.Keys("enter")
	if rec, err := a.Store.Get(f.task.Ref()); err != nil || !rec.IsStarred() || a.Modal() != "" {
		t.Fatalf("action on the enclosing chain item: starred=%v err=%v modal=%q", rec != nil && rec.IsStarred(), err, a.Modal())
	}
	if rec, _ := a.Store.Get(f.child.Ref()); rec.IsStarred() {
		t.Fatal("the focused record was starred instead of the highlighted one")
	}
}

func TestContextActionsOptOutRestoresDirectPicker(t *testing.T) {
	f := setupContextActions(t)
	a, d := f.app, f.driver
	setContextActionsSetting(a, SetActionsContextChainPicker, false)

	d.Keys(";")
	if a.Modal() != recordActionsModalID || a.modals.Len() != 1 {
		t.Fatalf("; opened %q (stack %v)", a.Modal(), a.modals.IDs())
	}
	ids := pickerIDs(a, recordActionsModalID)
	if !slices.Contains(ids, views.CmdStar) || slices.ContainsFunc(ids, func(id string) bool { return strings.HasPrefix(id, "chain/") }) {
		t.Fatalf("opted out, ; lists %v, want the actions of the focused record", ids)
	}
	d.Keys("/")
	d.Type("record.star")
	d.Keys("enter")
	if rec, err := a.Store.Get(f.child.Ref()); err != nil || !rec.IsStarred() || a.Modal() != "" {
		t.Fatalf("opted out, the action did not run on the focused record: starred=%v err=%v modal=%q", rec != nil && rec.IsStarred(), err, a.Modal())
	}
}

func TestContextActionsWithoutSubject(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a, err := New(store, Options{ConfigDir: t.TempDir(), FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	d := NewDriver(a, 120, 36)
	if chain := a.contextActionChain(a.State(), core.Command{}); len(chain) != 0 {
		t.Fatalf("an empty workspace has a context chain: %v", chain)
	}
	d.Keys(";")
	if a.Modal() != "" || a.Status() != "no focused record" {
		t.Fatalf("; with no record: modal=%q status=%q", a.Modal(), a.Status())
	}
}
