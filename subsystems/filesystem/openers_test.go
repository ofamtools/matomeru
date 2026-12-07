package filesystem_test

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/matomeru/subsystems/filesystem"
)

type openerRunner struct {
	argv        []string
	interactive bool
	err         error
	calls       int
}

func (r *openerRunner) Run(argv []string) error {
	r.argv = argv
	r.calls++
	r.interactive = false
	return r.err
}

func (r *openerRunner) RunInteractive(argv []string) error {
	err := r.Run(argv)
	r.interactive = true
	return err
}

func executable(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, nil, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func openerIDs(openers []filesystem.OpenerSpec) []string {
	var ids []string
	for _, opener := range openers {
		ids = append(ids, opener.ID())
	}
	return ids
}

func TestFileHandleMediaAndURI(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "folder.html")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	pathWithSpaces := filepath.Join(dir, "a file.svg")
	fileURI := (&url.URL{Scheme: "file", Host: "localhost", Path: pathWithSpaces}).String()
	for _, tc := range []struct {
		uri, canonical, mediaKind, local string
	}{
		{"report.MD", filepath.Join(dir, "report.MD"), "markdown", filepath.Join(dir, "report.MD")},
		{"~/report.txt", filepath.Join(dir, "report.txt"), "text", filepath.Join(dir, "report.txt")},
		{fileURI, pathWithSpaces, "html", pathWithSpaces},
		{folder, folder, "dir", folder},
		{"http", filepath.Join(dir, "http"), "file", filepath.Join(dir, "http")},
		{"https://example.invalid/file.md?show=1", "https://example.invalid/file.md?show=1", "url", ""},
	} {
		h := filesystem.HandleAt(tc.uri, dir, dir)
		if h.URI() != tc.canonical || h.MediaKind() != tc.mediaKind || h.LocalPath() != tc.local || h.Err() != nil {
			t.Errorf("HandleAt(%q) = (%q, %q, %q, %v), want (%q, %q, %q, nil)",
				tc.uri, h.URI(), h.MediaKind(), h.LocalPath(), h.Err(), tc.canonical, tc.mediaKind, tc.local)
		}
	}
	for _, uri := range []string{"", "https://", "file://remote/some/path", "file:///a%ZZ"} {
		h := filesystem.Handle(uri)
		if h.Err() == nil || len(h.Openers()) != 0 {
			t.Errorf("invalid target %q: err = %v, openers = %v", uri, h.Err(), openerIDs(h.Openers()))
		}
	}
}

func TestOpenerRulesAndDiscovery(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	executable(t, dir, "mtm", 0o700)
	executable(t, dir, "o-view", 0o700)
	executable(t, dir, "o-json", 0o600)
	executable(t, dir, "o-other", 0o700)
	options := []filesystem.OpenerOption{
		filesystem.WithBinDir(dir), filesystem.WithGOOS("darwin"), filesystem.WithEditor("vi"),
	}
	for _, tc := range []struct {
		target string
		ids    []string
	}{
		{filepath.Join(dir, "draft.html"), []string{"mtm-web", "browser", "editor", "ofam", "ofam/mtm", "reveal"}},
		{filepath.Join(dir, "draw.SVG"), []string{"mtm-web", "browser", "editor", "ofam", "ofam/mtm", "reveal"}},
		{filepath.Join(dir, "settings.json"), []string{"editor", "ofam", "reveal"}},
		{filepath.Join(dir, "transfer.bin"), []string{"ofam", "reveal"}},
		{"https://example.invalid/folder/a.md", []string{"browser"}},
	} {
		handle := filesystem.Handle(tc.target)
		if got := openerIDs(handle.Openers(options...)); !slices.Equal(got, tc.ids) {
			t.Errorf("Openers(%q) = %v, want %v", tc.target, got, tc.ids)
		}
		if got := openerIDs(filesystem.OpenersFor(tc.target, options...)); !slices.Equal(got, tc.ids) {
			t.Errorf("OpenersFor(%q) = %v, want %v", tc.target, got, tc.ids)
		}
	}
	opened, err := filesystem.Open(filepath.Join(dir, "draft.html"), "reveal", append(options,
		filesystem.WithExecRunner(&openerRunner{}))...)
	if want := []string{"open", "-R", filepath.Join(dir, "draft.html")}; err != nil || !slices.Equal(opened.Argv(), want) {
		t.Errorf("darwin reveal = %v, %v, want %v", opened.Argv(), err, want)
	}
	opened, err = filesystem.Open(filepath.Join(dir, "draft.html"), "reveal", append(options,
		filesystem.WithGOOS("linux"), filesystem.WithExecRunner(&openerRunner{}))...)
	if want := []string{"xdg-open", dir}; err != nil || !slices.Equal(opened.Argv(), want) {
		t.Errorf("linux reveal = %v, %v, want %v", opened.Argv(), err, want)
	}
}

func TestOpenerSelectionAndDispatch(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	path := filepath.Join(dir, "a file ; thing.go")
	uri := (&url.URL{Scheme: "file", Path: path}).String()
	runner := &openerRunner{}
	options := []filesystem.OpenerOption{
		filesystem.WithBinDir(dir), filesystem.WithGOOS("darwin"), filesystem.WithExecRunner(runner),
		filesystem.WithEditor(`"some editor" --flag 'two words' --empty "" escaped\ space '$unchanged'`),
	}
	handle := filesystem.Handle(uri)
	for _, selectOpener := range []func() (filesystem.OpenerSpec, bool){
		func() (filesystem.OpenerSpec, bool) { return handle.OptimalOpener(options...) },
		func() (filesystem.OpenerSpec, bool) { return filesystem.OptimalOpener(uri, options...) },
	} {
		spec, ok := selectOpener()
		if !ok || spec.ID() != "editor" || !spec.Terminal() || spec.Label() == "" {
			t.Fatalf("optimal = %q, %v, want editor", spec.ID(), ok)
		}
	}
	want := []string{"some editor", "--flag", "two words", "--empty", "", "escaped space", "$unchanged", path}
	spec, err := handle.Open("", options...)
	if err != nil || spec.ID() != "editor" || !runner.interactive || !slices.Equal(runner.argv, want) {
		t.Fatalf("Open default = %q, %v, argv %q, want %q", spec.ID(), err, runner.argv, want)
	}
	runner.argv[0] = "modified"
	if !slices.Equal(spec.Argv(), want) {
		t.Errorf("runner changed returned spec: %q", spec.Argv())
	}
	spec, err = filesystem.Open(uri, "editor", options...)
	if err != nil || spec.ID() != "editor" || !slices.Equal(runner.argv, want) {
		t.Errorf("Open explicit = %q, %v, argv %q, want %q", spec.ID(), err, runner.argv, want)
	}

	runner.err = errors.New("launch failed")
	spec, err = handle.Open("reveal", options...)
	if spec.ID() != "reveal" || runner.interactive || !errors.Is(err, runner.err) {
		t.Errorf("failed launch = %q, %v, want reveal, %v", spec.ID(), err, runner.err)
	}
	before := runner.calls
	if spec, err := handle.Open("missing", options...); err == nil || spec.ID() != "" || runner.calls != before {
		t.Errorf("missing opener launched or returned spec: %q, %v; calls = %d", spec.ID(), err, runner.calls)
	}

	empty := filesystem.Handle(filepath.Join(dir, "opaque.bin"))
	options = append(options, filesystem.WithGOOS("unknown"))
	if spec, ok := empty.OptimalOpener(options...); ok || spec.ID() != "" {
		t.Errorf("optimal for no matching opener = %q, %v", spec.ID(), ok)
	}
	if _, err := empty.Open("", options...); err == nil || runner.calls != before {
		t.Errorf("opening without a match: %v; calls = %d", err, runner.calls)
	}
}

func TestEditorEnvironmentAcceptsLiteralExecutablePath(t *testing.T) {
	dir := t.TempDir()
	editor := executable(t, dir, "my editor", 0o700)
	t.Setenv("EDITOR", editor)
	target := filepath.Join(dir, "notes.txt")
	opener, ok := filesystem.OptimalOpener(target, filesystem.WithBinDir(dir))
	if want := []string{editor, target}; !ok || !slices.Equal(opener.Argv(), want) {
		t.Fatalf("EDITOR path = %q, %v, want %q", opener.Argv(), ok, want)
	}
}
