package app

import (
	"errors"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// changeSetCount is how many change sets the store holds: opening anything
// must leave it as it is.
func changeSetCount(t *testing.T, a *App) int {
	t.Helper()
	sets, err := a.Store.ChangeSetsSince(0)
	if err != nil {
		t.Fatal(err)
	}
	return len(sets)
}

// servedFixture is the Explorer fixture with fake.thing's records read from
// their source (they are served: the store keeps no shadow of them).
func servedFixture(t *testing.T) (*App, *Driver, core.Ref) {
	t.Helper()
	a, d := nounsPageFixture(t, nil)
	sendRouteOpen(d, map[string]any{"kind": "fake.thing"})
	settleNouns(a)
	settleNouns(a)
	return a, d, core.Ref{Kind: "fake.thing", ID: "a"}
}

// Opening or navigating to a served record by route.open (what enter and @
// send), a link or a named route writes nothing: no change set, no undo
// entry, and no shadow in the store.
func TestOpeningServedRecordWritesNothing(t *testing.T) {
	a, d, ref := servedFixture(t)
	before := changeSetCount(t, a)
	for _, args := range []map[string]any{
		{"ref": data.RefText(ref)},                                      // @: the default route
		{"ref": data.RefText(ref), "route": "index"},                    // a named route
		{"ref": "mtm://fake.thing/a"},                                   // a link
		{"ref": data.RefText(ref), "route": "show"},                     // the Show page
		{"ref": data.RefText(core.Ref{Kind: "noun", ID: "fake.thing"})}, // the Explorer's open a noun's records
	} {
		sendRouteOpen(d, args)
		settleNouns(a)
	}
	d.Keys("g", "n")
	settleNouns(a)
	d.Keys("esc", "esc")
	a.Shell.State = a.openRecordPage(a.State(), ref, "")
	if got := changeSetCount(t, a); got != before {
		t.Fatalf("opening wrote %d change sets", got-before)
	}
	if _, err := a.Store.Get(ref); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("opening made a shadow: %v", err)
	}
	if _, err := a.Store.UndoLast(User); err == nil {
		// the only change sets are the fixture's own: undoing one must not be an opened record's
		if _, err := a.Store.Get(ref); !errors.Is(err, data.ErrNotFound) {
			t.Fatalf("undo found a shadow: %v", err)
		}
	}
}

// A flag on a served record that has no shadow makes the shadow in the same
// change set as the flag: one change set, and one undo takes both back.
func TestFlaggingServedRecordShadowsInOneChangeSet(t *testing.T) {
	a, d, ref := servedFixture(t)
	before := changeSetCount(t, a)
	d.Send(core.CommandEvent{Command: core.Command{ID: "record.star", Target: &ref, Source: "test", Actor: User}})
	if got := changeSetCount(t, a); got != before+1 {
		t.Fatalf("star wrote %d change sets, want 1 (the shadow and the star together)", got-before)
	}
	rec, err := a.Store.Get(ref)
	if err != nil || !rec.IsStarred() {
		t.Fatalf("starred record: %v, %v", rec, err)
	}
	if _, err := a.Store.UndoLast(User); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.Get(ref); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("one undo left the shadow (or the star) behind: %v", err)
	}
}
