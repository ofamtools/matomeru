package app

import (
	"encoding/json"
	"maps"
	"os"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

// Themes are a served noun: an edit of a built-in theme's tone through the
// store writes only that tone to themes.json and undo takes it back out;
// making a theme active writes ui.theme, and the theme drawn is that theme
// over its base, with its entry laid over the global overlay.
func TestThemeEditsWriteTheFile(t *testing.T) {
	a, dir := definitionApp(t)
	const kind = "theme"
	name, src := a.recordSourceFor(kind)
	if name != kind {
		t.Fatalf("theme is served by %q", name)
	}
	recs, err := src.Records(t.Context(), kind)
	if err != nil || len(recs) == 0 {
		t.Fatalf("records = %d, %v", len(recs), err)
	}
	ref := core.Ref{Kind: kind, ID: agentcfg.DefaultThemeName}
	var tones map[string]any
	for _, rec := range recs {
		if rec.ID == ref.ID {
			tones = maps.Clone(rec.Fields["tones"].(map[string]any))
			if _, err := ext.Shadow(a.Store, rec, User); err != nil { // the shadow a write would make
				t.Fatal(err)
			}
		}
	}
	tones["badge.on"] = map[string]any{"fg": "#000000", "bg": "#00ff00"}
	if _, _, err := a.Store.Patch(data.PatchInput{Ref: ref, Fields: map[string]any{"tones": tones}}, User); err != nil {
		t.Fatal(err)
	}
	path := agentcfg.ThemesPath(dir)
	raw, _ := os.ReadFile(path)
	var entry map[string]map[string]any
	if err := json.Unmarshal(agentcfg.ThemeEntries(raw)[ref.ID], &entry); err != nil || len(entry) != 1 || len(entry["tones"]) != 1 || entry["tones"]["badge.on"] == nil {
		t.Fatalf("themes.json after edit = %s, want only tones.badge.on", raw)
	}
	if _, err := a.Store.UndoLast(User); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if len(agentcfg.ThemeEntries(raw)[ref.ID]) != 0 {
		t.Fatalf("themes.json after undo = %s", raw)
	}

	a.cfg.themeOverlay = []byte(`{"roles": {"accent": "#111111", "text": "#222222"},
	  "themes": {"mine": {"base": "ochazuke-light", "roles": {"accent": "#ff0000"}}}}`)
	a.cfg.userSettings[SetTheme] = "mine"
	a.reloadSettings()
	th := a.theme()
	if th.Name != "mine" || th.Dark || th.Roles["accent"] != "#ff0000" || th.Roles["text"] != "#222222" {
		t.Fatalf("theme = %s dark=%v accent %s text %s; want mine over ochazuke-light, its accent over the global one",
			th.Name, th.Dark, th.Roles["accent"], th.Roles["text"])
	}
}

// Text fields that name a record pick it by ID: the schemas name the kinds,
// and a pick on a string field stores the ID, not a reference.
func TestModelAndThemeTextFieldsPickRecords(t *testing.T) {
	reg := data.DefaultSchemas()
	for _, c := range []struct{ kind, field, ref string }{
		{"lane", "agentModel", "model"},
		{"agent.profile", "model", "model"},
		{"task", "projectTheme", "theme"},
	} {
		sc, _ := reg.Get(c.kind)
		f, ok := sc.Field(c.field)
		if !ok || len(f.RefKinds) != 1 || f.RefKinds[0] != c.ref {
			t.Errorf("%s.%s refKinds = %v, want [%s]", c.kind, c.field, f.RefKinds, c.ref)
		}
	}
	picked := []core.Ref{{Kind: "model", ID: "claude-opus-5-5"}}
	if v := refFieldValue(picked, data.FieldSpec{Type: core.ParamString}); v != "claude-opus-5-5" {
		t.Fatalf("string field stores %v, want the id", v)
	}
	if v, _ := refFieldValue(picked, data.FieldSpec{Type: core.ParamRef}).(core.Ref); v != picked[0] {
		t.Fatalf("ref field stores %v, want the ref", v)
	}
}
