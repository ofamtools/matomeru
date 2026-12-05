package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/picker"
)

// globalSearchFixture adds records of four nouns that share the word
// "zephyr": two tasks (one archived), a note about the first task, a user
// noun (recipe), and a served noun (fake.gadget). names maps a short name to
// each ref's text.
func globalSearchFixture(t *testing.T, a *App) map[string]string {
	t.Helper()
	a.Store.Registry().Register(
		data.Schema{Kind: "recipe", Title: "Recipe", Plural: "Recipes", SummaryField: "title",
			Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}, {Name: "servings", Type: core.ParamInt}}},
		data.Schema{Kind: "fake.gadget", Title: "Gadget", Plural: "Gadgets", SummaryField: "title", RecordSource: "fakegadget",
			Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}}},
	)
	a.RegisterRecordSource("fakegadget", RecordSourceFuncs{
		List: func(_ context.Context, kind string) ([]data.Record, error) {
			return []data.Record{{Kind: kind, ID: "g1", Fields: map[string]any{"title": "Zephyr gadget"}, ArchiveStatus: data.ArchiveActive}}, nil
		},
		Rev: func(string) int64 { return 1 },
	})
	a.externalRecords("fake.gadget")
	a.WaitBackground()
	a.Shell.Update(wakeMsg())

	names := map[string]string{"gadget": "fake.gadget:g1"}
	add := func(name, kind string, fields map[string]any) core.Ref {
		rec, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
		if err != nil {
			t.Fatal(err)
		}
		names[name] = data.RefText(rec.Ref())
		return rec.Ref()
	}
	task := add("task", data.KindTask, map[string]any{"title": "Zephyr login fix", "priority": "P1"})
	add("task2", data.KindTask, map[string]any{"title": "Zephyr docs", "priority": "P3"})
	old := add("old", data.KindTask, map[string]any{"title": "Zephyr old migration", "priority": "P1"})
	note := add("note", data.KindNote, map[string]any{"title": "Zephyr auth notes"})
	add("recipe", "recipe", map[string]any{"title": "Zephyr curry", "servings": 4})
	if _, _, err := a.Store.Relate(data.RelateInput{From: note, Kind: data.RelAbout, To: task}, User); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []core.Ref{task, note} {
		if _, err := a.Store.Tag(ref, "zurgent", User); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := a.Store.Archive(old, User); err != nil {
		t.Fatal(err)
	}
	return names
}

// globalSearchHits are the refs the open search picker lists.
func globalSearchHits(t *testing.T, a *App) []string {
	t.Helper()
	mod := a.activePicker(globalSearchModalID)
	if mod == nil {
		t.Fatalf("global search is not open (modal %q)", a.Modal())
	}
	var out []string
	for _, it := range mod.Model().Filtered() {
		out = append(out, it.ID)
	}
	slices.Sort(out)
	return out
}

func refsOf(names map[string]string, short ...string) []string {
	out := make([]string, 0, len(short))
	for _, s := range short {
		out = append(out, names[s])
	}
	slices.Sort(out)
	return out
}

// & opens global search on a normal page, and each kind of query narrows to
// the right records across four nouns, one of them served.
func TestGlobalSearchQueries(t *testing.T) {
	a, d := demo(t)
	names := globalSearchFixture(t, a)
	d.Keys("&")
	if a.Modal() != globalSearchModalID || a.Mode() != ModePickerFilter {
		t.Fatalf("& opened modal %q mode %q", a.Modal(), a.Mode())
	}
	d.Type("zephyr")
	if got, want := globalSearchHits(t, a), refsOf(names, "task", "task2", "note", "recipe", "gadget"); !slices.Equal(got, want) {
		t.Fatalf("typed zephyr: %v, want %v", got, want)
	}
	// The query line's alt+a (picker.insert toggle, shared with every
	// picker) adds and removes archiveStatus=archived: archived records only.
	d.Keys("alt+a")
	if got := globalSearchHits(t, a); !slices.Equal(got, refsOf(names, "old")) {
		t.Fatalf("alt+a: %v, want the archived task", got)
	}
	d.Keys("alt+a")
	if got := len(globalSearchHits(t, a)); got != 5 {
		t.Fatalf("alt+a again: %d hits, want 5", got)
	}
	pm := a.activePicker(globalSearchModalID).Model()
	cases := []struct {
		q    string
		want []string
	}{
		{"#zurgent", []string{"task", "note"}},
		{"kind:task zephyr", []string{"task", "task2"}},
		{"zephyr priority:P1", []string{"task"}},
		{"about.priority:P1", []string{"note"}},
		{"kind:task about>0 zephyr", []string{"task"}},
		{"kind:recipe servings>3", []string{"recipe"}},
	}
	for _, c := range cases {
		pm.SetQuery(c.q)
		if got, want := globalSearchHits(t, a), refsOf(names, c.want...); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", c.q, got, want)
		}
	}
	// Rows name the noun and the property that matched.
	pm.SetQuery("zephyr priority:P1")
	if it, ok := pm.Focused(); !ok || !strings.Contains(it.Subtitle, "matched") || !strings.Contains(it.Subtitle, "priority") || it.Badges[0].Text != "Task" {
		t.Errorf("row = %+v", it)
	}

	// An invalid regex is a message in the picker, which keeps working.
	pm.SetQuery("@mode:regex zephyr(")
	if pm.FilterError() == "" || !strings.Contains(strings.Join(badgeTexts(a), " "), "query:") {
		t.Errorf("invalid regex: err %q badges %v", pm.FilterError(), badgeTexts(a))
	}
	pm.SetQuery("kind:recipe zephyr")
	if pm.FilterError() != "" || len(globalSearchHits(t, a)) != 1 {
		t.Errorf("after a valid query: err %q hits %v", pm.FilterError(), globalSearchHits(t, a))
	}

	// enter opens the focused record's page.
	d.Keys("enter")
	if a.Modal() != "" || !strings.Contains(d.Frame(), "Zephyr curry") {
		t.Fatalf("enter: modal %q space %q\n%s", a.Modal(), a.Space(), d.Frame())
	}
}

// In the live app each edit searches in the background after the delay, and
// a newer edit drops the older search.
func TestGlobalSearchBackground(t *testing.T) {
	a, d := demo(t)
	names := globalSearchFixture(t, a)
	setSettingForTest(t, a, SetSearchGlobalDelayMs, 1)
	d.Keys("&")
	a.opts.Live = true
	pm := a.activePicker(globalSearchModalID).Model()
	pm.SetQuery("kind:recipe zephyr")
	pm.SetQuery("#zurgent")
	if !slices.Contains(badgeTexts(a), "searching…") {
		t.Errorf("no searching badge while it runs: %v", badgeTexts(a))
	}
	a.WaitBackground()
	a.Shell.Update(wakeMsg())
	if got, want := globalSearchHits(t, a), refsOf(names, "task", "note"); !slices.Equal(got, want) {
		t.Errorf("after the searches: %v, want %v (the last edit's rows)", got, want)
	}
}

func badgeTexts(a *App) []string {
	var out []string
	for _, b := range a.activePicker(globalSearchModalID).View(120, 36).Badges {
		out = append(out, b.Text)
	}
	return out
}

// a (after esc) turns archived records on for the open search; the setting
// sets where it starts.
func TestGlobalSearchArchived(t *testing.T) {
	for _, on := range []bool{false, true} {
		a, d := demo(t)
		names := globalSearchFixture(t, a)
		setSettingForTest(t, a, SetSearchGlobalIncludeArchived, on)
		d.Keys("&")
		d.Type("kind:task zephyr")
		want := []string{"task", "task2"}
		if on {
			want = append(want, "old")
		}
		if got := globalSearchHits(t, a); !slices.Equal(got, refsOf(names, want...)) {
			t.Fatalf("setting %v: %v, want %v", on, got, refsOf(names, want...))
		}
		d.Keys("esc", "a")
		if a.Modal() != globalSearchModalID {
			t.Fatalf("a closed the search (modal %q status %q)", a.Modal(), a.Status())
		}
		if got := len(globalSearchHits(t, a)); (on && got != 2) || (!on && got != 3) {
			t.Errorf("setting %v, after a: %d hits (status %q)", on, got, a.Status())
		}
	}
}

// search.global.limit keeps that many rows and the status says it cut.
func TestGlobalSearchLimit(t *testing.T) {
	for _, limit := range []int{2, 0} {
		a, d := demo(t)
		globalSearchFixture(t, a)
		setSettingForTest(t, a, SetSearchGlobalLimit, limit)
		d.Keys("&")
		d.Type("zephyr")
		got := len(globalSearchHits(t, a))
		cut := strings.Contains(strings.Join(badgeTexts(a), " "), "of 5 · limit 2")
		if (limit == 2 && (got != 2 || !cut)) || (limit == 0 && (got != 5 || cut)) {
			t.Errorf("limit %d: %d rows, badges %v", limit, got, badgeTexts(a))
		}
	}
}

// search.global.currentProject narrows to the project the search opened in;
// p turns it off.
func TestGlobalSearchCurrentProject(t *testing.T) {
	for _, on := range []bool{false, true} {
		a, d := demo(t)
		names := globalSearchFixture(t, a)
		setSettingForTest(t, a, SetSearchGlobalCurrentProject, on)
		d.Send(core.CommandEvent{Command: core.Command{ID: CmdSearchGlobal, Args: map[string]any{"project": names["task"], "query": "zephyr"}, Actor: User}})
		got := globalSearchHits(t, a)
		if on && !slices.Equal(got, refsOf(names, "task")) {
			t.Errorf("project on: %v", got)
		}
		if !on && len(got) != 5 {
			t.Errorf("project off: %v", got)
		}
		d.Keys("esc", "p")
		if after := len(globalSearchHits(t, a)); (on && after != 5) || (!on && after != 1) {
			t.Errorf("setting %v, after p: %d hits", on, after)
		}
	}
}

// search.global.multiline: shift+enter starts a new line of the query (a
// space to the query) and the picker draws each line; off, the key adds
// nothing and a pasted line break shows as ↵.
func TestGlobalSearchMultiline(t *testing.T) {
	for _, on := range []bool{true, false} {
		a, d := demo(t)
		names := globalSearchFixture(t, a)
		setSettingForTest(t, a, SetSearchGlobalMultiline, on)
		d.Keys("&")
		d.Type("zephyr")
		d.Keys("shift+enter")
		d.Type("kind:note")
		pm := a.activePicker(globalSearchModalID).Model()
		if on {
			if pm.Query != "zephyr\nkind:note" || !slices.Equal(globalSearchHits(t, a), refsOf(names, "note")) {
				t.Fatalf("multiline: query %q hits %v", pm.Query, globalSearchHits(t, a))
			}
			frame := d.Frame()
			if !strings.Contains(frame, "❯ zephyr") || strings.Contains(frame, "zephyr kind:note") || !strings.Contains(frame, "kind:note") {
				t.Fatalf("the two lines are not drawn on two rows:\n%s", frame)
			}
			continue
		}
		if strings.Contains(pm.Query, "\n") {
			t.Fatalf("multiline off: shift+enter added a line break: %q", pm.Query)
		}
		pm.SetQuery("")
		d.Send(core.CommandEvent{Command: core.Command{ID: "picker.insert", Args: map[string]any{"text": "zephyr\nkind:note"}}})
		if frame := d.Frame(); !strings.Contains(frame, "zephyr↵kind:note") || !slices.Equal(globalSearchHits(t, a), refsOf(names, "note")) {
			t.Fatalf("multiline off: a pasted line break:\n%s", frame)
		}
	}
}

func parseRefForTest(t *testing.T, s string) core.Ref {
	t.Helper()
	ref, ok := parseHintRecordRef(s)
	if !ok {
		t.Fatalf("bad ref %q", s)
	}
	return ref
}

// & reaches global search from a live terminal through the leader and from
// a record page; " moves it into a tab where typing, results and enter keep
// working.
func TestGlobalSearchReachAndTab(t *testing.T) {
	a, d := demoLegacy(t)
	names := globalSearchFixture(t, a)
	d.Keys("enter")
	if a.Mode() != ModeTerminal {
		t.Fatalf("expected the live terminal, got %q", a.Mode())
	}
	d.Keys("ctrl+a", "&")
	if a.Modal() != globalSearchModalID {
		t.Fatalf("ctrl+a & in the terminal: modal %q mode %q", a.Modal(), a.Mode())
	}
	d.Keys("esc", "esc", "esc") // the escape guard asks for a second esc to close
	if a.Modal() != "" {
		t.Fatalf("esc left %q open (status %q)", a.Modal(), a.Status())
	}
	d.Keys("ctrl+a", "d")

	// From a record page.
	a.Shell.State = a.jumpRoute(a.State(), parseRefForTest(t, names["recipe"]), "")
	d.Keys("&")
	if a.Modal() != globalSearchModalID {
		t.Fatalf("& on a record page (%q, mode %q): modal %q", a.Space(), a.Mode(), a.Modal())
	}

	// Into a tab: the same picker keeps searching and opening.
	d.Type("kind:note zephyr")
	d.Keys("esc", "\"")
	if a.Modal() != "" || a.pageModal(a.State()) == nil {
		t.Fatalf("\" did not move the search into a tab (modal %q page %q)", a.Modal(), a.Space())
	}
	tabbed, _ := a.pageModal(a.State()).(interface{ Model() *picker.Model })
	d.Keys("i")
	d.Type(" #zurgent")
	var ids []string
	for _, it := range tabbed.Model().Filtered() {
		ids = append(ids, it.ID)
	}
	if !slices.Equal(ids, []string{names["note"]}) {
		t.Fatalf("typing in the tab: %v (query %q)", ids, tabbed.Model().Query)
	}
	d.Keys("enter")
	if !strings.Contains(d.Frame(), "Zephyr auth notes") {
		t.Fatalf("enter in the tab did not open the task:\n%s", d.Frame())
	}
}
