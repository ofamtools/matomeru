package app

import (
	"errors"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	verbdefaults "ofam.dev/matomeru/defaults/verbs"
	"ofam.dev/ochazuke/core"
)

// standardActions is the standard action set, as the verb files declare it
// (tag "standard").
func standardActions(t *testing.T) map[string]verbdefaults.Verb {
	t.Helper()
	rows, err := verbdefaults.Load()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]verbdefaults.Verb{}
	for _, v := range rows {
		if slices.Contains(v.Tags, "standard") {
			out[v.ID] = v
		}
	}
	return out
}

// Every standard action accepts a record of any noun: it is a record verb
// with no kinds, or takes a ref of any kind; and the set holds the generic
// verbs every noun gets.
func TestStandardActionsAcceptAnyNoun(t *testing.T) {
	std := standardActions(t)
	for _, id := range []string{"record.open", "record.inspect", "record.edit", "yank.pick", "record.relation.toggle",
		"record.list.add", "record.tag", "record.star", "record.pin", "record.mark", "record.archive", "record.snooze",
		"record.duplicate", "record.retype", "record.assign", "record.delete"} {
		if _, ok := std[id]; !ok {
			t.Errorf("%s is not tagged standard", id)
		}
	}
	for id, v := range std {
		record, _ := v.Meta["record"].(bool)
		_, kinds := v.Meta["kinds"]
		anyRef := slices.ContainsFunc(v.Params, func(p core.ParamSpec) bool { return p.Type == "ref" && len(p.RefKinds) == 0 })
		if (!record || kinds) && !anyRef {
			t.Errorf("%s: a standard action must accept a record of any noun (meta.record without kinds, or a ref param of any kind)", id)
		}
	}
}

// runStandard runs verb on ref as the palette or an agent would.
func runStandard(d *Driver, verb string, ref core.Ref, args map[string]any) {
	d.Send(core.CommandEvent{Command: core.Command{ID: verb, Args: args, Target: &ref, Actor: User}})
}

// The generic duplicate, delete, pin and mark work the same on two
// unrelated nouns, each undone by u.
func TestStandardActionsOnTwoNouns(t *testing.T) {
	a, _ := definitionApp(t)
	d := NewDriver(a, 120, 40)
	for _, kind := range []string{data.KindTask, data.KindNote} {
		rec, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: map[string]any{"title": "orig " + kind}}, User)
		if err != nil {
			t.Fatal(err)
		}
		ref := rec.Ref()
		before := countKind(t, a, kind)
		runStandard(d, CmdRecordDuplicate, ref, nil)
		if got := countKind(t, a, kind); got != before+1 {
			t.Fatalf("%s: duplicate made %d records, want %d", kind, got, before+1)
		}
		runStandard(d, "record.pin", ref, nil)
		runStandard(d, "record.mark", ref, nil)
		props := a.propertyValues(mustGet(t, a, ref))
		if props["pinStatus"] != "pinned" || props["markStatus"] != "marked" {
			t.Fatalf("%s: pin/mark gave %v / %v", kind, props["pinStatus"], props["markStatus"])
		}
		runStandard(d, CmdRecordDelete, ref, nil)
		if _, err := a.Store.Get(ref); !errors.Is(err, data.ErrNotFound) {
			t.Fatalf("%s: delete left the record: %v", kind, err)
		}
		d.Keys("u")
		if _, err := a.Store.Get(ref); err != nil {
			t.Fatalf("%s: u did not bring the deleted record back: %v", kind, err)
		}
	}
}

func countKind(t *testing.T, a *App, kind string) int {
	t.Helper()
	res, err := a.Store.Query(data.Query{Kind: kind})
	if err != nil {
		t.Fatal(err)
	}
	return len(res.Items)
}

// The register noun lists every register that holds something; its writer
// makes the generic verbs work on a register: duplicate copies " into "a,
// delete empties it.
func TestRegisterSourceAndWriter(t *testing.T) {
	a, _ := definitionApp(t)
	a.yank("hello register", "text")
	byID := map[string]data.Record{}
	for _, rec := range listDefinitions(t, a, kindRegister) {
		byID[rec.ID] = rec
	}
	if byID[`"`].Fields["value"] != "hello register" || byID["0"].Fields["value"] != "hello register" {
		t.Fatalf("registers served: %v", byID)
	}
	if _, _, err := a.Store.Duplicate(data.DuplicateInput{Ref: core.Ref{Kind: kindRegister, ID: `"`}, ID: "a"}, User); err != nil {
		t.Fatal(err)
	}
	if got := a.Register('a'); got != "hello register" {
		t.Fatalf(`duplicate into "a gave %q`, got)
	}
	cs, err := a.Store.Delete(core.Ref{Kind: kindRegister, ID: "a"}, User)
	if err != nil {
		t.Fatal(err)
	}
	if got := a.Register('a'); got != "" {
		t.Fatalf(`delete left "a = %q`, got)
	}
	if _, err := a.Store.Undo(cs.Number, User); err != nil {
		t.Fatal(err)
	}
	if got := a.Register('a'); got != "hello register" {
		t.Fatalf(`undo of the delete gave "a = %q`, got)
	}
}
