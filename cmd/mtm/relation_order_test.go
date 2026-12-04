package main

import (
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// TestRelationMoveCLI moves a relation with `mtm <noun> relation-move`, by
// a where word and by a position, and reads the order back.
func TestRelationMoveCLI(t *testing.T) {
	dir := t.TempDir()
	c := cli{t: t, db: filepath.Join(dir, "mtm.db")}
	src := decode[record](t, c.json("task", "create", "--title", "source"))
	var notes []string
	for _, title := range []string{"a", "b", "c"} {
		n := decode[record](t, c.json("note", "create", "--title", title))
		notes = append(notes, "note:"+n.ID)
		c.ok("task", "relate", src.ID, "list", "note:"+n.ID)
	}
	type moved struct {
		From, To, Count int
		Moved           bool
	}
	if got := decode[moved](t, c.json("task", "relation-move", src.ID, "list", notes[2], "top")); !got.Moved || got.From != 3 || got.To != 1 || got.Count != 3 {
		t.Fatalf("relation-move top = %+v", got)
	}
	if got := decode[moved](t, c.json("task", "relation-move", src.ID, "list", notes[2], "up")); got.Moved || got.To != 1 {
		t.Fatalf("relation-move up on the first = %+v", got)
	}
	if got := decode[moved](t, c.json("task", "relation-move", src.ID, "list", notes[2], "2")); !got.Moved || got.To != 2 {
		t.Fatalf("relation-move to 2 = %+v", got)
	}
	store, err := data.Open(c.db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rels, err := store.Related(core.Ref{Kind: "task", ID: src.ID}, "list", data.Outgoing)
	var order []string
	for _, rel := range rels {
		order = append(order, data.RefText(rel.To))
	}
	if err != nil || !slices.Equal(order, []string{notes[0], notes[2], notes[1]}) {
		t.Fatalf("order after moves = %v (err %v)", order, err)
	}
	c.fails("task", "relation-move", src.ID, "list", notes[0], "sideways")
}
