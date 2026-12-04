package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/core"
)

func pageListIDs(a *App) []string {
	var ids []string
	for _, tb := range a.topTabs() {
		ids = append(ids, tb.id)
	}
	return ids
}

// opensAsAddedPage reports whether opening the active page kept every
// numbered tab in place and added the page after them (pages.keepOpen).
func opensAsAddedPage(a *App, before []topTabDef) bool {
	after := a.topTabs()
	return len(after) == len(before)+1 && slices.Equal(after[:len(before)], before) && after[len(before)].id == a.Space()
}

// The page list only grows or stays through ordinary work (opening pages,
// navigating, records, pickers confirmed in a promoted tab, back past a
// tab's first page, archiving and deleting what a page shows, an agent
// updating and deleting its page); the close verb then removes exactly the
// current page, whichever kind it is.
func TestPagesStayOpenUntilClosed(t *testing.T) {
	a, d := demoLegacy(t)
	agent := core.Actor{Kind: "agent", ID: "worker-1"}
	send := func(id string, args map[string]any, target *core.Ref) {
		t.Helper()
		d.Send(core.CommandEvent{Command: core.Command{ID: id, Args: args, Target: target, Actor: User}})
	}
	prev := pageListIDs(a)
	step := func(what string) {
		t.Helper()
		_ = d.Frame()
		now := pageListIDs(a)
		for _, id := range prev {
			if !slices.Contains(now, id) {
				t.Fatalf("%s removed page %q\nbefore %v\nafter  %v", what, id, prev, now)
			}
		}
		prev = now
	}

	res, err := a.Store.Query(data.Query{Kind: data.KindTask})
	if err != nil {
		t.Fatal(err)
	}
	var project, task data.Record
	for _, rec := range res.Items {
		if _, child := rec.RefField("parent"); child && task.ID == "" {
			task = rec
		} else if !child && project.ID == "" {
			project = rec
		}
	}
	if project.ID == "" || task.ID == "" {
		t.Fatal("demo data has no project and child task")
	}

	send(CmdProjectTabOpen, map[string]any{"id": project.ID}, nil)
	projectTab := projectTabID(project.ID)
	step("opening a project tab")

	a.Shell.State = a.settle(a.show(a.State(), task.Ref()))
	showTab := a.State().ActivePage
	if !isViewTabID(showTab) {
		t.Fatalf("show opened %q, not a Show tab", showTab)
	}
	step("opening a record")
	d.Keys("H")
	if a.State().ActivePage == showTab || a.viewTabByID(showTab) == nil {
		t.Fatalf("back past the tab's first page: active %q, tab kept %v", a.State().ActivePage, a.viewTabByID(showTab) != nil)
	}
	step("back past a Show tab's first page")

	openIndexPage(t, a, d, data.KindTask)
	indexPage := a.State().ActivePage
	step("opening a noun index")
	d.Keys("]")
	step("page.next away from the noun index")
	if !slices.Contains(prev, indexPage) {
		t.Fatalf("noun index %q left the list after moving away: %v", indexPage, prev)
	}

	d.Keys("g", "n")
	d.Keys("\"")
	pickerTab := a.State().ActivePage
	if vt := a.viewTabByID(pickerTab); vt == nil || vt.body == nil {
		t.Fatalf("\" did not promote the picker: active %q", pickerTab)
	}
	step("promoting a picker to a tab")
	d.Keys("enter")
	if a.viewTabByID(pickerTab) == nil {
		t.Fatalf("confirming the promoted picker closed its tab")
	}
	step("confirming the promoted picker")
	a.Shell.State = a.openSpace(a.State(), pickerTab)
	d.Keys("esc")
	step("esc on the promoted picker")

	taskRef := task.Ref()
	send("record.archive", nil, &taskRef)
	step("archiving the shown record")

	raw := json.RawMessage(`{"slug":"agent-notes","title":"Agent notes","pageKind":"app","root":{"kind":"markdown","id":"agent.md","props":{"markdown":"one"}}}`)
	if _, err := a.Router.Call(t.Context(), agent, mcpui.ToolCreatePage, raw); err != nil {
		t.Fatal(err)
	}
	wake(d)
	send(core.CmdPageOpen, map[string]any{"id": "agent-notes"}, nil)
	step("an agent creating a page")
	raw = json.RawMessage(strings.ReplaceAll(string(raw), "Agent notes", "Agent notes v2"))
	if _, err := a.Router.Call(t.Context(), agent, mcpui.ToolCreatePage, raw); err != nil {
		t.Fatal(err)
	}
	wake(d)
	step("an agent updating its page")
	pages, err := a.Store.Query(data.Query{Kind: data.KindPage, FilterField: "slug", Query: "agent-notes"})
	if err != nil || len(pages.Items) == 0 {
		t.Fatalf("agent page record: %v %v", pages, err)
	}
	if _, err := a.Store.Delete(pages.Items[0].Ref(), agent); err != nil {
		t.Fatal(err)
	}
	wake(d)
	step("an agent deleting its page")
	a.Shell.State = a.openSpace(a.State(), "agent-notes")
	if frame := d.Frame(); !strings.Contains(frame, "not defined any more") {
		t.Fatalf("a remembered page whose definition is gone does not say so:\n%s", frame)
	}

	if _, err := a.Store.Delete(project.Ref(), User); err != nil {
		t.Fatal(err)
	}
	wake(d)
	step("deleting the project a tab shows")
	if !slices.Contains(prev, projectTab) {
		t.Fatalf("project tab %q left the list when its project was deleted", projectTab)
	}

	for _, id := range []string{"agent-notes", indexPage, showTab, pickerTab, projectTab} {
		a.Shell.State = a.openSpace(a.State(), id)
		before := pageListIDs(a)
		send(CmdViewTabClose, nil, nil)
		after := pageListIDs(a)
		want := slices.DeleteFunc(slices.Clone(before), func(x string) bool { return x == id })
		if !slices.Equal(after, want) {
			t.Fatalf("closing %q:\nbefore %v\nafter  %v\nwant   %v", id, before, after, want)
		}
	}
}

// pages.keepOpen off: back past a Show tab's first page closes it, and a
// noun index leaves the list once the user moves away.
func TestPagesKeepOpenOff(t *testing.T) {
	a, d := demoLegacy(t)
	setSettingForTest(t, a, SetPagesKeepOpen, false)
	res, err := a.Store.Query(data.Query{Kind: data.KindTask})
	if err != nil || len(res.Items) == 0 {
		t.Fatalf("tasks: %v", err)
	}
	a.Shell.State = a.settle(a.show(a.State(), res.Items[0].Ref()))
	showTab := a.State().ActivePage
	d.Keys("H")
	if a.viewTabByID(showTab) != nil {
		t.Fatalf("pages.keepOpen=false: back past the first page left tab %q open", showTab)
	}
	openIndexPage(t, a, d, data.KindTask)
	indexPage := a.State().ActivePage
	d.Keys("]")
	if slices.Contains(pageListIDs(a), indexPage) {
		t.Fatalf("pages.keepOpen=false: noun index %q stayed listed after moving away", indexPage)
	}
}
