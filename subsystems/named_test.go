package subsystems_test

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/actions"
	"ofam.dev/matomeru/subsystems/catalog"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/registry"
	"ofam.dev/matomeru/subsystems/rendering"
	"ofam.dev/matomeru/subsystems/ui"
	"ofam.dev/matomeru/subsystems/values"
)

func openNamedStore(t *testing.T, name string) *data.Store {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), name+".db"))
	if err != nil {
		t.Fatalf("data.Open %s: %v", name, err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

// registerDefaults registers the DefaultKey instance of the three subsystems
// that need wiring, and removes every default when the test ends.
func registerDefaults(t *testing.T) {
	t.Helper()
	rec := records.Register(records.DefaultKey, openNamedStore(t, "default"))
	ui.Register(ui.DefaultKey, ui.New(rec.Reader(), nil))
	actions.Register(actions.DefaultKey, actions.New(catalog.Reader(), nil, nil))
	t.Cleanup(func() {
		records.Remove(records.DefaultKey)
		ui.Remove(ui.DefaultKey)
		actions.Remove(actions.DefaultKey)
		catalog.Remove(catalog.DefaultKey)
		rendering.Remove(rendering.DefaultKey)
		registry.Remove(registry.DefaultKey)
	})
}

// TestPackageShorthandUsesDefaultInstance drives one input-to-frame turn
// through the package-level shorthand of all six subsystems.
func TestPackageShorthandUsesDefaultInstance(t *testing.T) {
	registerDefaults(t)

	made, err := records.Create("task", values.Map{"title": "Shorthand task"})
	if err != nil {
		t.Fatalf("records.Create: %v", err)
	}
	set, err := records.Query(values.QuerySpec{Kind: "task"})
	if err != nil || set.Len() != 1 {
		t.Fatalf("records.Query = %d records, err %v; want 1", set.Len(), err)
	}
	if got, err := records.Load(made.Ref()); err != nil || got.Title() != "Shorthand task" {
		t.Errorf("records.Load = %q, err %v", got.Title(), err)
	}
	if catalog.ForNoun("task").Kind() != "task" || len(catalog.Open().AllVerbs()) == 0 {
		t.Error("catalog shorthand read an empty default catalog")
	}

	page, err := ui.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatalf("ui.Open: %v", err)
	}
	screen, err := ui.Mount(page)
	if err != nil {
		t.Fatalf("ui.Mount: %v", err)
	}
	if _, err := actions.Evaluate(values.KeyEvent{Key: "j", Text: "j"}, screen); err != nil {
		t.Fatalf("actions.Evaluate: %v", err)
	}
	tree, err := ui.Project(screen)
	if err != nil {
		t.Fatalf("ui.Project: %v", err)
	}
	frame, err := rendering.Paint(tree, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}})
	if err != nil {
		t.Fatalf("rendering.Paint: %v", err)
	}
	if !strings.Contains(frame.String(), "Shorthand task") {
		t.Errorf("painted frame does not show the default store's task:\n%s", frame.String())
	}

	registry.Track(made)
	paged, err := registry.PageForKind("task", 10)
	if err != nil || paged.TotalItems() != 1 {
		t.Errorf("registry.PageForKind = %d items, err %v; want 1", paged.TotalItems(), err)
	}
	if !slices.Contains(records.Keys(), records.DefaultKey) {
		t.Errorf("records.Keys() = %v, want it to list %q", records.Keys(), records.DefaultKey)
	}
}

// TestNamedRecordsAreIsolated writes to "default" and "archive" at once and
// checks that each store holds only its own records.
func TestNamedRecordsAreIsolated(t *testing.T) {
	registerDefaults(t)
	records.Register("archive", openNamedStore(t, "archive"))
	t.Cleanup(func() { records.Remove("archive") })

	const perStore = 8
	var wg sync.WaitGroup
	for i := range perStore {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := records.Create("task", values.Map{"title": "live"}); err != nil {
				t.Errorf("default create %d: %v", i, err)
			}
		}()
		go func() {
			defer wg.Done()
			archive, _ := records.Get("archive")
			for range 2 {
				if _, err := archive.Create("task", values.Map{"title": "archived"}); err != nil {
					t.Errorf("archive create %d: %v", i, err)
				}
			}
		}()
	}
	wg.Wait()

	archive, ok := records.Get("archive")
	if !ok {
		t.Fatal(`records.Get("archive") found nothing`)
	}
	for name, want := range map[string]struct {
		query func(values.QuerySpec) (values.RecordSet, error)
		title string
		count int
	}{
		"default": {records.Query, "live", perStore},
		"archive": {archive.Query, "archived", 2 * perStore},
	} {
		set, err := want.query(values.QuerySpec{Kind: "task"})
		if err != nil {
			t.Fatalf("%s query: %v", name, err)
		}
		if set.Len() != want.count || set.Where("title", want.title).Len() != want.count {
			t.Errorf("%s holds %d tasks (%d titled %q), want %d of its own", name, set.Len(), set.Where("title", want.title).Len(), want.title, want.count)
		}
	}
	if got := records.Keys(); !slices.Equal(got, []string{"archive", "default"}) {
		t.Errorf("records.Keys() = %v, want [archive default]", got)
	}
}

// TestShorthandBeforeRegisterReturnsError checks that the three subsystems
// that need wiring answer an error, never a panic, with no default instance.
func TestShorthandBeforeRegisterReturnsError(t *testing.T) {
	records.Remove(records.DefaultKey)
	ui.Remove(ui.DefaultKey)
	actions.Remove(actions.DefaultKey)

	_, queryErr := records.Query(values.QuerySpec{Kind: "task"})
	_, projectErr := ui.Project(values.Screen{})
	_, evalErr := actions.Evaluate(values.KeyEvent{Key: "j"}, values.Screen{})
	for name, err := range map[string]error{"records": queryErr, "ui": projectErr, "actions": evalErr} {
		if err == nil || !strings.Contains(err.Error(), name+".Register") {
			t.Errorf("%s shorthand with no default: err = %v, want one naming %s.Register", name, err, name)
		}
	}
	if _, ok := records.Get("missing"); ok {
		t.Error(`records.Get("missing") found an instance`)
	}
	if _, ok := registry.Get(registry.DefaultKey); !ok {
		t.Error("registry default did not build itself on first access")
	}
	registry.Remove(registry.DefaultKey)
}
