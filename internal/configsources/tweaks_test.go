package configsources

import (
	"os"
	"testing"
)

// The tweaks collection serves tweaks.json's entries: dirty while rules
// differ from savedRules, the file's default as active, and publish and
// discard are plain field writes (savedRules = rules, rules = savedRules).
func TestTweakCollectionLifecycle(t *testing.T) {
	dir := t.TempDir()
	c := collection(t, dir, TweakSourceName)
	rule := map[string]any{"id": "work.table", "set": map[string]any{"props.scrollOff": float64(0)}}
	if err := c.Write(TweakSourceName, "mine", map[string]any{TweakRules: []any{rule}, TweakActive: true, TweakLoaded: true, TweakLoadedAt: "2026-12-05T09:00:00Z"}, nil); err != nil {
		t.Fatal(err)
	}
	served := tweakFields(t, c, "mine")
	if served[TweakDirty] != true || served[TweakActive] != true || served[TweakLoaded] != true {
		t.Fatalf("after a rule write: %v, want dirty, active and loaded", served)
	}
	if readFileJSON(t, c.Path)[FieldDefault] != "mine" {
		t.Fatalf("file default = %v, want mine", readFileJSON(t, c.Path)[FieldDefault])
	}
	// publish
	if err := c.Write(TweakSourceName, "mine", map[string]any{TweakSavedRules: served[TweakRules]}, nil); err != nil {
		t.Fatal(err)
	}
	if served = tweakFields(t, c, "mine"); served[TweakDirty] != false {
		t.Fatalf("after publish: dirty = %v", served[TweakDirty])
	}
	// edit, then discard
	if err := c.Write(TweakSourceName, "mine", map[string]any{TweakRules: []any{}}, nil); err != nil {
		t.Fatal(err)
	}
	if served = tweakFields(t, c, "mine"); served[TweakDirty] != true {
		t.Fatalf("after an edit: dirty = %v", served[TweakDirty])
	}
	if err := c.Write(TweakSourceName, "mine", map[string]any{TweakRules: served[TweakSavedRules]}, nil); err != nil {
		t.Fatal(err)
	}
	if served = tweakFields(t, c, "mine"); served[TweakDirty] != false || len(served[TweakRules].([]any)) != 1 {
		t.Fatalf("after discard: %v", served)
	}
	if err := c.Write(TweakSourceName, "mine", map[string]any{TweakDirty: false}, nil); err == nil {
		t.Fatal("writing the derived dirty field succeeded")
	}
}

// No file is no tweaks.
func TestTweakCollectionEmpty(t *testing.T) {
	c := collection(t, t.TempDir(), TweakSourceName)
	if _, err := os.Stat(c.Path); !os.IsNotExist(err) {
		t.Fatalf("tweaks.json exists before any write: %v", err)
	}
	recs, err := c.Records(TweakSourceName)
	if err != nil || len(recs) != 0 {
		t.Fatalf("records = %v, %v; want none", recs, err)
	}
}

func tweakFields(t *testing.T, c Collection, id string) map[string]any {
	t.Helper()
	served, _, ok, err := c.Current(TweakSourceName, id)
	if err != nil || !ok {
		t.Fatalf("tweak %s: ok %v, err %v", id, ok, err)
	}
	return served
}
