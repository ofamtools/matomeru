package app

import (
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

// nounNamedTextParams are params whose name collides with a noun but whose
// value is free text, not a record. Rows here only shrink.
var nounNamedTextParams = map[string]string{
	"code.open.note":        "a free-text note on the source highlight, not a note record",
	"web.open.page":         "a page route or slug (built-in pages included), not a ui.page record",
	"schema.prop.add.noun":  "a noun kind typed into schemas.json, which may not be registered yet",
	"record.tag.tag":        "tag names, several separated by commas, created when new: not one tag record",
	"record.untag.tag":      "tag names, several separated by commas: not one tag record",
	"record.tag.toggle.tag": "tag names, several separated by commas, created when new: not one tag record",
	"route.open.route":      "a route name or path (index, show, app.settings), not a route record; a tracked shrink target: the row goes once route gets a recordSource (c5bf1c5e) and the param becomes a ref",
}

// TestNounParamsAreRefs: a command param named after a registered noun kind,
// or after a schema's ref field (project, parent, ...), is a ParamRef of that
// kind, so the palette, forms and missing-args offer its picker.
func TestNounParamsAreRefs(t *testing.T) {
	a := newSchemaTestApp(t, t.TempDir())
	want := map[string][]string{}
	for _, sc := range a.Store.Registry().List() {
		want[sc.Kind] = []string{sc.Kind}
	}
	for _, sc := range a.Store.Registry().List() {
		for _, f := range sc.Fields {
			if f.Type == core.ParamRef && want[f.Name] == nil && len(f.RefKinds) > 0 {
				want[f.Name] = f.RefKinds
			}
		}
	}
	for _, sp := range CommandSpecs() {
		for _, p := range sp.Params {
			kinds := want[p.Name]
			// A param with a closed set of words (fold's action, scope.set's
			// mode) names an option, not a record.
			if kinds == nil || len(p.Enum) > 0 || nounNamedTextParams[sp.ID+"."+p.Name] != "" {
				continue
			}
			if p.Type != core.ParamRef {
				t.Errorf("%s: param %q is %s, want ref of %v", sp.ID, p.Name, p.Type, kinds)
				continue
			}
			if len(p.RefKinds) > 0 && !slices.ContainsFunc(p.RefKinds, func(k string) bool { return slices.Contains(kinds, k) }) {
				t.Errorf("%s: param %q refKinds %v, want one of %v", sp.ID, p.Name, p.RefKinds, kinds)
			}
		}
	}
}

// TestRefArgReadsEveryForm: noun args read the same from a picker's Ref, an
// MCP {kind,id} map, CLI "kind:id" text and a bare ID or name.
func TestRefArgReadsEveryForm(t *testing.T) {
	for _, raw := range []any{
		core.Ref{Kind: "pane", ID: "p1"},
		map[string]any{"kind": "pane", "id": "p1"},
		"pane:p1",
		" p1 ",
	} {
		if got := refArgID(core.Command{Args: map[string]any{"pane": raw}}, "pane", "pane"); got != "p1" {
			t.Errorf("refArgID(%#v) = %q, want p1", raw, got)
		}
	}
	if got := refArgID(core.Command{Args: map[string]any{"pane": "claude: build"}}, "pane", "pane"); got != "claude: build" {
		t.Errorf("a title with a colon is text, got %q", got)
	}
}
