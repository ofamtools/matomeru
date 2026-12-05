package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

const explorerNounsTable = "explorer/nouns.table"

// explorerUnfiltered opens the Explorer (g n) with no filter on its nouns list.
func explorerUnfiltered(t *testing.T, settings map[string]any) (*App, *Driver, func() *table.Model) {
	t.Helper()
	all := map[string]any{SetExplorerGnOpens: "regions"}
	for k, v := range settings {
		all[k] = v
	}
	a, d := nounsPageFixture(t, all)
	d.Send(resize(160, 45))
	d.Keys("g", "n")
	settleNouns(a)
	settleNouns(a)
	_ = d.Frame()
	tbl := a.nav.tables[explorerNounsTable]
	if a.Space() != "explorer" || tbl == nil || tbl.FilteredCount() < 3 {
		t.Fatalf("g n opened %q with nouns table %v", a.Space(), tbl)
	}
	// The model is rebuilt with the page: read it anew each time.
	return a, d, func() *table.Model { return a.nav.tables[explorerNounsTable] }
}

// typedFilter is the filter line as typed: a preview until enter while
// filter.previewOnType is on, the list's own filter otherwise.
func typedFilter(a *App) string {
	f, _ := a.activeFilterable(a.State())
	if f == nil {
		return ""
	}
	return f.FilterQuery()
}

// matchedRows counts the rows of table node id that carry a match span.
func matchedRows(t *testing.T, a *App, id string) (marked, rows int) {
	t.Helper()
	n := findNode(a, id)
	if n == nil {
		t.Fatalf("no node %q", id)
	}
	all, _ := n.Props["rows"].([]any)
	for _, r := range all {
		spec, _ := r.(ui.TableRowSpec)
		for _, spans := range spec.CellSpans {
			for _, sp := range spans {
				if sp.Tone == views.MatchTone {
					marked++
					goto next
				}
			}
		}
	next:
	}
	return marked, len(all)
}

// Typing a filter marks the matches and leaves the list, its cursor and the
// page beside it as they were; enter narrows the list; esc drops the typed
// filter.
func TestFilterPreviewMarksMatchesAndAppliesOnEnter(t *testing.T) {
	a, d, nouns := explorerUnfiltered(t, nil)
	total := nouns().FilteredCount()
	focused, _ := nouns().FocusedRow()

	d.Keys("/")
	_ = d.Frame()
	tabsBuilds := a.viewMemo.tabsBuilds
	for _, r := range "task" {
		d.Keys(string(r))
		frame := d.Frame()
		if !strings.Contains(frame, "enter apply") {
			t.Fatalf("the filter bar does not say enter applies:\n%s", frame)
		}
	}
	if a.Mode() != ModeFilter {
		t.Fatalf("mode %q while typing", a.Mode())
	}
	if got := a.viewMemo.tabsBuilds - tabsBuilds; got != 0 {
		t.Errorf("typing rebuilt the page %d times, want 0", got)
	}
	if nouns().Query != "" || nouns().FilteredCount() != total {
		t.Errorf("typing narrowed the list: query %q, %d of %d rows", nouns().Query, nouns().FilteredCount(), total)
	}
	if row, _ := nouns().FocusedRow(); row.ID != focused.ID {
		t.Errorf("typing moved the cursor from %q to %q", focused.ID, row.ID)
	}
	marked, rows := matchedRows(t, a, explorerNounsTable)
	if marked == 0 || marked == rows || rows != total {
		t.Errorf("%d of %d rows are marked (the list has %d)", marked, rows, total)
	}

	d.Keys("enter")
	settleNouns(a)
	kept := nouns().FilteredCount()
	if a.Mode() == ModeFilter || nouns().Query != "task" || kept == 0 || kept >= total {
		t.Fatalf("enter: mode %q query %q rows %d of %d", a.Mode(), nouns().Query, kept, total)
	}
	if marked, _ := matchedRows(t, a, explorerNounsTable); marked != 0 {
		t.Errorf("%d rows still marked after enter", marked)
	}

	// esc drops what was typed over the kept filter.
	d.Keys("/")
	d.Type("zz")
	d.Keys("esc")
	if a.Mode() == ModeFilter || nouns().Query != "task" || nouns().FilteredCount() != kept {
		t.Fatalf("esc: mode %q query %q rows %d", a.Mode(), nouns().Query, nouns().FilteredCount())
	}
}

// filter.previewOnType off: every keystroke narrows the list.
func TestFilterPreviewOffNarrowsOnType(t *testing.T) {
	a, d, nouns := explorerUnfiltered(t, map[string]any{SetFilterPreviewOnType: false})
	d.Keys("/")
	d.Type("widg")
	if a.Mode() != ModeFilter || nouns().Query != "widg" || nouns().FilteredCount() >= 60 {
		t.Fatalf("typing: mode %q query %q rows %d", a.Mode(), nouns().Query, nouns().FilteredCount())
	}
	if frame := d.Frame(); !strings.Contains(frame, "enter keep") {
		t.Fatalf("the filter bar:\n%s", frame)
	}
	if marked, _ := matchedRows(t, a, explorerNounsTable); marked != 0 {
		t.Errorf("%d rows marked with the preview off", marked)
	}
}

// Backspace erases a character of the filter; on an empty filter line it
// leaves filter mode with the focus on the list.
func TestFilterBackspaceOnEmptyLeavesFilterMode(t *testing.T) {
	for _, preview := range []bool{true, false} {
		a, d, nouns := explorerUnfiltered(t, map[string]any{SetFilterPreviewOnType: preview})
		total := nouns().FilteredCount()
		d.Keys("/")
		d.Type("wi")
		d.Keys("backspace")
		if f, _ := a.activeFilterable(a.State()); a.Mode() != ModeFilter || f == nil || f.FilterQuery() != "w" {
			t.Fatalf("preview %t: backspace on \"wi\": mode %q", preview, a.Mode())
		}
		d.Keys("backspace") // empties the line and stays
		if f, _ := a.activeFilterable(a.State()); a.Mode() != ModeFilter || f == nil || f.FilterQuery() != "" {
			t.Fatalf("preview %t: the backspace that empties the line left filter mode (mode %q)", preview, a.Mode())
		}
		d.Type("g") // still typing
		if f, _ := a.activeFilterable(a.State()); f == nil || f.FilterQuery() != "g" {
			t.Fatalf("preview %t: typing after emptying the line", preview)
		}
		d.Keys("backspace", "backspace")
		if a.Mode() != ModeNormal || a.Focus() != explorerNounsTable {
			t.Fatalf("preview %t: backspace on an empty line: mode %q focus %q", preview, a.Mode(), a.Focus())
		}
		if nouns().Query != "" || nouns().FilteredCount() != total {
			t.Errorf("preview %t: the list is narrowed after leaving: query %q, %d of %d", preview, nouns().Query, nouns().FilteredCount(), total)
		}
	}
}

// filter.backspaceLeavesEmpty off: backspace on an empty line does nothing.
func TestFilterBackspaceOnEmptyStaysWhenOff(t *testing.T) {
	a, d, _ := explorerUnfiltered(t, map[string]any{SetFilterBackspaceLeavesEmpty: false})
	d.Keys("/", "backspace")
	if a.Mode() != ModeFilter {
		t.Fatalf("mode %q", a.Mode())
	}
}
