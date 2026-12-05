package main

import (
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/internal/config"
)

// mtm noun create defines a noun as schema.noun.add does: the kind comes
// from --field kind=... or, when none is given, from the title; the noun's
// own commands work at once; a kind that exists writes nothing and names
// the noun that has it.
func TestNounCreateDefinesNoun(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MTM_CONFIG_DIR", dir)
	c := cli{t: t, db: filepath.Join(t.TempDir(), "mtm.db")}

	out := c.ok("noun", "create", "--title", "Field Kit", "--field", "plural=Field kits")
	t.Logf("mtm noun create --title \"Field Kit\" --field plural=\"Field kits\":\n%s", out)
	if !strings.Contains(out, "noun:field-kit") {
		t.Fatalf("noun create: %s", out)
	}
	out = c.ok("schema.noun.add", "--kind", "recipe", "--plural", "Recipes", "--fields", `[{"name":"servings","type":"int"}]`)
	t.Logf("mtm schema.noun.add --kind recipe ...:\n%s", out)

	cfg, err := config.LoadSchemas(dir)
	if err != nil || len(cfg.Nouns) != 2 || cfg.Nouns[0].Kind != "field-kit" || cfg.Nouns[0].Plural != "Field kits" {
		t.Fatalf("schemas.json = %+v (%v)", cfg.Nouns, err)
	}
	gear := decode[record](t, c.json("field-kit", "create", "--title", "Gear"))
	if gear.Kind != "field-kit" || gear.Fields["title"] != "Gear" {
		t.Fatalf("field-kit create = %+v", gear)
	}
	out = c.ok("field-kit", "list")
	t.Logf("mtm field-kit list:\n%s", out)
	if !strings.Contains(out, "Gear") {
		t.Fatalf("field-kit list: %s", out)
	}
	pie := decode[record](t, c.json("recipe", "create", "--title", "Pie", "--field", "servings=6"))
	if pie.Fields["servings"] != float64(6) {
		t.Fatalf("recipe create = %+v", pie)
	}
	out = c.ok("noun", "get", "recipe")
	t.Logf("mtm noun get recipe:\n%s", out)

	errs := c.fails("noun", "create", "--field", "kind=Task")
	t.Logf("mtm noun create --field kind=Task:\n%s", errs)
	if !strings.Contains(errs, "noun:task") || !strings.Contains(errs, "already exists") {
		t.Fatalf("a taken kind: %s", errs)
	}
	if cfg, _ := config.LoadSchemas(dir); len(cfg.Override) != 0 || len(cfg.Nouns) != 2 {
		t.Fatalf("a taken kind wrote schemas.json: %+v", cfg)
	}
}
