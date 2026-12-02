package configsources

import (
	"os"
	"testing"

	"ofam.dev/matomeru/internal/config"
)

// Theme records are the built-in presets plus the named themes of
// themes.json (each over its base); a tone written as "tones.KEY" keeps only
// that key in the entry (a value equal to the built-in's removes it), and
// set-default writes settings.json's ui.theme without touching themes.json.
func TestThemeRecordsAndWriter(t *testing.T) {
	dir := t.TempDir()
	c := collection(t, dir, ThemeSourceName)
	if err := os.WriteFile(c.Path, []byte(`{
  // the overlay over every theme stays as it is
  "tones": {"x.global": {"fg": "accent"}},
  "themes": {"mine": {"base": "ochazuke-light", "roles": {"accent": "#ff0000"}}}
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	recs, err := c.Records(ThemeSourceName)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != len(config.BuiltinThemes())+1 {
		t.Fatalf("%d records, want the %d built-ins and mine", len(recs), len(config.BuiltinThemes()))
	}
	byID := map[string]map[string]any{}
	for _, r := range recs {
		byID[r.ID] = r.Fields
	}
	mine, dark := byID["mine"], byID[config.DefaultThemeName]
	if mine[FieldBuiltIn] != false || mine["dark"] != false || mine["roles"].(map[string]any)["accent"] != "#ff0000" {
		t.Fatalf("mine = %v, want a user theme over ochazuke-light with a red accent", mine)
	}
	if base, _ := mine["base"].(map[string]any); base["kind"] != ThemeSourceName || base["id"] != "ochazuke-light" {
		t.Fatalf("mine base = %v", mine["base"])
	}
	if dark["active"] != true || mine["active"] != false || dark[FieldBuiltIn] != true {
		t.Fatalf("active: dark %v mine %v, want the default theme active", dark["active"], mine["active"])
	}
	if _, ok := dark["tones"].(map[string]any)["budget.over.nav"]; !ok {
		t.Fatal("built-in themes lack Matomeru's tokens")
	}

	builtinBadge := dark["tones"].(map[string]any)["badge.on"]
	if err := c.Write(ThemeSourceName, config.DefaultThemeName, map[string]any{
		"tones.badge.on": map[string]any{"fg": "#000000", "bg": "#00ff00"},
		"tones.badge":    dark["tones"].(map[string]any)["badge"], // equal to the built-in: not kept
	}, nil); err != nil {
		t.Fatal(err)
	}
	file := readFileJSON(t, c.Path)
	entry := file["themes"].(map[string]any)[config.DefaultThemeName].(map[string]any)
	if tones := entry["tones"].(map[string]any); len(entry) != 1 || len(tones) != 1 || tones["badge.on"] == nil {
		t.Fatalf("entry = %v, want only tones.badge.on", entry)
	}
	if file["tones"] == nil {
		t.Fatal("the global overlay was dropped")
	}
	if err := c.Write(ThemeSourceName, config.DefaultThemeName, map[string]any{"tones.badge.on": builtinBadge}, nil); err != nil {
		t.Fatal(err)
	}
	if _, kept := readFileJSON(t, c.Path)["themes"].(map[string]any)[config.DefaultThemeName]; kept {
		t.Fatal("setting the built-in value back kept the entry")
	}

	before, _ := os.ReadFile(c.Path)
	if err := c.Write(ThemeSourceName, "mine", map[string]any{"active": true}, nil); err != nil {
		t.Fatal(err)
	}
	if got := config.SettingTheme(config.SettingsPath(dir)); got != "mine" {
		t.Fatalf("ui.theme = %q, want mine", got)
	}
	if after, _ := os.ReadFile(c.Path); string(after) != string(before) {
		t.Fatalf("set-default rewrote themes.json:\n%s", after)
	}
}
