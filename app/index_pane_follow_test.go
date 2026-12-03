package app

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// paneShows is the title of the record a noun index's right pane draws, and
// the record under the list cursor.
func paneShows(t *testing.T, a *App, kind string) (title string, cursor core.Ref) {
	t.Helper()
	route := routeSchemeIndex + ":" + kind
	view := a.View(a.State())
	pane := view.ByID(route + "/noun.detail")
	if pane == nil {
		t.Fatalf("%s draws no right pane", route)
	}
	tbl := a.nav.tables[route+"/noun.table"]
	if row, ok := tbl.FocusedRow(); ok && row.Ref != nil {
		cursor = *row.Ref
	}
	return pane.Title, cursor
}

// openFollowIndex fills kind with five records (served kinds: the records
// their source serves, read into the cache the background read fills) and
// opens its index page.
func openFollowIndex(t *testing.T, a *App, d *Driver, kind string) {
	t.Helper()
	if _, served := a.externalRecords(kind); served {
		recs := listDefinitions(t, a, kind)
		a.ext.readCache.Put(kind, recs, len(recs))
	} else {
		for i := 1; i <= 5; i++ {
			mkRec(t, a, kind, map[string]any{"title": fmt.Sprintf("Follow %s %d", kind, i)})
		}
	}
	openIndexPage(t, a, d, kind)
}

// The right pane of a noun index draws the record under the list cursor and
// changes with each j, with no other key, for a stored noun and for a noun
// a source serves (verb: the pane stayed "Nothing selected" there, because
// it read the record with Store.Get, which never finds a served record).
func TestIndexPaneFollowsCursor(t *testing.T) {
	for _, kind := range []string{data.KindNote, kindVerb} {
		t.Run(kind, func(t *testing.T) {
			a, d := newRouteApp(t, nil)
			openFollowIndex(t, a, d, kind)
			seen := map[string]bool{}
			for step := 0; step <= 3; step++ {
				title, cursor := paneShows(t, a, kind)
				want := a.title(cursor)
				if cursor.ID == "" || title != want {
					t.Fatalf("step %d: the pane shows %q, the cursor is on %v (%q)\n%s", step, title, cursor, want, d.Frame())
				}
				// The fields are the record's own: its title row holds its title.
				view := a.View(a.State())
				row := view.ByID(routeSchemeIndex + ":" + kind + "/noun.detail/show.prop.title")
				// (A long title wraps under its label: compare the words.)
				words := func(s string) string { return strings.Join(strings.Fields(s), " ") }
				if kind == data.KindNote && (row == nil || !strings.Contains(words(ui.ExportMarkdown(*row)), words(want))) {
					t.Fatalf("step %d: the pane's title field is not %q: %v", step, want, row)
				}
				seen[title] = true
				d.Keys("j")
			}
			if len(seen) != 4 {
				t.Fatalf("three j presses showed %d records, want 4: %v", len(seen), seen)
			}
		})
	}
}

// enter on a noun index row moves the focus into the record page beside it
// and esc comes back; both are in the footer (the footer and help left out
// every row whose guard reads a setting, enter's among them).
func TestIndexPaneEnterAndEscAreHinted(t *testing.T) {
	a, d := newRouteApp(t, nil)
	openFollowIndex(t, a, d, kindVerb)
	route := routeSchemeIndex + ":" + kindVerb
	d.Keys("j")
	_, cursor := paneShows(t, a, kindVerb)
	if hints := footerHints(a); !strings.Contains(hints, "enter motion.right") {
		t.Fatalf("the footer has no enter hint on a noun index row: %s", hints)
	}
	d.Keys("enter")
	if !strings.HasPrefix(a.Focus(), route+"/noun.detail/") {
		t.Fatalf("enter did not move the focus into the pane: %q\n%s", a.Focus(), d.Frame())
	}
	if got, ok := a.subject(a.State(), core.Command{}); !ok || got != cursor {
		t.Fatalf("the pane's subject is %v, want the row's record %v", got, cursor)
	}
	if hints := footerHints(a); !strings.Contains(hints, "esc motion.left") {
		t.Fatalf("the footer has no esc hint in the pane: %s", hints)
	}
	d.Keys("esc")
	if a.Focus() != route+"/noun.table" {
		t.Fatalf("esc did not come back to the list: %q", a.Focus())
	}
}

func footerHints(a *App) string {
	s := a.State()
	return a.hintLine(s, ui.ContextChain(a.View(s), s.ActiveFrame().FocusID, a.Shell.AppFacts(s)))
}

// index.paneFollowsCursor=false locks the pane: j leaves it on its record
// (a "locked" badge says so), and enter on another row moves the focus in
// with the pane locked on that row.
func TestIndexPaneFollowsCursorOptOut(t *testing.T) {
	a, d := newRouteApp(t, map[string]any{SetIndexPaneFollowsCursor: false})
	openFollowIndex(t, a, d, data.KindNote)
	route := routeSchemeIndex + ":" + data.KindNote
	first, _ := paneShows(t, a, data.KindNote)
	d.Keys("j", "j")
	title, cursor := paneShows(t, a, data.KindNote)
	if title != first || title == a.title(cursor) {
		t.Fatalf("locked pane moved: it shows %q, first %q, cursor on %q", title, first, a.title(cursor))
	}
	view := a.View(a.State())
	pane := view.ByID(route + "/noun.detail")
	if !hasBadge(pane.Badges, "locked") {
		t.Fatalf("the locked pane has no locked badge: %v", pane.Badges)
	}
	d.Keys("enter")
	if title, _ := paneShows(t, a, data.KindNote); title != a.title(cursor) || !strings.HasPrefix(a.Focus(), route+"/noun.detail/") {
		t.Fatalf("enter did not lock the pane on the row and move in: shows %q, want %q, focus %q", title, a.title(cursor), a.Focus())
	}
	d.Keys("esc", "j")
	if title, _ := paneShows(t, a, data.KindNote); title != a.title(cursor) {
		t.Fatalf("after esc and j the locked pane moved to %q", title)
	}
}

func hasBadge(badges []ui.Badge, text string) bool {
	for _, b := range badges {
		if b.Text == text {
			return true
		}
	}
	return false
}

// The Project Portal's content panel (its own code path) previews the nav
// row under the cursor: three j presses down a section's rows show each
// row's record.
func TestProjectPortalContentFollowsNavCursor(t *testing.T) {
	a, d := newRouteApp(t, nil)
	proj := mkRec(t, a, data.KindTask, map[string]any{"title": "Follow portal", "taskType": "project", "workStatus": "active"})
	for i := 1; i <= 5; i++ {
		mkRec(t, a, data.KindDocument, map[string]any{"title": fmt.Sprintf("Followdoc %d", i), "body": "body", "task": proj.Ref()})
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: core.CmdPageOpen, Args: map[string]any{"id": projectTabID(proj.ID)}, Actor: User}})
	if a.Space() != projectTabID(proj.ID) {
		t.Fatalf("the project portal did not open: %q (%s)", a.Space(), a.Status())
	}
	a.Shell.State = withFocus(a.State(), projectNavPrefix+"documents")
	a.viewMemo.gen++
	d.Keys("l")
	for step := 1; step <= 3; step++ {
		d.Keys("j")
		target, ok := a.projectCtrl().navTarget(proj.ID, a.Focus())
		if !ok || target.Ref == nil {
			t.Fatalf("step %d: the nav cursor %q is not on a record row", step, a.Focus())
		}
		view := a.View(a.State())
		content := view.Find("project.content")
		if content == nil || !strings.Contains(ui.ExportMarkdown(*content), a.title(*target.Ref)) {
			t.Fatalf("step %d: the content panel does not show %q\n%s", step, a.title(*target.Ref), d.Frame())
		}
	}
}
