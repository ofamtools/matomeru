package views

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

var owner = core.Actor{Kind: "user", ID: "owner"}

// world is a project with everything a Show page relates to it.
type world struct {
	store                              *data.Store
	project, sub1, sub2, leaf          data.Record
	pane, note, about, run, page, asks data.Record
}

// loadShow reads ref's snapshot and draws its Show page, as the app does.
func loadShow(store *data.Store, ref core.Ref, focusID string) (ui.ViewNode, error) {
	return loadShowWith(store, ref, focusID, DefaultShowOptions())
}

// loadShowWith is loadShow with options.
func loadShowWith(store *data.Store, ref core.Ref, focusID string, opts ShowOptions) (ui.ViewNode, error) {
	snap, err := store.LoadShowSnapshot(ref)
	if err != nil {
		return ui.ViewNode{}, err
	}
	return ShowViewWith(snap, focusID, opts), nil
}

func build(t *testing.T) *world {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	mk := func(kind, id string, fields map[string]any) data.Record {
		t.Helper()
		rec, _, err := store.Create(data.CreateInput{Kind: kind, ID: id, Fields: fields}, owner)
		if err != nil {
			t.Fatal(err)
		}
		return *rec
	}
	w := &world{store: store}
	w.project = mk(data.KindTask, "proj", map[string]any{"title": "Matomeru v2", "description": "Rebuild on Ochazuke v2",
		"defaultDir": "/proj/matomeru-next", "priority": "P0", "workStatus": "active"})
	w.sub1 = mk(data.KindTask, "sub1", map[string]any{"title": "Data layer", "parent": w.project.Ref(), "priority": "P1", "workStatus": "done"})
	w.sub2 = mk(data.KindTask, "sub2", map[string]any{"title": "Show pages", "parent": w.project.Ref(), "workStatus": "blocked"})
	w.leaf = mk(data.KindTask, "leaf", map[string]any{"title": "Link cards", "parent": w.sub2.Ref()})
	w.pane = mk(data.KindPane, "w12", map[string]any{"title": "claude: views", "cwd": "/proj/matomeru-next", "pid": 4242,
		"harness": "claude", "runStatus": "waiting", "task": w.project.Ref()})
	w.note = mk(data.KindDocument, "note1", map[string]any{"title": "Design note", "body": "Tasks all the way down.", "task": w.project.Ref()})
	w.about = mk(data.KindNote, "note2", map[string]any{"title": "Loose jot", "body": "Attached by about."})
	w.run = mk(data.KindRun, "run1", map[string]any{"title": "gate", "command": "go test ./...", "runStatus": "failed", "exitCode": 1, "task": w.project.Ref()})
	w.page = mk(data.KindPage, "page1", map[string]any{"title": "Compare architectures", "slug": "compare", "pageKind": "response",
		"pane": w.pane.Ref(), "task": w.project.Ref(), "viewedAt": data.WriteTime{},
		"root": ui.ViewNode{Kind: ui.KindVStack, ID: "answer", Children: []ui.ViewNode{
			{Kind: ui.KindCard, ID: "opt-1", Scope: "choice", Focusable: true, Title: "Concentric rings"},
		}}})
	w.asks = mk(data.KindPage, "page2", map[string]any{"title": "Questions", "slug": "questions", "pageKind": "questions", "pinned": true,
		"pane": w.pane.Ref(), "task": w.project.Ref(),
		"root": ui.ViewNode{Kind: ui.KindVStack, Children: []ui.ViewNode{
			{Kind: ui.KindCard, ID: "q-1", Scope: "question", Focusable: true, Unread: true, Title: "Keep Saved Panes?"},
		}}})
	if _, _, err := store.Relate(data.RelateInput{From: w.about.Ref(), Kind: data.RelAbout, To: w.project.Ref()}, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Tag(w.project.Ref(), "v2", owner); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pin(w.project.Ref(), owner); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Star(w.project.Ref(), owner); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) schema(kind string) data.Schema {
	s, _ := w.store.Registry().Get(kind)
	return s
}

func (w *world) all(t *testing.T, kind string) []data.Record {
	t.Helper()
	res, err := w.store.Query(data.Query{Kind: kind})
	if err != nil {
		t.Fatal(err)
	}
	return res.Items
}

// frame renders a view the way the terminal would and returns its text.
func frame(t *testing.T, root ui.ViewNode, focusID string, width, height int) string {
	t.Helper()
	if _, err := json.Marshal(root); err != nil {
		t.Fatalf("view is not plain JSON data: %v", err)
	}
	f, _ := ui.Render(root, ui.DefaultDarkTheme(), focusID, width, height)
	return stripANSI(f.ANSI)
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			for i += 2; i < len(s) && (s[i] < 0x40 || s[i] > 0x7e); i++ {
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func wantText(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("frame does not show %q:\n%s", want, got)
			return
		}
	}
}

// wantChain checks the scopes of a context chain, innermost first, and its
// nearest subject: the record a command issued at the focus acts on. A card
// is its own subject; a form or a terminal takes the record around it.
func wantChain(t *testing.T, root ui.ViewNode, focusID string, subject core.Ref, scopes ...string) []core.ContextFrame {
	t.Helper()
	chain := ui.ContextChain(root, focusID, nil)
	got := make([]string, len(chain))
	for i, f := range chain {
		got[i] = f.Scope
	}
	if !reflect.DeepEqual(got, scopes) {
		t.Fatalf("focus %q: scopes = %v, want %v", focusID, got, scopes)
	}
	var nearest *core.Ref
	for _, f := range chain {
		if f.Subject != nil {
			nearest = f.Subject
			break
		}
	}
	if nearest == nil || *nearest != subject {
		t.Fatalf("focus %q: subject = %v, want %v", focusID, nearest, subject)
	}
	if chain[0].NodeID != focusID {
		t.Fatalf("focus %q: innermost frame is node %q", focusID, chain[0].NodeID)
	}
	return chain
}

func TestIndexView(t *testing.T) {
	w := build(t)
	schema := w.schema(data.KindTask)
	tbl := TableFromRecords(schema, w.all(t, data.KindTask))
	root := IndexView(schema, tbl, "idx")
	wantText(t, frame(t, root, "idx.table", 110, 16), "Tasks", "Title", "Status", "Priority", "Matomeru v2", "Data layer", "Link cards", "task:sub2")
	wantChain(t, root, "idx.table", w.project.Ref(), "task", "trait.nav", "trait.scroll", "trait.motion", "trait.filter", "trait.select", "trait.ref", "index", "trait.filter", "app")

	// Moving the selection changes the subject, with nothing registered per row.
	tbl.SelectedIdx = 2
	chain := wantChain(t, IndexView(schema, tbl, "idx"), "idx.table", w.sub2.Ref(), "task", "trait.nav", "trait.scroll", "trait.motion", "trait.filter", "trait.select", "trait.ref", "index", "trait.filter", "app")
	if chain[0].Facts["workStatus"] != "blocked" || chain[0].Facts[data.ColArchiveStatus] != data.ArchiveActive {
		t.Fatalf("row facts = %v", chain[0].Facts)
	}

	// Filter on any field, shown or not; sort; group.
	tbl.Query, tbl.FilterField, tbl.MatchMode = "^p[01]$", "priority", table.MatchRegex
	tbl.SortField, tbl.SortDir = "priority", table.SortDesc
	if rows := tbl.Filtered(); len(rows) != 2 || rows[0].Ref.ID != "sub1" || rows[1].Ref.ID != "proj" {
		t.Fatalf("filtered and sorted rows = %+v", rows)
	}
	filtered := frame(t, IndexView(schema, tbl, "idx"), "idx.table", 110, 16)
	wantText(t, filtered, "2 of 4", "priority /^p[01]$ (regex)")
	if strings.Contains(filtered, "Link cards") {
		t.Fatalf("filtered frame still shows a filtered-out row:\n%s", filtered)
	}
	tbl.Query, tbl.GroupField = "", "workStatus"
	wantText(t, frame(t, IndexView(schema, tbl, "idx"), "idx.table", 110, 20), "by Status", "blocked (1)", "done (1)")

	// The same two calls render any other noun.
	for kind, wants := range map[string][]string{
		data.KindPane:     {"Panes", "claude: views", "waiting", "task:proj"},
		data.KindRun:      {"Runs", "gate", "failed", "go test ./..."},
		data.KindDocument: {"Documents", "Design note"},
		data.KindNote:     {"Notes", "Loose jot", "Attached by about."},
		data.KindPage:     {"Pages", "Questions", "Compare architectures"},
	} {
		s := w.schema(kind)
		recs := w.all(t, kind)
		view := IndexView(s, TableFromRecords(s, recs), "idx")
		wantText(t, frame(t, view, "idx.table", 110, 12), wants...)
		wantChain(t, view, "idx.table", recs[0].Ref(), kind, "trait.nav", "trait.scroll", "trait.motion", "trait.filter", "trait.select", "trait.ref", "index", "trait.filter", "app")
	}

	// An empty list still has the type as its context, so "new" has a target.
	empty := IndexView(w.schema(data.KindExtension), TableFromRecords(w.schema(data.KindExtension), nil), "idx")
	wantChain(t, empty, "idx.table", core.Ref{Kind: data.KindExtension}, "extension", "trait.nav", "trait.scroll", "trait.motion", "trait.filter", "trait.select", "trait.ref", "index", "trait.filter", "app")
}

func TestProjectShowPage(t *testing.T) {
	w := build(t)
	paneCard := "show.sec.pane.task.pane:w12"
	root, err := loadShow(w.store, w.project.Ref(), paneCard)
	if err != nil {
		t.Fatal(err)
	}
	// Tall enough for every section: each noun that refers to a task adds one
	// (signals did), with no view code.
	out := frame(t, root, paneCard, 150, 88)
	wantText(t, out, "Signals")
	wantText(t, out,
		// header: title, Ref badge, kind, status, star, pin, action hints
		"Matomeru v2", "task:proj", "project", "active", "★ starred", "pinned", "Rebuild on Ochazuke v2",
		"e edit", "m unstar", "a archive", "enter open claude: views",
		// props
		"Props", "Default dir", "/proj/matomeru-next", "Priority", "P0", "Revision",
		// one section per association, with its records
		"Subtasks", "Data layer", "Show pages", "Panes", "claude: views", "Pages", "Compare architectures", "Questions",
		"Documents", "Design note", "Runs", "gate", "Notes", "Loose jot", "Tags", "v2", "Directories", "Context")
	if strings.Contains(out, "Link cards") {
		t.Fatal("a grandchild is listed as a subtask")
	}

	// Heterogeneous cards in one page: each yields its own scope and Ref.
	for id, ref := range map[string]core.Ref{
		"show.sec.task.parent.task:sub1":        w.sub1.Ref(),
		"show.sec.task.parent.task:sub2":        w.sub2.Ref(),
		paneCard:                                w.pane.Ref(),
		"show.sec.ui.page.task.ui.page:page1":   w.page.Ref(),
		"show.sec.ui.page.task.ui.page:page2":   w.asks.Ref(),
		"show.sec.document.task.document:note1": w.note.Ref(),
		"show.sec.run.task.run:run1":            w.run.Ref(),
		"show.sec.rel.about.in.note:note2":      w.about.Ref(),
		"show.sec.rel.tag.out.tag:v2":           {Kind: data.KindTag, ID: "v2"},
	} {
		node := root.Find(id)
		if node == nil || !node.Focusable || (node.Kind != ui.KindCard && node.Kind != ui.KindText) {
			t.Fatalf("no focusable card/row %q", id)
		}
		chain := wantChain(t, root, id, ref, ref.Kind, "trait.ref", "trait.filter", "trait.scroll", "task", "trait.ref", "show", "app")
		if chain[0].Subject == nil || *chain[0].Subject != ref {
			t.Fatalf("%s: the card is not its own subject: %v", id, chain[0].Subject)
		}
		// After the card's own frame, its trait.ref, its section's trait.filter
		// and the scroll it sits in (trait.scroll).
		if sub := chain[4].Subject; sub == nil || *sub != w.project.Ref() {
			t.Fatalf("%s: page record in chain = %v", id, sub)
		}
	}
	if facts := ui.ContextChain(root, paneCard, nil)[0].Facts; facts["runStatus"] != "waiting" {
		t.Fatalf("pane card facts = %v", facts)
	}
	if !root.Find("show.sec.ui.page.task.ui.page:page2").Unread || root.Find("show.sec.ui.page.task.ui.page:page1").Unread {
		t.Fatal("only the unviewed page should be unread")
	}
	// "enter" on the focused card opens that record's own Show page.
	var open ui.ActionHint
	for _, a := range root.Find("show.header").Actions {
		if a.Key == "enter" {
			open = a
		}
	}
	if want := map[string]any{"kind": "pane", "id": "w12"}; open.Command != CmdOpen || !reflect.DeepEqual(open.Args["ref"], want) {
		t.Fatalf("open hint = %+v", open)
	}
	// Declared associations keep their section when empty.
	if empty := root.Find("show.sec.rel.directory.out"); empty == nil || empty.Badges[0].Text != "0" {
		t.Fatalf("empty Directories section = %+v", empty)
	}

	// Following the link: the pane's Show page, generated by the same code.
	paneRoot, err := loadShow(w.store, w.pane.Ref(), "show.field.task")
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, frame(t, paneRoot, "show.field.task", 150, 50),
		"claude: views", "pane:w12", "waiting", "Pid", "4242", "→ Matomeru v2", "Pages", "Questions", "enter open Matomeru v2")
	// A Ref field is a focusable field row (scope show.field, its field
	// keys) carrying the target's Ref.
	wantChain(t, paneRoot, "show.field.task", w.project.Ref(), "show.field", "trait.ref", "trait.scroll", "pane", "trait.ref", "show", "app")

	// A subtask links up to its parent and lists its own subtasks.
	subRoot, err := loadShow(w.store, w.sub2.Ref(), "")
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, frame(t, subRoot, "", 150, 50), "Show pages", "blocked", "→ Matomeru v2", "Link cards", "enter open focused relation")
	wantChain(t, subRoot, "show.field.parent", w.project.Ref(), "show.field", "trait.ref", "trait.scroll", "task", "trait.ref", "show", "app")
	wantChain(t, subRoot, "show.sec.task.parent.task:leaf", w.leaf.Ref(), "task", "trait.ref", "trait.filter", "trait.scroll", "task", "trait.ref", "show", "app")

	// A kind with no schema and a missing record.
	if _, _, err := w.store.Create(data.CreateInput{Kind: "gh.pr", ID: "42", Fields: map[string]any{"title": "Fix flake", "state": "open"}}, owner); err != nil {
		t.Fatal(err)
	}
	prRoot, err := loadShow(w.store, core.Ref{Kind: "gh.pr", ID: "42"}, "")
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, frame(t, prRoot, "", 120, 30), "Fix flake", "gh.pr:42", "State", "open")
	if _, err := loadShow(w.store, core.Ref{Kind: data.KindTask, ID: "nope"}, ""); err == nil {
		t.Fatal("ShowView of a missing record returned no error")
	}
}

// schemaFormFieldCount counts the form fields a schema itself offers: its
// fields, then its InForm relations whose form field no field already names.
func schemaFormFieldCount(schema data.Schema) int {
	visible := map[string]bool{}
	for _, f := range schema.Fields {
		visible[f.Name] = true
	}
	n := len(visible)
	for _, rel := range schema.FormRelations() {
		if !visible[rel.FormField] {
			visible[rel.FormField] = true
			n++
		}
	}
	return n
}

func TestEditView(t *testing.T) {
	w := build(t)
	schema := w.schema(data.KindTask)
	fm := FormForRecordWith(schema, &w.sub1, EditOptions{})
	root := EditView(schema, &w.sub1, fm, "edit")
	wantText(t, frame(t, root, "edit.form", 100, 16),
		"Edit Data layer", "task:sub1", "title", "Data layer", "workStatus", "(•) done", "priority", "(•) P1", "parent", "task:proj", "defaultDir", "save")
	chain := wantChain(t, root, "edit.form", w.sub1.Ref(), "form", "trait.nav", "trait.scroll", "trait.motion", "edit", "trait.ref", "app")
	if chain[0].Facts["field"] != "title" || chain[0].Facts["fieldKind"] != "text" {
		t.Fatalf("form facts = %v", chain[0].Facts)
	}
	// With no options every visible schema field and InForm relation is a
	// form field, and nothing else.
	if want := schemaFormFieldCount(schema); len(fm.Specs) != want {
		t.Fatalf("form has %d fields, schema offers %d", len(fm.Specs), want)
	}

	// Submitting gives typed values the store takes as they are.
	fm.SetValue("title", "Data layer and store")
	fm.SetValue("workStatus", "active")
	values, ok := fm.Submit()
	if !ok {
		t.Fatalf("submit rejected: %v", fm.Errors)
	}
	if values["parent"] != w.project.Ref() {
		t.Fatalf("parent value = %#v", values["parent"])
	}
	saved, _, err := w.store.Patch(data.PatchInput{Ref: w.sub1.Ref(), Fields: values, IfRevision: w.sub1.ChangeSetNumber}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if parent, _ := saved.RefField("parent"); saved.Text("title") != "Data layer and store" || saved.Text("workStatus") != "active" || parent != w.project.Ref() {
		t.Fatalf("saved = %v", saved.Fields)
	}

	// A new record: the schema's defaults, and the bare type as context.
	paneSchema := w.schema(data.KindPane)
	blank := FormForRecord(paneSchema, nil)
	newRoot := EditView(paneSchema, nil, blank, "new")
	wantText(t, frame(t, newRoot, "new.form", 130, 14), "New pane", "runStatus", "(•) unknown", "cwd", "pid")
	wantChain(t, newRoot, "new.form", core.Ref{Kind: data.KindPane}, "form", "trait.nav", "trait.scroll", "trait.motion", "edit", "trait.ref", "app")
}

func tocIDs(root ui.ViewNode) []string {
	var out []string
	body := root.Find("site.toc").Children[0]
	if body.Kind == ui.KindScroll && len(body.Children) > 0 {
		body = body.Children[0]
	}
	for _, entry := range body.Children {
		out = append(out, entry.ID)
	}
	return out
}

func TestPaneSiteView(t *testing.T) {
	w := build(t)
	// A page made later but pinned, and a plain later page.
	plan, _, _ := w.store.Create(data.CreateInput{Kind: data.KindPage, ID: "page3", Fields: map[string]any{
		"title": "Plan", "slug": "plan", "pageKind": "plan", "pinned": true, "pane": w.pane.Ref(), "viewedAt": data.WriteTime{},
		"root": ui.ViewNode{Kind: ui.KindMarkdown, Props: map[string]any{"markdown": "# Plan\n\n1. data"}}}}, owner)
	pages := []data.Record{w.page, *plan, w.asks}
	screenRef := core.Ref{Kind: data.KindPage, ID: ScreenPageID}

	// Screen is always there and first, then Questions, pinned pages, the rest.
	root := PaneSiteView(w.pane, pages, "", "")
	if got, want := tocIDs(root), []string{"site.toc.screen", "site.toc.page2", "site.toc.page3", "site.toc.page1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("table of contents = %v, want %v", got, want)
	}
	out := frame(t, root, "site.toc.page2", 130, 30)
	wantText(t, out, "Pages", "1 unread", "Screen", "Questions", "Unread", "Plan", "Compare architectures", "live", "terminal  w12")
	questions := root.Find("site.toc.page2")
	if !questions.Unread || !questions.Focusable || questions.Scope != "ui.page" {
		t.Fatalf("questions entry = %+v", questions)
	}
	for _, id := range []string{"site.toc.page1", "site.toc.page3", "site.toc.screen"} {
		if root.Find(id).Unread {
			t.Errorf("%s should not be unread", id)
		}
	}
	// Every entry is a ui.page with its own Ref, inside the pane.
	if entry := wantChain(t, root, "site.toc.page2", w.asks.Ref(), "ui.page", "trait.ref", "trait.scroll", "toc", "trait.filter", "pane", "trait.ref", "site", "app"); *entry[0].Subject != w.asks.Ref() {
		t.Fatalf("entry subject = %v", entry[0].Subject)
	}
	wantChain(t, root, "site.toc.screen", screenRef, "ui.page", "trait.ref", "trait.scroll", "toc", "trait.filter", "pane", "trait.ref", "site", "app")
	chain := wantChain(t, root, "site.screen", screenRef, "terminal", "ui.page", "trait.ref", "pane", "trait.ref", "site", "app")
	if chain[0].Subject != nil || *chain[3].Subject != w.pane.Ref() { // after the page's frame and its trait.ref
		t.Fatalf("pane in chain = %v", chain[3].Subject)
	}

	// An active page renders its stored tree; its cards keep their own scope.
	root = PaneSiteView(w.pane, pages, "page1", "")
	wantText(t, frame(t, root, "opt-1", 130, 30), "Compare architectures", "Concentric rings", "open")
	if root.Find("site.screen") != nil {
		t.Fatal("the terminal is shown while another page is active")
	}
	chain = ui.ContextChain(root, "opt-1", nil)
	// choice, the page and its trait.ref, the pane and its trait.ref, site, app.
	if len(chain) != 7 || chain[0].Scope != "choice" || chain[1].Scope != "ui.page" || *chain[1].Subject != w.page.Ref() || chain[3].Scope != "pane" {
		t.Fatalf("chain inside the page = %+v", chain)
	}
	root = PaneSiteView(w.pane, pages, "page2", "")
	wantText(t, frame(t, root, "q-1", 130, 30), "Keep Saved Panes?")
	if chain = ui.ContextChain(root, "q-1", nil); chain[0].Scope != "question" || *chain[1].Subject != w.asks.Ref() {
		t.Fatalf("chain on the question = %+v", chain)
	}

	// The filter narrows the table of contents; the content stays.
	root = PaneSiteView(w.pane, pages, "page1", "QUE")
	if got := tocIDs(root); !reflect.DeepEqual(got, []string{"site.toc.page2"}) {
		t.Fatalf("filtered table of contents = %v", got)
	}
	wantText(t, frame(t, root, "site.toc.page2", 130, 30), "/QUE", "Questions", "Concentric rings")
	wantText(t, frame(t, PaneSiteView(w.pane, pages, "", "zzz"), "", 130, 30), "no page matches")

	// A stored screen page takes the place of the built-in entry.
	screen, _, _ := w.store.Create(data.CreateInput{Kind: data.KindPage, ID: "scr", Fields: map[string]any{
		"title": "Screen", "slug": "screen", "pageKind": "screen", "pinned": true, "pane": w.pane.Ref()}}, owner)
	root = PaneSiteView(w.pane, append(pages, *screen), "scr", "")
	if got := tocIDs(root); got[0] != "site.toc.scr" || len(got) != 4 || root.Find("site.screen") == nil {
		t.Fatalf("table of contents with a stored screen page = %v", got)
	}

	// The same pages feed a picker, unread first.
	pick := PickerFromRecords(w.store.Registry(), "Pages", pages)
	if items := pick.Filtered(); len(items) != 3 || items[0].Ref.ID != "page2" || !items[0].Unread || items[0].Scope != "ui.page" {
		t.Fatalf("picker items = %+v", items)
	}
}

func TestPaneSiteViewNewestFirstWithinTOCRank(t *testing.T) {
	base := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	pane := data.Record{Kind: data.KindPane, ID: "pane1", CreatedAt: base, UpdatedAt: base,
		Fields: map[string]any{"title": "claude"}}
	mkPage := func(id, title string, created, updated time.Time) data.Record {
		return data.Record{
			Kind: data.KindPage, ID: id, CreatedAt: created, UpdatedAt: updated,
			ArchiveStatus: data.ArchiveActive, StarStatus: data.StarUnstarred,
			Fields: map[string]any{
				"title": title, "slug": id, "pageKind": "response",
				"viewedAt": updated.Format(data.TimeFormat),
			},
		}
	}
	oldest := mkPage("p-old", "Oldest", base.Add(1*time.Minute), base.Add(1*time.Minute))
	middle := mkPage("p-mid", "Middle", base.Add(2*time.Minute), base.Add(2*time.Minute))
	newest := mkPage("p-new", "Newest", base.Add(3*time.Minute), base.Add(3*time.Minute))
	updatedOld := mkPage("p-bumped", "Bumped Old", base, base.Add(4*time.Minute))

	// Compact grouped TOC: Screen, then "Pages" group header, then older pages newest-first.
	root := PaneSiteViewWith(pane, []data.Record{oldest, middle, newest, updatedOld}, ScreenPageID, "", SiteOptions{
		CompactTOC: true,
		TOCGrouped: true,
	})
	var gotCompact []string
	var collect func(n *ui.ViewNode)
	collect = func(n *ui.ViewNode) {
		if strings.HasPrefix(n.ID, "site.toc.") && n.ID != "site.toc.scroll" && !strings.HasPrefix(n.ID, TOCGroupPrefix) {
			gotCompact = append(gotCompact, n.ID)
		}
		for i := range n.Children {
			collect(&n.Children[i])
		}
	}
	collect(root.Find("site.toc"))
	want := []string{"site.toc.screen", "site.toc.p-bumped", "site.toc.p-new", "site.toc.p-mid", "site.toc.p-old"}
	if !reflect.DeepEqual(gotCompact, want) {
		t.Fatalf("compact TOC pages newest-first = %v, want %v", gotCompact, want)
	}

	// Card (non-compact) TOC also sorts newest-first within rank.
	cardRoot := PaneSiteView(pane, []data.Record{oldest, middle, newest, updatedOld}, ScreenPageID, "")
	if gotCard := tocIDs(cardRoot); !reflect.DeepEqual(gotCard, want) {
		t.Fatalf("card TOC pages newest-first = %v, want %v", gotCard, want)
	}
}

func TestOutlineView(t *testing.T) {
	w := build(t)
	other, _, _ := w.store.Create(data.CreateInput{Kind: data.KindTask, ID: "proj2", Fields: map[string]any{"title": "Ochazuke v2"}}, owner)
	nodes, err := w.store.TaskTree(false)
	if err != nil {
		t.Fatal(err)
	}
	root := OutlineView(nodes, "leaf", "outline")
	out := frame(t, root, "outline.tree", 90, 14)
	wantText(t, out, "Outline", "2 projects", "5 tasks",
		"▶ Matomeru v2", "project", "active", "P0", "★",
		"├─ ", "✓ Data layer", "done", "P1",
		"└─ ", "! Show pages", "blocked",
		"○ Link cards", "todo",
		"○ Ochazuke v2")
	if strings.Index(out, "Show pages") > strings.Index(out, "Link cards") || strings.Index(out, "Link cards") > strings.Index(out, "Ochazuke v2") {
		t.Fatalf("outline is not in tree order:\n%s", out)
	}
	tree := root.Find("outline.tree")
	if tree.Kind != ui.KindTree || tree.Props["selected"] != 3 || tree.Props["guides"] != true {
		t.Fatalf("tree props = %v", tree.Props)
	}
	chain := wantChain(t, root, "outline.tree", w.leaf.Ref(), "task", "trait.nav", "trait.scroll", "trait.motion", "trait.filter", "trait.select", "trait.fold", "trait.ref", "outline", "trait.filter", "app")
	if chain[0].Facts["depth"] != 2 || chain[0].Facts["project"] != false || chain[0].Facts["workStatus"] != "todo" {
		t.Fatalf("selected row facts = %v", chain[0].Facts)
	}
	// A root task is selected as a project; an unknown selection falls to the first row.
	chain = wantChain(t, OutlineView(nodes, "proj2", "outline"), "outline.tree", other.Ref(), "task", "trait.nav", "trait.scroll", "trait.motion", "trait.filter", "trait.select", "trait.fold", "trait.ref", "outline", "trait.filter", "app")
	if chain[0].Facts["project"] != true {
		t.Fatalf("root row facts = %v", chain[0].Facts)
	}
	wantChain(t, OutlineView(nodes, "gone", "outline"), "outline.tree", w.project.Ref(), "task", "trait.nav", "trait.scroll", "trait.motion", "trait.filter", "trait.select", "trait.fold", "trait.ref", "outline", "trait.filter", "app")
	wantText(t, frame(t, OutlineView(nil, "", "outline"), "outline.tree", 60, 6), "0 projects")
}

// One key snoozes and unsnoozes: every card, table row, outline row, site
// entry and Show page says in facts.snoozed which of the two applies.
func TestSnoozedFact(t *testing.T) {
	w := build(t)
	schema := w.schema(data.KindTask)
	facts := func() (card, row, show, header map[string]any) {
		t.Helper()
		rec, err := w.store.Get(w.sub1.Ref())
		if err != nil {
			t.Fatal(err)
		}
		tbl := TableFromRecords(schema, []data.Record{*rec})
		root, err := loadShow(w.store, rec.Ref(), "show.header")
		if err != nil {
			t.Fatal(err)
		}
		actions := map[string]any{}
		for _, a := range root.Find("show.header").Actions {
			actions[a.Key] = a.Command
		}
		index := IndexView(schema, tbl, "idx")
		return RecordCard(schema, *rec, "c").Facts, index.Find("idx.table").Facts,
			ui.ContextChain(root, "show.header", nil)[0].Facts, actions
	}
	card, row, show, header := facts()
	if card["snoozed"] != false || row["snoozed"] != false || show["snoozed"] != false || header["Z"] != CmdSnooze {
		t.Fatalf("unsnoozed facts: card %v row %v show %v header %v", card["snoozed"], row["snoozed"], show["snoozed"], header["Z"])
	}
	if _, _, err := w.store.Snooze(w.sub1.Ref(), time.Now().Add(time.Hour), owner); err != nil {
		t.Fatal(err)
	}
	card, row, show, header = facts()
	if card["snoozed"] != true || row["snoozed"] != true || show["snoozed"] != true || header["Z"] != CmdUnsnooze {
		t.Fatalf("snoozed facts: card %v row %v show %v header %v", card["snoozed"], row["snoozed"], show["snoozed"], header["Z"])
	}
	// A snooze that has run out reads as not snoozed, with nothing to clean up.
	if _, _, err := w.store.Snooze(w.sub1.Ref(), time.Now().Add(-time.Minute), owner); err != nil {
		t.Fatal(err)
	}
	if card, _, _, _ = facts(); card["snoozed"] != false {
		t.Fatal("a snooze in the past still reads as snoozed")
	}
	// The pane site's entries and the outline carry the fact too.
	if _, _, err := w.store.Snooze(w.asks.Ref(), time.Now().Add(time.Hour), owner); err != nil {
		t.Fatal(err)
	}
	site := PaneSiteView(w.pane, w.all(t, data.KindPage), "", "")
	if site.Find("site.toc.page2").Facts["snoozed"] != true || site.Find("site.toc.page1").Facts["snoozed"] != false {
		t.Fatal("site entries do not say which page is snoozed")
	}
	nodes, err := w.store.TaskTree(false)
	if err != nil {
		t.Fatal(err)
	}
	outline := OutlineView(nodes, "proj", "o")
	if got := outline.Find("o.tree").Facts["snoozed"]; got != false {
		t.Fatalf("outline snoozed fact = %v", got)
	}
}

// A note is its own noun: it shows under the record it is about, and its own
// Show page says what it is about.
func TestNoteShowsWhatItIsAbout(t *testing.T) {
	w := build(t)
	root, err := loadShow(w.store, w.about.Ref(), "")
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, frame(t, root, "", 150, 40), "Loose jot", "note:note2", "About", "Matomeru v2")
	wantChain(t, root, "show.sec.rel.about.out.task:proj", w.project.Ref(), "task", "trait.ref", "trait.filter", "trait.scroll", "note", "trait.ref", "show", "app")
	// The filter over every field finds a record by a field no column shows.
	tbl := TableFromRecords(w.schema(data.KindTask), w.all(t, data.KindTask))
	tbl.Query, tbl.FilterField = "rebuild on ochazuke", AnyField
	if rows := tbl.Filtered(); len(rows) != 1 || rows[0].ID != "task:proj" {
		t.Fatalf("filter on any field = %v", rows)
	}
}

func TestCompactTOCFocusContrastAndMovingCursor(t *testing.T) {
	w := build(t)
	site := PaneSiteViewWith(w.pane, w.all(t, data.KindPage), ScreenPageID, "", SiteOptions{
		CompactTOC: true,
		TOCGrouped: true,
	})
	th := ui.DefaultDarkTheme()
	// Focus on page2 while Screen remains the active (open) page.
	f, solved := ui.Render(site, th, "site.toc.page2", 130, 30)
	plain := stripANSI(f.ANSI)
	if !strings.Contains(plain, "◆\u00a0▣\u00a0Screen") {
		t.Fatalf("active unfocused Screen row should show ◆ marker, got:\n%s", plain)
	}
	if strings.Contains(plain, "▸\u00a0▣\u00a0Screen") {
		t.Fatalf("unfocused Screen row must not show focus cursor ▸, got:\n%s", plain)
	}
	if !strings.Contains(plain, "▸\u00a0?\u00a0Questions") {
		t.Fatalf("focused compact TOC row should show ▸ cursor, got:\n%s", plain)
	}
	rScreen := solved.Rects["site.toc.screen"]
	rPage2 := solved.Rects["site.toc.page2"]
	ansiRows := strings.Split(f.ANSI, "\n")
	// DefaultDarkTheme selection color is #3b4f87 -> 48;2;59;79;135.
	const selBg = "48;2;59;79;135"
	if !strings.Contains(ansiRows[rPage2.Y], selBg) {
		t.Fatalf("focused compact TOC row missing selection background %q: %q", selBg, ansiRows[rPage2.Y])
	}
	if strings.Contains(ansiRows[rScreen.Y], selBg) {
		t.Fatalf("unfocused compact TOC row must not carry selection background: %q", ansiRows[rScreen.Y])
	}
}

func TestShowViewRendersFullBodyMarkdownPanel(t *testing.T) {
	w := build(t)
	fullBody := "**Team update — ALDI link repair**\n\n- Switched audit to live IPP Mesh\n- Fixed and published 174 links across 52 pages"
	note, _, err := w.store.Create(data.CreateInput{
		Kind: data.KindNote,
		Fields: map[string]any{
			"title": "**Team update — ALDI link repair**",
			"body":  fullBody,
		},
	}, owner)
	if err != nil {
		t.Fatal(err)
	}

	// Default ShowView includes the full Markdown Body panel at the top of show.related.
	root, err := loadShow(w.store, note.Ref(), "show.header")
	if err != nil {
		t.Fatal(err)
	}
	panel := root.Find("show.content.body")
	if panel == nil {
		t.Fatal("ShowView missing show.content.body panel for multi-line note body")
	}
	if panel.Title != "Body" {
		t.Fatalf("unexpected content panel title=%q", panel.Title)
	}
	md := panel.Find("show.content.body.md")
	if md == nil || md.Kind != ui.KindMarkdown || md.Props["markdown"] != fullBody {
		t.Fatalf("expected KindMarkdown with full verbatim body, got %+v", md)
	}
	// Verify rendered Show screen displays the full bullet lines without opening edit.
	frame, _ := ui.Render(root, ui.DefaultDarkTheme(), "show.header", 140, 36)
	plain := stripANSI(frame.ANSI)
	if !strings.Contains(plain, "Switched audit to live IPP Mesh") || !strings.Contains(plain, "174 links across 52 pages") {
		t.Fatalf("rendered Show page missing full body text:\n%s", plain)
	}
	// Body rendered in show.content.body must NOT be duplicated in Props or show.header summary.
	if root.Find("show.prop.body") != nil {
		t.Fatal("Props should omit Body when show.content.body is rendered")
	}
	if hdr := root.Find("show.header"); hdr != nil {
		if sum, _ := hdr.Props["summary"].(string); sum != "" {
			t.Fatalf("show.header should not duplicate body as truncated summary, got %q", sum)
		}
	}

	// Opt-out (ShowContent: false) cleanly omits content panels and keeps legacy Props + summary.
	noContent, err := loadShowWith(w.store, note.Ref(), "show.header", ShowOptions{ShowMetadata: true, ShowEmptyRelations: true, ShowContent: false})
	if err != nil {
		t.Fatal(err)
	}
	if noContent.Find("show.content.body") != nil {
		t.Fatal("ShowOptions{ShowContent: false} should omit show.content.body")
	}
	foundBodyProp := noContent.Find("show.prop.body") != nil
	if !foundBodyProp {
		t.Fatal("ShowOptions{ShowContent: false} should keep Body row in props")
	}
}

func TestShowViewDeclarativeFormatsAndResolvedFiles(t *testing.T) {
	w := build(t)

	// 1. Code format (command.command) & Markdown format (command.notes) — full wrapped text, omitted from Props.
	longCmd := "go test -race -count=1 ./data ./views ./app -run 'TestShowViewDeclarativeFormatsAndResolvedFiles'"
	cmdRec, _, err := w.store.Create(data.CreateInput{
		Kind: data.KindCommand,
		Fields: map[string]any{
			"title":   "Run full show suite",
			"command": longCmd,
			"notes":   "Runs with race detector enabled.",
		},
	}, owner)
	if err != nil {
		t.Fatal(err)
	}
	cmdRoot, err := loadShow(w.store, cmdRec.Ref(), "show.header")
	if err != nil {
		t.Fatal(err)
	}
	if codeNode := cmdRoot.Find("show.content.command.code"); codeNode == nil || codeNode.Kind != ui.KindText || codeNode.Props["text"] != longCmd || codeNode.Props["wrap"] != true {
		t.Fatalf("expected wrapped KindText for code field, got %+v", codeNode)
	}
	if notesNode := cmdRoot.Find("show.content.notes.md"); notesNode == nil || notesNode.Kind != ui.KindMarkdown {
		t.Fatalf("expected KindMarkdown for notes field, got %+v", notesNode)
	}

	// 2. Text format (context.value) & List format (question.choices) — no map[...] truncation.
	ctxRec, _, err := w.store.Create(data.CreateInput{
		Kind: data.KindContext,
		Fields: map[string]any{
			"title": "Design doc URL",
			"value": "https://example.com/very/long/path/to/design/architecture/spec?section=show-pages&rev=42",
		},
	}, owner)
	if err != nil {
		t.Fatal(err)
	}
	ctxRoot, err := loadShow(w.store, ctxRec.Ref(), "show.header")
	if err != nil {
		t.Fatal(err)
	}
	if valNode := ctxRoot.Find("show.content.value.text"); valNode == nil || valNode.Kind != ui.KindText || valNode.Props["wrap"] != true {
		t.Fatalf("expected wrapped KindText for context.value, got %+v", valNode)
	}

	qRec, _, err := w.store.Create(data.CreateInput{
		Kind: data.KindQuestion,
		Fields: map[string]any{
			"prompt":  "Choose scroll behavior",
			"details": "How should ctrl+d behave when focused on show.header?",
			"choices": []any{
				map[string]any{"id": "scroll", "label": "Scroll body", "description": "Scroll show.related viewport"},
				map[string]any{"id": "focus", "label": "Jump focus"},
			},
			"answer": "Scroll body when content overflows.",
		},
	}, owner)
	if err != nil {
		t.Fatal(err)
	}
	qRoot, err := loadShow(w.store, qRec.Ref(), "show.header")
	if err != nil {
		t.Fatal(err)
	}
	choicesNode := qRoot.Find("show.content.choices.list")
	if choicesNode == nil || choicesNode.Kind != ui.KindText {
		t.Fatalf("expected bulleted KindText for choices, got %+v", choicesNode)
	}
	choicesText, _ := choicesNode.Props["text"].(string)
	if strings.Contains(choicesText, "map[") || !strings.Contains(choicesText, "• Scroll body — Scroll show.related viewport") || !strings.Contains(choicesText, "• Jump focus") {
		t.Fatalf("unexpected formatted choices list: %q", choicesText)
	}

	// 3. File-backed ContentFile resolution via ResolvedFiles (prefers inline body when non-empty).
	docRec, _, err := w.store.Create(data.CreateInput{
		Kind: data.KindDocument,
		Fields: map[string]any{
			"title":    "File-backed plan",
			"filePath": "/tmp/plan.md",
		},
	}, owner)
	if err != nil {
		t.Fatal(err)
	}
	diskBody := "# Plan from disk\n\n- Step 1\n- Step 2"
	docOpts := DefaultShowOptions()
	docOpts.Layout = ShowLayoutClassic
	docOpts.ResolvedFiles = map[string]string{"filePath": diskBody}
	relOff, propsOff := 4, 2
	docOpts.RelatedScrollOffset = &relOff
	docOpts.PropsScrollOffset = &propsOff
	docRoot, err := loadShowWith(w.store, docRec.Ref(), "show.header", docOpts)
	if err != nil {
		t.Fatal(err)
	}
	if md := docRoot.Find("show.content.body.md"); md == nil || md.Props["markdown"] != diskBody {
		t.Fatalf("expected disk body in show.content.body.md, got %+v", md)
	}
	// File path stays visible in Props even though its content rendered in Body.
	if row := docRoot.Find("show.prop.filePath"); row == nil || row.Facts["copy"] != "/tmp/plan.md" {
		t.Fatalf("expected the File path row to remain in Props, got %+v", row)
	}
	if rel := docRoot.Find("show.related"); rel == nil || rel.Props["offset"] != 4 {
		t.Fatalf("expected show.related offset=4, got %+v", rel)
	}
	if ps := docRoot.Find("show.props.scroll"); ps == nil || ps.Kind != ui.KindScroll || ps.Props["offset"] != 2 {
		t.Fatalf("expected show.props.scroll offset=2, got %+v", ps)
	}

	// Non-empty inline body takes precedence over ResolvedFiles.
	inlineDoc, _, err := w.store.Create(data.CreateInput{
		Kind: data.KindDocument,
		Fields: map[string]any{
			"title":    "Inline wins",
			"filePath": "/tmp/plan.md",
			"body":     "Inline body wins over disk.",
		},
	}, owner)
	if err != nil {
		t.Fatal(err)
	}
	inlineRoot, err := loadShowWith(w.store, inlineDoc.Ref(), "show.header", docOpts)
	if err != nil {
		t.Fatal(err)
	}
	if md := inlineRoot.Find("show.content.body.md"); md == nil || md.Props["markdown"] != "Inline body wins over disk." {
		t.Fatalf("expected inline body to take precedence over ResolvedFiles, got %+v", md)
	}

	// 4. Undeclared extension string field (> 40 chars) falls back to a full content panel.
	extRec, _, err := w.store.Create(data.CreateInput{
		Kind: "gh.issue",
		ID:   "99",
		Fields: map[string]any{
			"title":   "Support custom schemas",
			"details": "This undeclared extension field exceeds forty characters so ShowView must render it in full.",
		},
	}, owner)
	if err != nil {
		t.Fatal(err)
	}
	extRoot, err := loadShow(w.store, extRec.Ref(), "show.header")
	if err != nil {
		t.Fatal(err)
	}
	if extRoot.Find("show.content.details") == nil {
		t.Fatal("expected undeclared >40-char string field to render in show.content.details")
	}
}

func TestEditViewBadgeFollowsWriter(t *testing.T) {
	w := build(t)
	schema := w.schema(data.KindTask)
	schema.RecordSource = "harnesses"
	rec := w.sub1
	fm := FormForRecordWith(schema, &rec, EditOptions{})
	has := func(root ui.ViewNode, text string) bool {
		for _, b := range root.Badges {
			if b.Text == text {
				return true
			}
		}
		return false
	}
	if root := EditViewWith(schema, &rec, fm, "edit", false); has(root, "edits write harnesses") {
		t.Fatalf("no writer: badges = %v", root.Badges)
	}
	if root := EditViewWith(schema, &rec, fm, "edit", true); !has(root, "edits write harnesses") {
		t.Fatalf("writer: badges = %v", root.Badges)
	}
}

// The TOC filter follows the match mode it is given: a title matched only by
// letters in order stays under fuzzy and drops under substring; a bad regex
// does not panic.
func TestTOCFilterHonorsMatchMode(t *testing.T) {
	w := build(t)
	pages := w.all(t, data.KindPage)
	has := func(mode traits.MatchMode, q string) bool {
		site := PaneSiteViewWith(w.pane, pages, ScreenPageID, q, SiteOptions{CompactTOC: true, MatchMode: mode})
		return site.Find("site.toc.page1") != nil
	}
	if !has(traits.MatchFuzzy, "cmpar") {
		t.Fatal("fuzzy cmpar should keep Compare architectures")
	}
	if has(traits.MatchSubstring, "cmpar") {
		t.Fatal("substring cmpar should drop Compare architectures")
	}
	_ = has(traits.MatchRegex, "([")
}
