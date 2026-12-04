package app

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// run dispatches one command the way a binding with args does.
func runCmd(d *Driver, id string, args map[string]any) {
	d.Send(core.CommandEvent{Command: core.Command{ID: id, Args: args, Actor: User}})
}

func listMembers(t *testing.T, a *App, list core.Ref, depth int) []core.Ref {
	t.Helper()
	refs, err := a.Store.Members(list, depth)
	if err != nil {
		t.Fatal(err)
	}
	return refs
}

func starred(t *testing.T, a *App, ref core.Ref) bool {
	t.Helper()
	rec, err := a.Store.GetCurrent(ref)
	if err != nil {
		t.Fatalf("%s: %v", data.RefText(ref), err)
	}
	return rec.StarStatus == data.StarStarred
}

// TestListAcceptance is the owner's acceptance: make a list, add records of
// three nouns (one a served definition) to it, pass it to two verbs that
// each act on every member, and take the second run back with one u.
func TestListAcceptance(t *testing.T) {
	a, d, served := servedFixture(t) // fake.thing:a is a record its source serves
	runCmd(d, "list.new", map[string]any{"name": "Errands"})
	rec, err := a.Store.GetByField("list", "name", "Errands")
	if err != nil {
		t.Fatalf("list.new made no list (status %q): %v", a.Status(), err)
	}
	list := rec.Ref()
	task := mkRec(t, a, data.KindTask, map[string]any{"title": "buy milk"}).Ref()
	note := mkRec(t, a, data.KindNote, map[string]any{"title": "receipt"}).Ref()
	runCmd(d, "record.list.add", map[string]any{"list": data.RefText(list), "over": []any{data.RefText(task), data.RefText(note), data.RefText(served)}})
	if got, want := listMembers(t, a, list, 1), []core.Ref{task, note, served}; !slices.Equal(got, want) {
		t.Fatalf("members %v, want %v (status %q)", got, want, a.Status())
	}

	runCmd(d, "record.star", map[string]any{"over": data.RefText(list)})
	if !strings.Contains(a.Status(), "3 of 3 members") {
		t.Fatalf("star over the list: status %q", a.Status())
	}
	for _, ref := range []core.Ref{task, note, served} {
		if !starred(t, a, ref) {
			t.Fatalf("%s not starred by record.star over the list", data.RefText(ref))
		}
	}

	runCmd(d, "record.tag", map[string]any{"tag": "errand", "over": data.RefText(list)})
	tagged := func(ref core.Ref) bool {
		rels, err := a.Store.Related(ref, data.RelTag, data.Outgoing)
		if err != nil {
			t.Fatal(err)
		}
		return len(rels) > 0
	}
	for _, ref := range []core.Ref{task, note, served} {
		if !tagged(ref) {
			t.Fatalf("%s not tagged by record.tag over the list (status %q)", data.RefText(ref), a.Status())
		}
	}
	d.Keys("u")
	for _, ref := range []core.Ref{task, note, served} {
		if tagged(ref) {
			t.Fatalf("one u left %s tagged (status %q)", data.RefText(ref), a.Status())
		}
		if !starred(t, a, ref) {
			t.Fatalf("one u also took back the star run on %s", data.RefText(ref))
		}
	}
	d.Keys("ctrl+r")
	for _, ref := range []core.Ref{task, note, served} {
		if !tagged(ref) {
			t.Fatalf("one ctrl+r did not put the tag back on %s (status %q)", data.RefText(ref), a.Status())
		}
	}
}

// TestListOverDepthAndOrder: a verb over a list runs on its direct members
// (a nested list is one member, starred itself, its members untouched)
// unless overDepth asks for more; list.member.move reorders.
func TestListOverDepthAndOrder(t *testing.T) {
	a, d := demo(t)
	outer := mkRec(t, a, "list", map[string]any{"name": "outer"}).Ref()
	inner := mkRec(t, a, "list", map[string]any{}).Ref()
	task := mkRec(t, a, data.KindTask, map[string]any{"title": "t"}).Ref()
	note := mkRec(t, a, data.KindNote, map[string]any{"title": "n"}).Ref()
	runCmd(d, "record.list.add", map[string]any{"list": data.RefText(outer), "over": []any{data.RefText(task), data.RefText(inner)}})
	runCmd(d, "list.member.add", map[string]any{"from": data.RefText(inner), "record": data.RefText(note)})
	if got := listMembers(t, a, inner, 1); !slices.Equal(got, []core.Ref{note}) {
		t.Fatalf("list.member.add: inner holds %v (status %q)", got, a.Status())
	}
	runCmd(d, "record.star", map[string]any{"over": data.RefText(outer)})
	if !starred(t, a, task) || !starred(t, a, inner) || starred(t, a, note) {
		t.Fatalf("depth 1: task %v inner %v note %v (status %q)", starred(t, a, task), starred(t, a, inner), starred(t, a, note), a.Status())
	}
	runCmd(d, "record.star", map[string]any{"over": data.RefText(outer), "overDepth": 0})
	if !starred(t, a, note) {
		t.Fatalf("overDepth 0 did not reach the nested list's member (status %q)", a.Status())
	}
	runCmd(d, "list.member.move", map[string]any{"from": data.RefText(outer), "record": data.RefText(inner), "where": "top"})
	if got := listMembers(t, a, outer, 1); !slices.Equal(got, []core.Ref{inner, task}) {
		t.Fatalf("after move: %v (status %q)", got, a.Status())
	}
}

// TestListRunPicksAVerb: list.run (g | on a list) opens the verb picker
// with the list as the over argument; the verb picked runs on each member.
func TestListRunPicksAVerb(t *testing.T) {
	a, d := demo(t)
	list := mkRec(t, a, "list", map[string]any{"name": "picked"}).Ref()
	task := mkRec(t, a, data.KindTask, map[string]any{"title": "x"}).Ref()
	note := mkRec(t, a, data.KindNote, map[string]any{"title": "y"}).Ref()
	runCmd(d, "record.list.add", map[string]any{"list": data.RefText(list), "over": []any{data.RefText(task), data.RefText(note)}})
	d.Send(core.CommandEvent{Command: core.Command{ID: "list.run", Target: &list, Source: "palette", Actor: User}})
	if a.Modal() != pickerVerbsVerbModal {
		t.Fatalf("list.run opened %q (status %q)", a.Modal(), a.Status())
	}
	pm := a.activePicker(pickerVerbsVerbModal).Model()
	pm.SetMatchMode("regex")
	pm.SetQuery(`^record\.star$`)
	d.Keys("enter")
	if !starred(t, a, task) || !starred(t, a, note) {
		t.Fatalf("the picked verb did not run on every member (status %q, modal %q)", a.Status(), a.Modal())
	}
}

// TestUnnamedListLabel: a list with no name reads as its presentation's
// empty label, never a bare id.
func TestUnnamedListLabel(t *testing.T) {
	a, _ := demo(t)
	rec := mkRec(t, a, "list", map[string]any{})
	schema := a.schema("list")
	got := a.Store.Presentations().Resolve(rec, schema, data.FormRow).Label
	if want := "Unnamed list " + rec.ID; got != want {
		t.Fatalf("label %q, want %q", got, want)
	}
}

// TestMarkedListBothWays: adding a record to the Marked list marks it, and
// a verb over Marked runs on every marked record.
func TestMarkedListBothWays(t *testing.T) {
	a, d := demo(t)
	if _, err := a.Store.EnsureSeedRecords(User); err != nil {
		t.Fatal(err)
	}
	marked := core.Ref{Kind: "list", ID: "marked"}
	x := mkRec(t, a, data.KindNote, map[string]any{"title": "x"}).Ref()
	y := mkRec(t, a, data.KindTask, map[string]any{"title": "y"}).Ref()
	if _, err := a.Store.Mark(y, User); err != nil {
		t.Fatal(err)
	}
	runCmd(d, "record.list.add", map[string]any{"list": data.RefText(marked), "to": data.RefText(x)})
	if ok, _ := a.Store.IsMarked(x); !ok {
		t.Fatalf("adding to Marked did not mark (status %q)", a.Status())
	}
	runCmd(d, "record.star", map[string]any{"over": data.RefText(marked)})
	if !starred(t, a, x) || !starred(t, a, y) {
		t.Fatalf("star over Marked missed a marked record (status %q)", a.Status())
	}
}

// TestEveryRecordVerbTakesOver: every verb in the catalog that acts on a
// record (a ref param, or meta.record) takes a list as its over argument
// through the one dispatcher mechanism: over an empty list it says so and
// runs nothing.
func TestEveryRecordVerbTakesOver(t *testing.T) {
	a, d := demo(t)
	empty := data.RefText(mkRec(t, a, "list", map[string]any{"name": "empty"}).Ref())
	var missed []string
	checked := 0
	for _, spec := range CommandSpecs() {
		takesRecord := spec.Meta["record"] == true || slices.ContainsFunc(spec.Params, func(p core.ParamSpec) bool { return p.Type == core.ParamRef })
		if !takesRecord {
			continue
		}
		checked++
		a.say("")
		d.Send(core.CommandEvent{Command: core.Command{ID: spec.ID, Args: map[string]any{"over": empty}, Source: "mcp", Actor: User}})
		if !strings.Contains(a.Status(), "no members to run on") {
			missed = append(missed, spec.ID+" ("+a.Status()+")")
		}
		if a.Modal() != "" {
			d.Keys("esc")
		}
	}
	if checked < 20 {
		t.Fatalf("only %d record verbs found in the catalog", checked)
	}
	if len(missed) > 0 {
		t.Fatalf("%d of %d record verbs did not take over through the dispatcher:\n%s", len(missed), checked, strings.Join(missed, "\n"))
	}
}

// TestListAddKey: g + on a focused record asks for the list (a missing
// required arg opens the argument form, whose list field picks from every
// list), and the same command with the list given adds the focused record
// through over: $selection.
func TestListAddKey(t *testing.T) {
	a, d := demo(t)
	list := mkRec(t, a, "list", map[string]any{"name": "Reading"}).Ref()
	task := mkRec(t, a, data.KindTask, map[string]any{"title": "read the plan"})
	browseTo(t, a, d, task)
	focus := a.Focus()
	d.Send(core.CommandEvent{Command: core.Command{ID: "record.list.add", Args: map[string]any{"list": data.RefText(list), "over": "$selection"}, Source: "binding", Actor: User}})
	if got := listMembers(t, a, list, 1); !slices.Equal(got, []core.Ref{task.Ref()}) {
		t.Fatalf("members %v, want the focused task (focus %q, status %q)", got, focus, a.Status())
	}
	d.Keys("g", "+")
	if a.Modal() == "" {
		t.Fatalf("g + asked for nothing (status %q)", a.Status())
	}
}
