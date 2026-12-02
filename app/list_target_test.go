package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/table"
)

func openProjectTabOnNav(t *testing.T, section string) (*App, *Driver) {
	t.Helper()
	a, d := demo(t)
	separateWorkNavForTest(a)
	proj, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "List Target Project"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Child", "parent": proj.Ref()}}, User); err != nil {
		t.Fatal(err)
	}
	pc := a.projectCtrl()
	pc.openTabs = append(pc.openTabs, proj.ID)
	pc.setSection(proj.ID, section)
	d.Keys("4")
	a.Shell.State = withFocus(a.State(), projectNavPrefix+section)
	_ = d.Frame()
	return a, d
}

// Focus on the project nav rail beside a table: the list verbs act on the
// page's table.
func TestListVerbsOnNavRailActOnPageTable(t *testing.T) {
	a, d := openProjectTabOnNav(t, "pages")
	if a.viewMemo.PageListID != projectPagesTable {
		t.Fatalf("PageListID = %q, want %q", a.viewMemo.PageListID, projectPagesTable)
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdSortCycle, Actor: User}})
	tbl := a.nav.tables[projectPagesTable]
	if tbl == nil || tbl.SortDir == table.SortNone {
		t.Fatalf("sort.cycle on the nav rail did not sort the pages table (status %q)", a.Status())
	}
}

// Focus on the project nav rail beside the task outline (no table): the
// outline is the query target. The Zero-Field key is live, opens on the
// outline (filled from the nearest drawn component), and the filter narrows
// what the outline draws, keeping the project root as a context row.
func TestZeroFieldFiltersPortalOutline(t *testing.T) {
	a, d := openProjectTabOnNav(t, "tasks")
	if got := a.queryTargetChoices(a.State()); len(got) != 1 || got[0] != projectOutlineTree {
		t.Fatalf("query targets beside the outline = %v, want [%s]", got, projectOutlineTree)
	}
	// The binding help lists g z here, and its row opens a working modal on
	// the outline (it used to list nothing, or edit an unseen table).
	runViaHelp(t, a, d, CmdZeroFieldOpen, "g z")
	m, ok := a.activeZeroFieldModal()
	if !ok || m.tableID != projectOutlineTree {
		t.Fatalf("help g z opened %q, want Zero-Field on the outline", a.Modal())
	}
	d.Keys(zfKeys(t, a, zfVerbField, "title")...)
	d.Keys(zfKeys(t, a, zfVerbValue, "List Target Project")...)
	d.Keys("esc")
	frame := d.Frame()
	if strings.Contains(frame, "Child") || !strings.Contains(frame, "List Target Project") {
		t.Fatalf("the outline did not draw the query (title=List Target Project):\n%s", frame)
	}
}
