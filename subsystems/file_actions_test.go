package subsystems

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/aitools"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/values"
)

func TestFilesKeyboardActions(t *testing.T) {
	root := t.TempDir()
	files := filesystem.New(root)
	root = files.Root()
	sub := filepath.Join(root, "sub")
	empty := filepath.Join(root, "empty")
	home := filepath.Join(t.TempDir(), "home")
	for _, dir := range []string{sub, empty, home} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	bin := filepath.Join(root, ".bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	mtm := filepath.Join(bin, "mtm")
	doc := filepath.Join(sub, "report.html")
	for _, path := range []string{mtm, doc, filepath.Join(sub, ".secret"), filepath.Join(home, "notes.txt")} {
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	registerFilesForTest(t, files)

	var launched [][]string
	runner := integrationHandler(func(argv []string) error {
		launched = append(launched, argv)
		return nil
	})
	p, screen := filesTestPrototype(t, aitools.New(aitools.Options{
		Home: root, BinDir: bin, GOOS: "darwin", Editor: "demo-editor", ExecRunner: runner,
	}))
	press := func(keys ...string) {
		t.Helper()
		for _, key := range keys {
			screen = filesTestKey(t, p, screen, key)
		}
	}
	assertRows := func(dir string, want ...string) {
		t.Helper()
		page := screen.Top().Page()
		var got []string
		for _, record := range page.Regions()[0].Nav().VisibleItems().Items() {
			got = append(got, record.Title())
		}
		if screen.ActiveRoute().View != "files" || files.CurrentDir() != dir || !slices.Equal(got, want) {
			t.Fatalf("route %s, directory %s and entries %v, want files, %s and %v", screen.ActiveRoute().View, files.CurrentDir(), got, dir, want)
		}
	}

	press("7")
	assertRows(root, "empty", "sub")
	press("j", "enter")
	assertRows(sub, "report.html")
	press("o", "e")
	press("O")
	if got := screen.ActiveRoute().View; got != "artifact_handlers" || screen.Top().Z() != 1 {
		t.Fatalf("handler picker = %s, Z=%d", got, screen.Top().Z())
	}
	press("j", "enter")
	assertRows(sub, "report.html")
	want := [][]string{{mtm, "web", "open", doc}, {"demo-editor", doc}, {"open", doc}}
	if !slices.EqualFunc(launched, want, slices.Equal[[]string]) {
		t.Fatalf("handler argv = %q, want %q", launched, want)
	}
	press(".")
	assertRows(sub, ".secret", "report.html")
	press(".")
	assertRows(sub, "report.html")

	press("enter")
	if route := screen.ActiveRoute(); route.View != "show" || route.Ref == nil || route.Ref.ID != "sub/report.html" {
		t.Fatalf("file detail route = %+v", route)
	}
	press("7", "-")
	assertRows(root, "empty", "sub")
	press("j", "l")
	assertRows(sub, "report.html")
	press("backspace")
	assertRows(root, "empty", "sub")
	press("~")
	assertRows(filesTestRealPath(t, home), "notes.txt")
	press("g", "r")
	assertRows(root, "empty", "sub")
}

func registerFilesForTest(t *testing.T, files *filesystem.Filesystem) {
	t.Helper()
	previous, hadPrevious := filesystem.Get(filesystem.DefaultKey)
	filesystem.Register(filesystem.DefaultKey, files)
	t.Cleanup(func() {
		if hadPrevious {
			filesystem.Register(filesystem.DefaultKey, previous)
		} else {
			filesystem.Remove(filesystem.DefaultKey)
		}
	})
}

func filesTestPrototype(t *testing.T, tools *aitools.AITools) (*Prototype, values.Screen) {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	p := newConfiguredPrototype(store, nil, cfg, tools)
	base, err := p.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	return p, p.UI().Mount(base)
}

func filesTestKey(t *testing.T, p *Prototype, screen values.Screen, key string) values.Screen {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 140, Height: 35}}
	next, _, _, err := p.Step(screen, values.KeyEvent{Key: key}, target)
	if err != nil || len(next.Notifications()) != 0 {
		t.Fatalf("key %q: error %v, notifications %v", key, err, next.Notifications())
	}
	return next
}

func filesTestRealPath(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}
