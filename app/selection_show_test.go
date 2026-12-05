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

// An index page's right pane is the focused record's page (props, then its
// relations): enter on a row (or l at the list's edge) moves the focus into
// it, e opens the same page in a modal focused on the same row, enter on a
// field row there edits that field in the form, z e shows and hides the
// empty fields and sections, and esc walks back out to the list.
func TestIndexSelectionPaneIsShowPage(t *testing.T) {
	a, d := newRouteApp(t, map[string]any{SetOutlineStartCollapsed: false})
	parent := mkRec(t, a, data.KindLane, map[string]any{"title": "Parent lane"})
	child := mkRec(t, a, data.KindLane, map[string]any{"title": "Child lane", "parentLane": parent.Ref(), "env": map[string]any{"FOO": "bar"}})
	id := openIndexPage(t, a, d, data.KindLane)
	a.trees.indexModel(id).Reveal(parent.ID)
	d.Keys("j", "enter")
	pane := "index:lane/noun.detail/"
	if !strings.HasPrefix(a.Focus(), pane) {
		t.Fatalf("enter did not move the focus into the record page pane: focus %q\n%s", a.Focus(), d.Frame())
	}
	if got, ok := a.subject(a.State(), core.Command{}); !ok || got != child.Ref() {
		t.Fatalf("pane subject = %v, want %v", got, child.Ref())
	}
	view := a.View(a.State())
	if view.ByID(pane+showHeader) == nil || view.ByID(showHeader) != nil {
		t.Fatalf("the pane's Show page IDs are not the panel's own")
	}
	if text := ui.ExportMarkdown(*view.ByID("index:lane/noun.detail")); !strings.Contains(text, "Parent lane") {
		t.Fatalf("the pane does not show the child's relations:\n%s", text)
	}
	// Every property, set or not, is a row; an object is one row per key.
	for _, row := range []string{"show.prop.id", "show.prop.createdAt", "show.prop.archiveStatus", "show.prop.snoozedUntil", "show.prop.env.FOO", "show.prop.harness"} {
		if view.ByID(pane+row) == nil {
			t.Fatalf("the record page has no row %s", row)
		}
	}

	// e opens the record page in a modal: the same page, focused on the same row.
	a.Shell.State = withFocus(a.State(), pane+"show.prop.env.FOO")
	d.Keys("e")
	view = a.View(a.State())
	if ov := view.ByID("modal." + recordPageModalID); ov == nil || ov.Ref == nil || *ov.Ref != child.Ref() || a.Focus() != recordPagePrefix+"show.prop.env.FOO" {
		t.Fatalf("e did not open the record page modal on the focused row (modal %q, status %q)", a.Modal(), a.Status())
	}
	view = a.View(a.State())
	// The header's badges share the title line when the width leaves room,
	// so only the badge line may differ between the two widths.
	noMeta := func(ids []string) []string {
		return slices.DeleteFunc(ids, func(id string) bool { return id == "show.header.meta" })
	}
	if paneIDs, modalIDs := noMeta(showNodeIDs(view.ByID(pane+"show"), pane)), noMeta(showNodeIDs(view.ByID(recordPagePrefix+"show"), recordPagePrefix)); !slices.Equal(paneIDs, modalIDs) {
		t.Fatalf("the modal does not draw the pane's page:\npane  %v\nmodal %v", paneIDs, modalIDs)
	}
	d.Keys("j")
	if a.Focus() == recordPagePrefix+"show.prop.env.FOO" || !strings.HasPrefix(a.Focus(), recordPagePrefix) {
		t.Fatalf("j did not move the focus inside the record page modal")
	}

	// z e hides the properties that hold no value, and shows them again.
	d.Keys("z", "e")
	if view = a.View(a.State()); a.showEmptyMode() != ShowEmptyCompact || view.ByID(recordPagePrefix+"show.prop.snoozedUntil") != nil {
		t.Fatalf("z e did not compact the record page (mode %q)", a.showEmptyMode())
	}
	d.Keys("z", "e")
	if view = a.View(a.State()); a.showEmptyMode() != ShowEmptyShow || view.ByID(recordPagePrefix+"show.prop.snoozedUntil") == nil {
		t.Fatalf("second z e did not show the empty rows again (mode %q)", a.showEmptyMode())
	}

	// enter on a field row edits that field in the form, typing; shift+enter
	// types a new line (the saved two-line value then draws as its own
	// region, so the focused row goes away and the focus settles).
	// (show.inlineEdit off: enter edits in the form; on, it edits in place,
	// field_edit_test.go.)
	setAppSetting(a, SetShowInlineEdit, false)
	focusRecordPageRow(t, a, d, "show.prop.branch")
	d.Keys("enter")
	rf := a.activeRecordForm()
	if rf == nil || rf.ref == nil || *rf.ref != child.Ref() || a.Mode() != ModeFormEdit {
		t.Fatalf("enter on a field row did not edit it in the form (modal %q, mode %q)", a.Modal(), a.Mode())
	}
	if fm := rf.Model(); fm.Specs[fm.ActiveIdx].Name != "branch" {
		t.Fatalf("the form edits %q, want branch", fm.Specs[fm.ActiveIdx].Name)
	}
	d.Type("one")
	d.Keys("shift+enter")
	d.Type("two")
	if v, _ := rf.Model().Values["branch"].(string); v != "one\ntwo" {
		t.Fatalf("shift+enter did not type a new line into the field: %q", v)
	}
	d.Keys("enter", "ctrl+s")
	if a.Modal() != recordPageModalID {
		t.Fatalf("saving the field did not return to the record page (modal %q)", a.Modal())
	}
	if view = a.View(a.State()); view.Find(a.Focus()) == nil {
		t.Fatalf("after the save the record page's focus %q is not a row it draws", a.Focus())
	}
	for i := 0; i < 8 && a.Modal() != ""; i++ {
		d.Keys("esc")
	}
	if a.Modal() != "" {
		t.Fatalf("esc did not close the modals (still %q)", a.Modal())
	}
	d.Keys("esc")
	if a.Focus() != id {
		t.Fatalf("esc in the pane left the focus on %q, want the list %q", a.Focus(), id)
	}
}

// showNodeIDs is every node ID of a Show page without its host's prefix.
func showNodeIDs(n *ui.ViewNode, prefix string) []string {
	if n == nil {
		return nil
	}
	var out []string
	var walk func(*ui.ViewNode)
	walk = func(n *ui.ViewNode) {
		if n.ID != "" {
			out = append(out, strings.TrimPrefix(n.ID, prefix))
		}
		for i := range n.Children {
			walk(&n.Children[i])
		}
	}
	walk(n)
	return out
}

// The opt-outs: edit.surface=form opens the edit form, index.enterFocusesPage
// off leaves enter on the list, show.enterEditsField off keeps enter opening
// the record, and show.empty=compact starts the page compact.
func TestRecordPageOptOutSettings(t *testing.T) {
	a, d := newRouteApp(t, map[string]any{SetEditSurface: EditSurfaceForm, SetIndexEnterFocusesPage: false, SetShowEnterEditsField: false, SetShowEmptyMode: ShowEmptyCompact})
	mkRec(t, a, data.KindLane, map[string]any{"title": "Only lane", "branch": "main"})
	id := openIndexPage(t, a, d, data.KindLane)
	if a.showEmptyMode() != ShowEmptyCompact {
		t.Fatalf("show.empty=compact: mode %q", a.showEmptyMode())
	}
	d.Keys("e")
	if a.activeRecordForm() == nil {
		t.Fatalf("edit.surface=form: e opened %q, not the form (status %q)", a.Modal(), a.Status())
	}
	for i := 0; i < 4 && a.Modal() != ""; i++ {
		d.Keys("esc")
	}
	d.Keys("ctrl+w", "l")
	pane := "index:lane/noun.detail/"
	for i := 0; i < 40 && a.Focus() != pane+"show.prop.branch"; i++ {
		d.Keys("j")
	}
	if a.Focus() != pane+"show.prop.branch" {
		t.Fatalf("could not reach the branch row in the pane (focus %q, modal %q, mode %q, status %q)\n%s", a.Focus(), a.Modal(), a.Mode(), a.Status(), d.Frame())
	}
	d.Keys("enter")
	if a.Modal() != "" {
		t.Fatalf("show.enterEditsField=false: enter opened %q", a.Modal())
	}
	id = openIndexPage(t, a, d, data.KindLane)
	a.Shell.State = withFocus(a.State(), id)
	d.Keys("enter")
	if strings.HasPrefix(a.Focus(), pane) {
		t.Fatalf("index.enterFocusesPage=false: enter still moved into the pane")
	}
}

// pages.selectionShow=false draws the summary instead of the Show page.
func TestIndexSelectionPaneSummarySetting(t *testing.T) {
	a, d := newRouteApp(t, map[string]any{SetPageSelectionShow: false})
	mkRec(t, a, data.KindLane, map[string]any{"title": "Only lane"})
	openIndexPage(t, a, d, data.KindLane)
	view := a.View(a.State())
	if view.ByID("index:lane/noun.detail/"+showHeader) != nil || view.ByID("index:lane/noun.detail.props") == nil {
		t.Fatalf("with pages.selectionShow off the pane is not the summary:\n%s", d.Frame())
	}
}

// The index pane draws its record in one column (index.paneLayout=column,
// the default): no side-by-side regions, no boxes, each related record one
// line with one rule line between records; the e modal draws the same.
// index.paneLayout=show gives the Show tab's layout (here classic) back.
func TestIndexPaneColumnLayout(t *testing.T) {
	// The separate relation sections (index.paneRelationRows off; the relation
	// rows are show_relation_folds_test.go's).
	a, d := newRouteApp(t, map[string]any{SetOutlineStartCollapsed: false, SetShowLayout: views.ShowLayoutClassic, SetIndexPaneRelationRows: false})
	parent := mkRec(t, a, data.KindLane, map[string]any{"title": "Parent lane"})
	for _, title := range []string{"Child one", "Child two", "Child three"} {
		mkRec(t, a, data.KindLane, map[string]any{"title": title, "parentLane": parent.Ref()})
	}
	openIndexPage(t, a, d, data.KindLane)
	pane := "index:lane/noun.detail"
	view := a.View(a.State())
	page := view.ByID(pane + "/show")
	if page == nil || page.Facts["showLayout"] != views.ShowLayoutColumn {
		t.Fatalf("the pane is not the column layout:\n%s", d.Frame())
	}
	var splits, boxes, sections int
	var walk func(n *ui.ViewNode)
	walk = func(n *ui.ViewNode) {
		if n.Kind == ui.KindSplit {
			splits++
		}
		if n.Border {
			boxes++
		}
		if n.Kind == ui.KindVStack && len(n.Children) > 0 && strings.HasSuffix(n.Children[0].ID, ".hdr") {
			sections++
			rows, rules := 0, 0
			for _, c := range n.Children {
				switch {
				case c.Kind == ui.KindMarkdown:
					rules++
				case c.Focusable && c.Ref != nil:
					rows++
				case c.Kind == ui.KindHStack && len(c.Children) > 0 && c.Children[0].Focusable && c.Children[0].Ref != nil:
					rows++ // a line split into cells (show.cellFocus)
				}
			}
			if rows == 0 || rules != rows-1 {
				t.Errorf("section %s: %d rows, %d rules (want one rule between each two)", n.ID, rows, rules)
			}
		}
		for i := range n.Children {
			walk(&n.Children[i])
		}
	}
	walk(page)
	if splits != 0 || boxes != 0 || sections == 0 {
		t.Fatalf("column pane: %d splits, %d boxes, %d sections (want 0, 0, >0)\n%s", splits, boxes, sections, d.Frame())
	}
	d.Keys("e")
	view = a.View(a.State())
	if m := view.ByID(recordPagePrefix + "show"); m == nil || m.Facts["showLayout"] != views.ShowLayoutColumn {
		t.Fatalf("the record page modal is not the column layout")
	}
	d.Keys("esc")

	setAppSetting(a, SetIndexPaneLayout, ShowLayoutFollowShow)
	view = a.View(a.State())
	if view.ByID(pane+"/show.body") == nil || view.ByID(pane+"/show.body").Kind != ui.KindSplit {
		t.Fatalf("index.paneLayout=show did not give the Show tab's classic layout:\n%s", d.Frame())
	}
}

// The owner's legacy Show settings (show.emptyRelations=false,
// show.hideEmptyRelations=true, show.layout=classic) no longer make record
// pages compact: with no show.empty, the index pane shows every field row,
// the record columns (pin, star as toggles) and every empty relation
// section, the Show tab's options show everything too, the header title is
// one line and the title field row holds it whole. show.empty=compact
// compacts every host, and z e toggles it and saves it to show.empty.
func TestRecordPageFullWithLegacyShowSettings(t *testing.T) {
	a, d := newRouteApp(t, map[string]any{SetShowEmpty: false, SetShowHideEmptyRelations: true, SetShowLayout: "classic", SetShowMetadata: true, SetEditExtra: false})
	long := strings.Repeat("a long task title that keeps going ", 8)
	parent := mkRec(t, a, data.KindTask, map[string]any{"title": "really important"})
	child := mkRec(t, a, data.KindTask, map[string]any{"title": long, "parent": parent.Ref(), "workStatus": "done"})
	opts := a.showOptions()
	if !opts.ShowEmptyFields || !opts.ShowEmptyRelations {
		t.Fatalf("legacy keys still compact the Show tab: %+v", opts)
	}
	a.Shell.W, a.Shell.H = 120, 36
	view := a.recordPage(child.Ref(), "", 120)
	for _, row := range []string{"show.prop.pinStatus", "show.prop.starStatus", "show.prop.id", "show.prop.title", "show.prop.description", "show.prop.priority"} {
		if view.ByID(row) == nil {
			t.Fatalf("record page has no row %s:\n%s", row, ui.ExportMarkdown(view))
		}
	}
	if n := view.ByID("show.prop.pinStatus"); n.Facts["toggle"] != true {
		t.Fatalf("pin is not a toggle row: %v", n.Facts)
	}
	if !slices.ContainsFunc(showNodeIDs(&view, ""), func(id string) bool {
		n := view.ByID(id)
		e, _ := n.Facts["empty"].(bool)
		return e && (strings.HasPrefix(id, "show.sec.") || strings.HasPrefix(id, "show.rel.")) // a section line, or a relation row
	}) {
		t.Fatalf("no zero-count relation lines:\n%s", ui.ExportMarkdown(view))
	}
	title := view.ByID("show.header.title")
	if title == nil || view.ByID("show.header.title.1") != nil || !strings.Contains(title.Props["text"].(string), "…") {
		t.Fatalf("header title is not one cut line: %v", title)
	}
	if row := view.ByID("show.prop.title"); !strings.Contains(row.Props["text"].(string), "\n") {
		t.Fatalf("the title field row does not wrap the whole title: %q", row.Props["text"])
	}

	setAppSetting(a, SetIndexPaneTitleLines, 4)
	setAppSetting(a, SetIndexPaneWrapFields, false)
	view = a.recordPage(child.Ref(), "", 120)
	if view.ByID("show.header.title.1") == nil || strings.Contains(view.ByID("show.prop.title").Props["text"].(string), "\n") {
		t.Fatalf("index.paneTitleLines=4 / index.paneWrapFields=false did not restore the wrapped header and one-line rows")
	}

	setAppSetting(a, SetShowEmptyMode, ShowEmptyCompact)
	if view = a.recordPage(child.Ref(), "", 120); view.ByID("show.prop.description") != nil {
		t.Fatalf("show.empty=compact did not compact the record page")
	}
	openIndexPage(t, a, d, data.KindTask)
	d.Keys("enter")
	if !strings.HasPrefix(a.Focus(), "index:task/noun.detail/") {
		t.Fatalf("enter did not focus the record pane: %q", a.Focus())
	}
	d.Keys("z", "e")
	if got := a.cfg.userSettings[SetShowEmptyMode]; got != ShowEmptyShow || a.showEmptyMode() != ShowEmptyShow {
		t.Fatalf("z e did not save show.empty=show (saved %v, mode %q, status %q)", got, a.showEmptyMode(), a.Status())
	}
}
