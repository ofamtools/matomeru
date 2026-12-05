package app

import (
	"context"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// nounsPageFixture adds to a demo app a user noun with stored records, a served
// noun with an archived record and an extension noun, and returns them.
func nounsPageFixture(t *testing.T, settings map[string]any) (*App, *Driver) {
	t.Helper()
	withPage := map[string]any{SetExplorerGnOpens: "page"}
	for k, v := range settings {
		withPage[k] = v
	}
	settings = withPage
	a, d := newRouteApp(t, settings)
	reg := a.Store.Registry()
	reg.Register(data.Schema{Kind: "user.widget", Title: "Widget", Plural: "Widgets", SummaryField: "title",
		Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}}})
	for _, title := range []string{"Gear", "Cog"} {
		if _, _, err := a.Store.Create(data.CreateInput{Kind: "user.widget", Fields: map[string]any{"title": title}}, User); err != nil {
			t.Fatal(err)
		}
	}
	routeTestRecord(t, a, "user.widget", true)

	served := func(kind string, titles ...string) RecordSource {
		return RecordSourceFuncs{
			List: func(_ context.Context, _ string) ([]data.Record, error) {
				var out []data.Record
				for i, title := range titles {
					out = append(out, data.Record{Kind: kind, ID: string(rune('a' + i)), Fields: map[string]any{"title": title}})
				}
				return out, nil
			},
			Rev: func(string) int64 { return 1 },
		}
	}
	reg.Register(data.Schema{Kind: "fake.thing", Title: "Thing", Plural: "Things", SummaryField: "title", RecordSource: "fake",
		Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}}})
	a.RegisterRecordSource("fake", served("fake.thing", "Alpha thing", "Beta thing"))
	reg.Register(data.Schema{Kind: "ext.gadget", Title: "Gadget", Plural: "Gadgets", SummaryField: "title",
		Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}}})
	a.bindKindSource("ext.gadget", extSourcePrefix+"o-fake")
	a.RegisterRecordSource(extSourcePrefix+"o-fake", served("ext.gadget", "Sprocket"))
	return a, d
}

func settleNouns(a *App) {
	a.WaitBackground()
	a.Shell.Update(wakeMsg())
}

// nounRow is the nouns page's record of kind, as the page's source serves it.
func nounRecordOf(t *testing.T, a *App, kind string) data.Record {
	t.Helper()
	src := a.ext.recordSources[definitionSourcePrefix+"nouns"]
	src.Revision("noun")
	recs, err := src.Records(context.Background(), "noun")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if r.ID == kind {
			return r
		}
	}
	t.Fatalf("no noun record %q", kind)
	return data.Record{}
}

// g n opens the nouns page: every registered noun is a row with the record
// and archived counts g n, the Pages picker and the page agree on.
func TestExplorerListsEveryNounWithCounts(t *testing.T) {
	a, d := nounsPageFixture(t, nil)
	d.Keys("g", "n")
	settleNouns(a)
	if a.Space() != "index:noun" || a.Modal() != "" {
		t.Fatalf("g n: on %q, modal %q", a.Space(), a.Modal())
	}
	settleNouns(a)
	for _, schema := range a.Store.Registry().List() {
		rec := nounRecordOf(t, a, schema.Kind)
		active, archived, _ := a.nounTally(schema.Kind)
		if schema.Kind == "noun" {
			continue // counts itself: checked below
		}
		if rec.Fields["recordCount"] != active || rec.Fields["archivedCount"] != archived {
			t.Errorf("%s: row %v/%v, tally %d/%d", schema.Kind, rec.Fields["recordCount"], rec.Fields["archivedCount"], active, archived)
		}
		if got := a.nounCount(schema.Kind, routeSchemeIndex); got != active || a.schemaCount(schema.Kind) != active {
			t.Errorf("%s: g n %d, ' %d, tally %d", schema.Kind, got, a.schemaCount(schema.Kind), active)
		}
	}
	want := map[string][2]int{"user.widget": {2, 1}, "fake.thing": {2, 0}, "ext.gadget": {1, 0}}
	for kind, counts := range want {
		rec := nounRecordOf(t, a, kind)
		if rec.Fields["recordCount"] != counts[0] || rec.Fields["archivedCount"] != counts[1] {
			t.Errorf("%s: %v/%v, want %v", kind, rec.Fields["recordCount"], rec.Fields["archivedCount"], counts)
		}
	}
	if got := nounRecordOf(t, a, "noun").Fields["recordCount"]; got != len(a.Store.Registry().List()) {
		t.Errorf("noun counts itself %v, want %d", got, len(a.Store.Registry().List()))
	}
	if frame := d.Frame(); !strings.Contains(frame, "Record") || !strings.Contains(frame, "Archiv") {
		t.Errorf("page misses the count columns:\n%s", frame)
	}
}

// A served noun's archived records count whatever the archived toggle says.
func TestExplorerServedArchivedCount(t *testing.T) {
	a, _ := nounsPageFixture(t, nil)
	a.Store.Registry().Register(data.Schema{Kind: "fake.arch", Title: "Arch", Plural: "Arches", SummaryField: "title", RecordSource: "arch",
		Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}}})
	a.RegisterRecordSource("arch", RecordSourceFuncs{
		List: func(_ context.Context, kind string) ([]data.Record, error) {
			return []data.Record{
				{Kind: kind, ID: "a", Fields: map[string]any{"title": "live"}},
				{Kind: kind, ID: "b", Fields: map[string]any{"title": "gone"}, ArchiveStatus: data.ArchiveArchived},
			}, nil
		},
		Rev: func(string) int64 { return 1 },
	})
	a.nounTally("fake.arch")
	settleNouns(a)
	for _, toggle := range []bool{false, true} {
		a.nav.showArchived = toggle
		if active, archived, _ := a.nounTally("fake.arch"); active != 1 || archived != 1 {
			t.Errorf("archived toggle %v: %d active, %d archived, want 1 and 1", toggle, active, archived)
		}
	}
}

// enter on a noun row opens that noun's index; opening a record there reaches
// its Show page. Stored, served and extension nouns alike.
func TestExplorerEnterOpensRecords(t *testing.T) {
	for _, tc := range []struct{ filter, space, record string }{
		{"widgets", "index:user.widget", "Gear"},
		{"things", "index:fake.thing", "Alpha thing"},
		{"gadgets", "index:ext.gadget", "Sprocket"},
	} {
		a, d := nounsPageFixture(t, nil)
		d.Keys("g", "n")
		settleNouns(a)
		d.Keys("/")
		d.Type(tc.filter)
		d.Keys("enter", "enter")
		settleNouns(a)
		if a.Space() != tc.space {
			t.Fatalf("%s: enter opened %q, status %q, modal %q", tc.filter, a.Space(), a.Status(), a.Modal())
		}
		settleNouns(a)
		if frame := d.Frame(); !strings.Contains(frame, tc.record) {
			t.Fatalf("%s: records not listed:\n%s", tc.filter, frame)
		}
		d.Keys("j")
		sendRouteOpen(d, map[string]any{}) // what @ sends on the focused record
		settleNouns(a)
		if !strings.HasPrefix(a.Space(), "showtab.") {
			t.Errorf("%s: @ on a record opened %q, status %q, modal %q", tc.filter, a.Space(), a.Status(), a.Modal())
		}
	}
}

// @ on a noun row opens its records, and the definition stays on the
// route-pick key (g @ lists Show page beside Records).
func TestExplorerNounRoutes(t *testing.T) {
	a, d := nounsPageFixture(t, nil)
	d.Keys("g", "n") // the nouns are read from their registry source once the page lists them
	settleNouns(a)
	settleNouns(a)
	ref := core.Ref{Kind: "noun", ID: "user.widget"}
	sendRouteOpen(d, map[string]any{"ref": data.RefText(ref)})
	if a.Space() != "index:user.widget" {
		t.Fatalf("default route of a noun opens %q, status %q", a.Space(), a.Status())
	}
	sendRouteOpen(d, map[string]any{"ref": data.RefText(ref), "route": "show"})
	if !strings.Contains(a.Status(), "Show page") {
		t.Fatalf("show route: status %q", a.Status())
	}
	sendRouteOpen(d, map[string]any{"ref": data.RefText(ref), "route": "archivedRecords"})
	if a.Space() != "archived:user.widget" {
		t.Fatalf("archivedRecords opens %q", a.Space())
	}
	sendRouteOpen(d, map[string]any{"route": "nouns"})
	if a.Space() != "index:noun" {
		t.Fatalf("app.nouns opens %q", a.Space())
	}
	sendRouteOpen(d, map[string]any{"route": "explorer"})
	if a.Space() != "explorer" {
		t.Fatalf("app.explorer opens %q", a.Space())
	}
}

// A link to a noun record (mtm://noun/KIND, the one default-route caller that
// can name a noun) opens that noun's records, and routes.default.noun: show
// puts the definition back.
func TestExplorerNounLinkDefaultRoute(t *testing.T) {
	for setting, want := range map[string]string{"": "index:task", "show": ""} {
		a, d := newRouteApp(t, map[string]any{setRoutesDefaultPrefix + "noun": setting, SetExplorerGnOpens: "page"})
		d.Keys("g", "n")
		settleNouns(a)
		settleNouns(a)
		sendRouteOpen(d, map[string]any{"ref": "mtm://noun/task"})
		if got := a.Space(); (want != "" && got != want) || (want == "" && got == "index:task") {
			t.Errorf("routes.default.noun=%q: opened %q", setting, got)
		}
	}
}

// explorer.gnOpens picks what g n opens: one test per value.
func TestExplorerGnOpensSetting(t *testing.T) {
	a, d := nounsPageFixture(t, map[string]any{"explorer.gnOpens": "regions"})
	d.Keys("g", "n")
	if a.Space() != "explorer" || a.Modal() != "" {
		t.Errorf("regions: on %q modal %q", a.Space(), a.Modal())
	}
	a, d = nounsPageFixture(t, map[string]any{"explorer.gnOpens": "page"})
	d.Keys("g", "n")
	if a.Space() != "index:noun" || a.Modal() != "" {
		t.Errorf("page: on %q modal %q", a.Space(), a.Modal())
	}
	a, d = nounsPageFixture(t, map[string]any{"explorer.gnOpens": "picker"})
	d.Keys("g", "n")
	if a.Modal() != "nouns" {
		t.Errorf("picker: modal %q on %q", a.Modal(), a.Space())
	}
}

// explorer.countArchived off leaves the archived column empty.
func TestExplorerCountArchivedSetting(t *testing.T) {
	a, _ := nounsPageFixture(t, map[string]any{SetExplorerCountArchived: false})
	if _, has := nounRecordOf(t, a, "user.widget").Fields["archivedCount"]; has {
		t.Errorf("archivedCount present with explorer.countArchived off")
	}
	if got := nounRecordOf(t, a, "user.widget").Fields["recordCount"]; got != 2 {
		t.Errorf("recordCount = %v, want 2", got)
	}
}
