package app

import (
	"fmt"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
)

// Archiving the focused row first moves the cursor to the row below it in
// the same region (a tree's sibling block, a table's group), else to the row
// above, so it stays on that neighbour after the row leaves. With
// ui.archiveCursorNeighbour off the reload decides where it goes.
func TestArchiveCursorStepsToNeighbourInRegion(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("setting=%t", on), func(t *testing.T) {
			f := setupNavTreeFixture(t)
			a, d := f.app, f.driver
			now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
			a.opts.Now = func() time.Time { return now }
			setSettingForTest(t, a, SetShowLegacyPanesWorkPages, true)
			setSettingForTest(t, a, SetArchiveCursorNeighbour, on)

			// Index tree: P1 {K1 K2 K3}, then P2 at the top level.
			setSettingForTest(t, a, SetArchiveAnimation, false)
			p1 := mkRec(t, a, data.KindTask, map[string]any{"title": "P1", "workStatus": "todo"})
			var k []data.Record
			for _, title := range []string{"K1", "K2", "K3"} {
				k = append(k, mkRec(t, a, data.KindTask, map[string]any{"title": title, "parent": p1.Ref(), "workStatus": "todo"}))
			}
			mkRec(t, a, data.KindTask, map[string]any{"title": "P2", "workStatus": "todo"})
			id := openIndexPage(t, a, d, data.KindTask)
			tm := a.trees.indexModel(id)
			d.Keys("z", "R")
			goTo := func(rec data.Record) {
				t.Helper()
				for i := 0; i < 20 && tm.SelectedID != rec.ID; i++ {
					d.Keys("j")
				}
				if tm.SelectedID != rec.ID {
					t.Fatalf("could not reach %s", rec.Text("title"))
				}
			}
			focusedTree := func() string { d.Frame(); row, _ := tm.Focused(); return row.Node.Label }

			goTo(k[2])
			d.Keys("d") // the last child: no row below in its block, so the one above
			if got := focusedTree(); on && got != "K2" {
				t.Fatalf("after archiving the last child K3 the cursor is on %q, want K2", got)
			} else if !on && got == "K2" {
				t.Fatalf("with the setting off the cursor still stepped to K2")
			}
			if !on {
				return
			}
			d.Keys("g", "g")
			goTo(k[0])
			d.Keys("d") // a middle row: the one below
			if got := focusedTree(); got != "K2" {
				t.Fatalf("after archiving K1 the cursor is on %q, want K2", got)
			}

			// Index table, with the dissolve: the last row steps up at once
			// and stays there when the row has left.
			setSettingForTest(t, a, SetArchiveAnimation, true)
			for _, title := range []string{"ZZone", "ZZtwo", "ZZthree"} {
				mkRec(t, a, data.KindNote, map[string]any{"title": title})
			}
			id = openIndexPage(t, a, d, data.KindNote)
			d.Keys("G")
			focusedRow := func() string {
				d.Frame()
				row, _ := a.nav.tables[id].FocusedRow()
				return data.Text(row.Cells["title"])
			}
			if got := focusedRow(); got != "ZZthree" {
				t.Fatalf("G focused %q, want ZZthree", got)
			}
			d.Keys("a")
			if got := focusedRow(); got != "ZZtwo" {
				t.Fatalf("while ZZthree dissolves the cursor is on %q, want ZZtwo", got)
			}
			now = now.Add(3 * time.Second)
			wake(d)
			if got := focusedRow(); got != "ZZtwo" {
				t.Fatalf("after ZZthree left the cursor is on %q, want ZZtwo", got)
			}
		})
	}
}
