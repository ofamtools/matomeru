package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/harness"
	"ofam.dev/ochazuke/core"
)

// A noun naming an in-process record source lists, counts, shows and stars
// its records through the source, and lists again when the revision moves.
func TestRecordSourceNoun(t *testing.T) {
	a, d := demo(t)
	a.Store.Registry().Register(data.Schema{Kind: "fake.thing", Title: "Thing", Plural: "Things", SummaryField: "title",
		RecordSource: "fake", Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}}})
	titles := []string{"Alpha thing", "Beta thing"}
	rev := int64(1)
	a.RegisterRecordSource("fake", RecordSourceFuncs{
		List: func(_ context.Context, kind string) ([]data.Record, error) {
			var out []data.Record
			for i, title := range titles {
				out = append(out, data.Record{Kind: kind, ID: string(rune('a' + i)), Fields: map[string]any{"title": title}})
			}
			return out, nil
		},
		Rev: func(string) int64 { return rev },
	})

	a.schemaCount("fake.thing")
	a.WaitBackground()
	a.Shell.Update(wakeMsg())
	if got := a.schemaCount("fake.thing"); got != 2 {
		t.Fatalf("g n count = %d, want 2 (from the source, not the store)", got)
	}
	d.Keys("g", "n", "/")
	d.Type("things")
	d.Keys("enter")
	a.WaitBackground()
	a.Shell.Update(wakeMsg())
	if frame := d.Frame(); !strings.Contains(frame, "Alpha thing") || !strings.Contains(frame, "Beta thing") {
		t.Fatalf("sourced records not listed:\n%s", frame)
	}
	d.Keys("m")
	if shadow, err := a.Store.Get(core.Ref{Kind: "fake.thing", ID: "a"}); err != nil || !shadow.IsStarred() {
		t.Fatalf("star keeps a shadow in the store: rec=%+v err=%v", shadow, err)
	}

	titles = append(titles, "Gamma thing")
	rev++
	a.externalRecords("fake.thing")
	a.WaitBackground()
	a.Shell.Update(wakeMsg())
	if frame := d.Frame(); !strings.Contains(frame, "Gamma thing") {
		t.Fatalf("a new revision is listed again:\n%s", frame)
	}
}

// The harness noun lists every harness defaults.json and harnesses.json
// define (disabled ones too) and mounts its verbs from the bundled catalog.
func TestHarnessNounSource(t *testing.T) {
	a, _ := demo(t)
	dir := t.TempDir()
	a.opts.ConfigDir = dir
	if err := os.WriteFile(filepath.Join(dir, harnessesFileName), []byte(`{"default":"codex","harnesses":{"pi":{"disabled":true},"mine":{"command":["mine"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	recs, err := a.harnessRecords("harness")
	if err != nil {
		t.Fatal(err)
	}
	if want := len(harness.DefaultConfigs()) + 1; len(recs) != want {
		t.Fatalf("got %d harness records, want %d", len(recs), want)
	}
	byID := map[string]data.Record{}
	for _, r := range recs {
		byID[r.ID] = r
	}
	if !byID["pi"].Bool("disabled") || !byID["codex"].Bool("default") || byID["mine"].Text("origin") != harness.OriginUser {
		t.Fatalf("disabled/default/origin wrong: pi=%v codex=%v mine=%v", byID["pi"].Fields, byID["codex"].Fields, byID["mine"].Fields)
	}
	for _, id := range []string{"harness.edit", "harness.set_default", "harness.duplicate", "harness.disable", "harness.enable", "harness.test_launch", "harness.launch", "pane.launch"} {
		if !slices.ContainsFunc(a.bind.specs, func(s core.CommandSpec) bool { return s.ID == id }) {
			t.Errorf("verb %s not registered", id)
		}
	}
}
