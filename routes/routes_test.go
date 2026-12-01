package routes

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

func routeSchema(t *testing.T) data.Schema {
	t.Helper()
	s, ok := data.DefaultSchemas().Get("route")
	if !ok {
		t.Fatal("route noun is not registered")
	}
	return s
}

// Every embedded route is a valid route record: its fields are the route
// noun's fields, stamped builtin with the file that declares it.
func TestEmbeddedRoutesAreRouteRecords(t *testing.T) {
	builtin, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if len(builtin) == 0 {
		t.Fatal("no embedded routes")
	}
	schema := routeSchema(t)
	declared := map[string]bool{}
	for _, f := range schema.Fields {
		declared[f.Name] = true
	}
	for _, r := range builtin {
		if r.Source != SourceBuiltin || !strings.HasPrefix(r.DefinedIn, "defaults/routes/") {
			t.Errorf("%s: source %q definedIn %q", r.Path, r.Source, r.DefinedIn)
		}
		for name := range r.Fields() {
			if !declared[name] {
				t.Errorf("%s: field %q is not on the route noun", r.Path, name)
			}
		}
		if _, err := Guard(r.When, RecordFacts(schema, Subject{Rec: data.Record{Kind: "x", ID: "1"}})); err != nil {
			t.Errorf("%s: when %q: %v", r.Path, r.When, err)
		}
	}
	for _, want := range []string{"*.show", "*.index", "*.archived", "pane.screen", "pane.live", "page.site",
		"task.portal", "ui.page.portal", "context.portal", "context.pinned", "context.prs", "pane.portal", "lane.portal",
		"queue.portal", "document.portal", "note.portal", "question.portal", "command.portal", "question.page", "lane.claimed-pane"} {
		if !slices.ContainsFunc(builtin, func(r Route) bool { return r.Path == want }) {
			t.Errorf("missing built-in route %s", want)
		}
	}
}

// The user's routes.json goes through the same loader: it adds routes and
// replaces a built-in one by subject kind and name.
func TestLoadLaysUserRoutesOverBuiltins(t *testing.T) {
	dir := t.TempDir()
	user := `[
	  {"subjectKind": "*", "name": "show", "label": "My Show", "pageTemplate": "show:{{ref}}", "when": "true", "priority": 1},
	  {"subjectKind": "lane", "name": "home", "pageTemplate": "project:{{project.id}}", "pageParams": {"section": "lanes"}}
	]`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(user), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	show, _ := Lookup(set.For("lane"), "show")
	if show.Label != "My Show" || show.Source != SourceUser || show.DefinedIn != filepath.Join(dir, FileName) {
		t.Errorf("show = %+v", show)
	}
	home, ok := Lookup(set.For("lane"), "lane.home")
	if !ok || home.PageParams["section"] != "lanes" {
		t.Errorf("lane.home = %+v, %v", home, ok)
	}
	if _, ok := Lookup(set.For("note"), "home"); ok {
		t.Error("a lane route listed for note")
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`[{"subjectKind":"x","name":"y","bogus":1}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if set, err := Load(dir); err == nil || len(set.All()) == 0 {
		t.Errorf("bad user file: err %v, %d routes (built-ins must still load)", err, len(set.All()))
	}
}

func TestRecordFactsAreSchemaDerived(t *testing.T) {
	schema := data.Schema{Kind: "lane", Fields: []data.FieldSpec{{Name: "title"}, {Name: "summary"}, {Name: "laneStatus", Type: "enum", Enum: []string{"running", "done"}}}}
	rec := data.Record{Kind: "lane", ID: "L", ArchiveStatus: data.ArchiveArchived, StarStatus: data.StarStarred,
		Fields: map[string]any{"title": "x", "laneStatus": "running", "extra": "y"}}
	facts := RecordFacts(schema, Subject{Rec: rec, ProjectID: "P", Settings: map[string]any{"routes.jumpStatusLine": true}})
	has := facts["has"].(map[string]any)
	for name, want := range map[string]bool{"title": true, "summary": false, "extra": true} {
		if has[name] != want {
			t.Errorf("has.%s = %v, want %v", name, has[name], want)
		}
	}
	if facts["archived"] != true || facts["starred"] != true || facts["hasProject"] != true || facts["kind"] != "lane" {
		t.Errorf("facts = %v", facts)
	}
	for _, when := range []string{"facts.archived && facts.has.title && !facts.has.summary", "settings.routes.jumpStatusLine", "facts.kind == \"lane\""} {
		if ok, err := Guard(when, facts); !ok || err != nil {
			t.Errorf("guard %q = %v, %v", when, ok, err)
		}
	}
}

func testRoutes() []Route {
	return NewSet([]Route{
		{Path: "*.show", SubjectKind: "*", Name: "show", PageTemplate: "show:{{ref}}", When: "true", Priority: 100, IsDefault: true},
		{Path: "*.archived", SubjectKind: "*", Name: "archived", PageTemplate: "archived:{{kind}}", When: "facts.archived", Priority: 210},
		{Path: "lane.portal", SubjectKind: "lane", Name: "portal", PageTemplate: "project:{{project.id}}", When: "!facts.archived && facts.hasProject", Priority: 10, IsDefault: true},
		{Path: "lane.board", SubjectKind: "lane", Name: "board", PageTemplate: "board", When: "!facts.archived", Fallback: []string{"portal"}, Priority: 20},
	}).For("lane")
}

func TestResolveFollowsDefaultGuardAndFallback(t *testing.T) {
	routes := testRoutes()
	lane := data.Record{Kind: "lane", ID: "L"}
	archived := data.Record{Kind: "lane", ID: "L", ArchiveStatus: data.ArchiveArchived}
	facts := func(rec data.Record, pid string) map[string]any {
		return RecordFacts(data.Schema{}, Subject{Rec: rec, ProjectID: pid})
	}
	cases := []struct {
		name, want, override string
		rec                  data.Record
		pid                  string
		archivedFallback     bool
		wantRoute            string
	}{
		{"isDefault wins over show", "", "", lane, "P", true, "portal"},
		{"setting overrides isDefault", "", "archived", archived, "P", true, "archived"},
		{"guard fails: archived fallback", "", "", archived, "P", true, "archived"},
		{"archived fallback off: show", "", "", archived, "P", false, "show"},
		{"no project: show", "", "", lane, "", true, "show"},
		{"asked route's own fallback", "board", "", lane, "P", true, "board"},
		{"asked route fails, its fallback then show", "board", "", archived, "P", true, "show"},
		{"unknown route ends at show", "nope", "", lane, "P", true, "show"},
	}
	for _, tc := range cases {
		res := Resolve(routes, facts(tc.rec, tc.pid), tc.want, tc.override, tc.archivedFallback)
		if !res.OK || res.Route.Name != tc.wantRoute {
			t.Errorf("%s: got %q (trail %+v), want %q", tc.name, res.Route.Name, res.Trail, tc.wantRoute)
		}
	}
	res := Resolve(routes, facts(archived, "P"), "", "", true)
	if got := strings.Join(res.Skipped(), "; "); got != "portal (needs !facts.archived && facts.hasProject)" {
		t.Errorf("skipped = %q", got)
	}
}

// ActDefaultName picks the kind's own actDefault route, else none.
func TestActDefaultName(t *testing.T) {
	rs := []Route{{SubjectKind: "lane", Name: "portal", IsDefault: true}, {SubjectKind: "lane", Name: "claimed", ActDefault: true}}
	if got := ActDefaultName(rs); got != "claimed" {
		t.Errorf("ActDefaultName = %q, want claimed", got)
	}
	if got := ActDefaultName(testRoutes()); got != "" {
		t.Errorf("ActDefaultName(no actDefault) = %q, want none", got)
	}
}

// Resolve never refuses: when no guard holds it still returns a route.
func TestResolveNeverRefuses(t *testing.T) {
	routes := NewSet([]Route{{Path: "*.show", SubjectKind: "*", Name: "show", When: "false"}}).For("x")
	res := Resolve(routes, RecordFacts(data.Schema{}, Subject{}), "", "", true)
	if !res.OK || !res.Forced || res.Route.Name != "show" {
		t.Errorf("res = %+v", res)
	}
}

func TestExpand(t *testing.T) {
	rec := data.Record{Kind: "question", ID: "Q", Fields: map[string]any{
		"page":   map[string]any{"kind": "ui.page", "id": "PG"},
		"cardId": "card-1",
	}}
	subj := Subject{Rec: rec, ProjectID: "P", Settings: map[string]any{"projects.section": "lanes"}}
	for tpl, want := range map[string]string{
		"show:{{ref}}":                  "show:question:Q",
		"index:{{kind}}/{{id}}":         "index:question/Q",
		"page:{{field.page.id}}":        "page:PG",
		"{{field.page}}":                "ui.page:PG",
		"{{ field.cardId }}":            "card-1",
		"project:{{project.id}}":        "project:P",
		"{{settings.projects.section}}": "lanes",
		"x{{nope}}y":                    "xy",
	} {
		if got := Expand(tpl, subj); got != want {
			t.Errorf("Expand(%q) = %q, want %q", tpl, got, want)
		}
	}
	if got := ExpandParams(map[string]string{"section": "{{kind}}s"}, Subject{Rec: rec}); got["section"] != "questions" {
		t.Errorf("params = %v", got)
	}
}

// rel.<relKind> is a fact (how many active records the subject relates to by
// that relation kind) and a template (the first one), for any relation kind.
func TestRelatedFactsAndTemplates(t *testing.T) {
	pane := core.Ref{Kind: "pane", ID: "P1"}
	subj := Subject{Rec: data.Record{Kind: "lane", ID: "L"}, Related: map[string][]core.Ref{"claim": {pane, {Kind: "pane", ID: "P2"}}}}
	facts := RecordFacts(data.Schema{}, subj)
	for when, want := range map[string]bool{"facts.rel.claim > 0": true, "facts.rel.claim == 2": true, "facts.rel.track > 0": false} {
		if ok, err := Guard(when, facts); ok != want || err != nil {
			t.Errorf("guard %q = %v, %v; want %v", when, ok, err, want)
		}
	}
	for tpl, want := range map[string]string{"{{rel.claim}}": "pane:P1", "{{rel.claim.id}}": "P1", "{{rel.track}}": ""} {
		if got := Expand(tpl, subj); got != want {
			t.Errorf("Expand(%q) = %q, want %q", tpl, got, want)
		}
	}
}
