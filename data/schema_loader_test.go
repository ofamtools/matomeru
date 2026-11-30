package data

import (
	"strings"
	"testing"
	"testing/fstest"
)

// Every embedded noun file decodes, validates and is registered.
func TestEmbeddedNounFilesLoad(t *testing.T) {
	schemas, err := EmbeddedSchemas()
	if err != nil {
		t.Fatal(err)
	}
	reg := DefaultSchemas()
	for _, s := range schemas {
		if _, ok := reg.Get(s.Kind); !ok {
			t.Errorf("noun file %q is not registered", s.Kind)
		}
	}
	if len(reg.List()) != len(schemas) {
		t.Fatalf("registry has %d nouns, files %d", len(reg.List()), len(schemas))
	}
}

// A noun file goes through the same checks as a schemas.json noun: unknown
// keys, a kind that differs from the file name, and bad fields are refused.
func TestLoadSchemaFilesRefusesBadNouns(t *testing.T) {
	for name, tc := range map[string]struct{ file, raw, want string }{
		"unknown key":   {"nouns/a.json", `{"kind":"a","bogus":1}`, "bogus"},
		"kind mismatch": {"nouns/a.json", `{"kind":"b"}`, "does not match"},
		"bad type":      {"nouns/a.json", `{"kind":"a","fields":[{"name":"x","type":"nope"}]}`, "unknown type"},
		"bad default":   {"nouns/a.json", `{"kind":"a","statusColumns":[{"name":"s","default":"z","values":[{"name":"y"}]}]}`, "unknown default"},
	} {
		_, err := LoadSchemaFiles(fstest.MapFS{tc.file: {Data: []byte(tc.raw)}}, "nouns")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

// Normalizing fills defaults: an enum field becomes a string with choices,
// an int default decodes to an int, the icon reaches every form, and a
// status column gets its field.
func TestNormalizeSchemaFillsDefaults(t *testing.T) {
	raw := `{"kind":"r","icon":"◆","summaryField":"t","fields":[{"name":"t","type":"enum","enum":["a"]},{"name":"n","type":"int","default":3}],"statusColumns":[{"name":"s","default":"x","values":[{"name":"x"}]}]}`
	s, err := LoadSchemaFiles(fstest.MapFS{"nouns/r.json": {Data: []byte(raw)}}, "nouns")
	if err != nil {
		t.Fatal(err)
	}
	got := s[0]
	if got.Title != "r" || got.Plural != "r" || got.DefaultColumns[0] != "t" {
		t.Fatalf("names = %+v", got)
	}
	if f, _ := got.Field("t"); f.Type != "string" {
		t.Fatalf("enum field = %+v", f)
	}
	if f, _ := got.Field("n"); f.Default != 3 {
		t.Fatalf("int default = %#v", f.Default)
	}
	if f, ok := got.Field("s"); !ok || f.Default != "x" {
		t.Fatalf("status field = %+v", f)
	}
	if got.Presentations[FormChip].Icon != "◆" {
		t.Fatalf("icon = %+v", got.Presentations)
	}
}
