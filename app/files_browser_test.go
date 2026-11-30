package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/pathpicker"
)

func newBrowseApp(t *testing.T) (*App, *Driver) {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	a, err := New(store, Options{FS: pathpicker.OSFS{}, Now: func() time.Time { return now }, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return a, NewDriver(a, 140, 36)
}

func filesBrowseTo(d *Driver, dir string) {
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdFilesBrowseOpen, Args: map[string]any{"path": dir}, Actor: User}})
}

func TestFilesBrowseTraversal(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"alpha/inner", "beta", "gamma"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"notes.md", ".secret", "alpha/inner/deep.txt"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte("# hi\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, d := newBrowseApp(t)
	filesBrowseTo(d, root)
	selected := func() string { s, _ := filesPageFact(t, a, "selectedPath").(string); return s }
	if a.Space() != SpaceFiles || filesPageFact(t, a, "filesTab") != views.FilesTabBrowse || filesPageFact(t, a, "browseDir") != root {
		t.Fatalf("browse.open landed on %q tab %v dir %v", a.Space(), filesPageFact(t, a, "filesTab"), filesPageFact(t, a, "browseDir"))
	}
	if frame := d.Frame(); !strings.Contains(frame, "[Browse]") || !strings.Contains(frame, "alpha/") || strings.Contains(frame, ".secret") {
		t.Fatalf("browse frame:\n%s", frame)
	}

	d.Keys("j")
	if selected() != filepath.Join(root, "beta") {
		t.Fatalf("j selected %s", selected())
	}
	d.Keys("k", "l", "enter")
	if got := filesPageFact(t, a, "browseDir"); got != filepath.Join(root, "alpha", "inner") {
		t.Fatalf("l then enter descended to %v", got)
	}
	d.Keys("h")
	if selected() != filepath.Join(root, "alpha", "inner") {
		t.Fatalf("h restored cursor on %s, want the directory just left", selected())
	}
	d.Keys("-")
	if selected() != filepath.Join(root, "alpha") {
		t.Fatalf("- restored cursor on %s", selected())
	}
	d.Keys("j", "j", "l", "h")
	if selected() != filepath.Join(root, "gamma") {
		t.Fatalf("revisiting kept cursor on %s", selected())
	}

	d.Keys(".")
	if frame := d.Frame(); !strings.Contains(frame, ".secret") {
		t.Fatalf(". did not show dotfiles:\n%s", frame)
	}
	d.Keys("s")
	if filesPageFact(t, a, "browseSort") != string(data.BrowseSortMTime) {
		t.Fatalf("s sort = %v", filesPageFact(t, a, "browseSort"))
	}
	d.Keys("y")
	if a.Register(core.RegClipboard) != selected() {
		t.Fatalf("y yanked %q, want %q", a.Register(core.RegClipboard), selected())
	}

	d.Keys(`\`)
	if filesPageFact(t, a, "browseDir") != "/" || filesPageFact(t, a, "browseAtRoot") != true {
		t.Fatalf(`\ went to %v`, filesPageFact(t, a, "browseDir"))
	}
	d.Keys("h")
	if filesPageFact(t, a, "browseDir") != "/" {
		t.Fatal("h left the disk root")
	}
	d.Keys("~")
	if home, _ := os.UserHomeDir(); filesPageFact(t, a, "browseDir") != home {
		t.Fatalf("~ went to %v", filesPageFact(t, a, "browseDir"))
	}
}

func TestFilesBrowseFilterAndOpenFile(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{"readme.md", "main.go"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte("# Title\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, d := newBrowseApp(t)
	filesBrowseTo(d, root)
	d.Keys("/")
	d.Type("read")
	d.Keys("enter")
	if got := filesPageFact(t, a, "count"); got != 1 {
		t.Fatalf("filter count = %v", got)
	}
	d.Keys("enter")
	if a.Modal() != "reader" {
		t.Fatalf("enter on a Markdown file opened %v", a.Modal())
	}
}

func TestFilesBaseDirEnterBrowses(t *testing.T) {
	base := t.TempDir()
	a, d := newBrowseApp(t)
	if _, err := a.files.baseStore.Add(base, 1, a.now()); err != nil {
		t.Fatal(err)
	}
	a.refreshBaseDirs()
	d.Keys("g", "d", "tab", "enter")
	if filesPageFact(t, a, "filesTab") != views.FilesTabBrowse || filesPageFact(t, a, "browseDir") != base {
		t.Fatalf("enter on a base dir: tab %v dir %v", filesPageFact(t, a, "filesTab"), filesPageFact(t, a, "browseDir"))
	}
	d.Keys("b")
	if a.Modal() != filesBrowseJumpID {
		t.Fatal("b did not open the jump picker")
	}
}

func TestFilesBrowseShowHiddenSetting(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".dot"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, show := range []bool{false, true} {
		a, d := newBrowseApp(t)
		a.cfg.userSettings[SetFilesBrowseShowHidden] = show
		a.reloadSettings()
		filesBrowseTo(d, root)
		if got := filesPageFact(t, a, "count") == 1; got != show {
			t.Fatalf("browseShowHidden=%v listed dotfile = %v", show, got)
		}
	}
}
