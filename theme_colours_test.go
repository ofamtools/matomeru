package matomeru_deps_test

import (
	"os"
	"testing"

	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/ui/themecheck"
)

// TestNoColourLiterals fails on a colour Matomeru draws without the theme:
// a hex or ANSI colour, a raw SGR escape or a Lip Gloss colour outside the
// roles table of theme data, or a tone name neither ochazuke's token set
// (ui/tokens.json) nor Matomeru's own tones (internal/config/theme_tokens.json)
// define. theme_colours_allow.json lists the justified exceptions, each with
// its reason; an entry that allows nothing fails too.
func TestNoColourLiterals(t *testing.T) {
	set := themecheck.DefaultTokenSet(themecheck.AppTones(mtmconfig.DefaultThemeTokens)...)
	hits, err := themecheck.Scan(".", set)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile("theme_colours_allow.json")
	if err != nil {
		t.Fatal(err)
	}
	allow, err := themecheck.LoadAllow(doc)
	if err != nil {
		t.Fatalf("theme_colours_allow.json: %v", err)
	}
	kept, unused := themecheck.Filter(hits, allow)
	for _, h := range kept {
		t.Errorf("%s:%d: %s %s: %s", h.File, h.Line, h.Category, h.Name, h.Text)
	}
	for _, a := range unused {
		t.Errorf("theme_colours_allow.json: %s (%s) allows nothing; drop it", a.Path, a.Category)
	}
}

// TestBuiltinThemesDefineEveryToken: every theme Matomeru offers (each
// ochazuke preset with Matomeru's tones laid over it) defines every colour
// and tone of the token set and nothing unknown, and every tone names the
// theme's colours.
func TestBuiltinThemesDefineEveryToken(t *testing.T) {
	appTones := themecheck.AppTones(mtmconfig.DefaultThemeTokens)
	themes := mtmconfig.BuiltinThemes()
	if len(themes) != len(ui.ThemePresets()) {
		t.Fatalf("built-in themes = %d, presets = %d", len(themes), len(ui.ThemePresets()))
	}
	for name, th := range themes {
		for _, issue := range th.CheckTokens(appTones...) {
			t.Errorf("%s: %s %s %s", name, issue.Kind, issue.Name, issue.Note)
		}
		for _, tone := range appTones {
			if _, ok := th.Tones[tone]; !ok {
				t.Errorf("%s: app tone %s missing", name, tone)
			}
		}
	}
}
