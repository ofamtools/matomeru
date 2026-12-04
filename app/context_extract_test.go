package app

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// context.extract from a record's actions (the record is the command's
// target) stores what the rules find in it, related from the record, and
// says what it found.
func TestContextExtractVerbOnRecord(t *testing.T) {
	a, d := demo(t)
	note := mkRec(t, a, data.KindNote, map[string]any{"title": "Extract me", "body": "fixes https://github.com/o/r/issues/77"})
	ref := note.Ref()
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdContextExtract, Target: &ref, Actor: User}})
	recs, err := a.Store.FindContextByCanonKey(a.contextCanonKey("issue", "https://github.com/o/r/issues/77"))
	if err != nil || len(recs) != 1 || recs[0].Text("contextKind") != "issue" {
		t.Fatalf("context records = %+v (%v), want one issue; status %q", recs, err, a.status)
	}
	rels, _ := a.Store.Related(ref, data.RelContext, data.Outgoing)
	if !slices.ContainsFunc(rels, func(r data.Relation) bool { return r.To == recs[0].Ref() }) {
		t.Errorf("the note does not relate to its context %v", rels)
	}
	if !strings.Contains(a.status, "extracted 1 from record") {
		t.Errorf("status %q", a.status)
	}
}
