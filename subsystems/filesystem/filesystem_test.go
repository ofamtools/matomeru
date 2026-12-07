package filesystem_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/values"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// repo makes a temp git repository with one commit: a.txt, docs/guide.md
// and old.txt.
func repo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	git(t, root, "init", "-q")
	write(t, root, "a.txt", "one\n")
	write(t, root, "docs/guide.md", "# Guide\n")
	write(t, root, "old.txt", "bye\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-q", "-m", "first")
	return root
}

func names(entries []filesystem.Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name
	}
	return out
}

func TestListAndRead(t *testing.T) {
	root := t.TempDir()
	write(t, root, "b.txt", "bee")
	write(t, root, "a.txt", "ay\n")
	write(t, root, "sub/deep/c.txt", "sea")
	write(t, root, "blob.bin", "\x00\x01\x02")
	fsys := filesystem.New(root)

	entries, err := fsys.List("")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := names(entries); !slices.Equal(got, []string{"sub", "a.txt", "b.txt", "blob.bin"}) {
		t.Errorf("root = %v (directories first, then by name)", got)
	}
	if e := entries[0]; !e.IsDir || e.Path != "sub" {
		t.Errorf("sub = %+v", e)
	}
	if e := entries[1]; e.IsDir || e.Size != 3 || e.ModTime.IsZero() || e.Mode == "" {
		t.Errorf("a.txt = %+v", e)
	}
	deep, err := fsys.List("sub/deep/")
	if err != nil || len(deep) != 1 || deep[0].Path != "sub/deep/c.txt" {
		t.Errorf("sub/deep = %+v %v", deep, err)
	}
	if _, err := fsys.List("missing"); err == nil {
		t.Error("List of a missing directory succeeded")
	}

	text, err := fsys.Read("./sub/deep/c.txt")
	if err != nil || text.Text != "sea" || text.Path != "sub/deep/c.txt" || text.Size != 3 || text.Binary {
		t.Errorf("Read text = %+v %v", text, err)
	}
	bin, err := fsys.Read("blob.bin")
	if err != nil || !bin.Binary || bin.Text != "" || len(bin.Data) != 3 {
		t.Errorf("Read binary = %+v %v", bin, err)
	}
}

func TestPathsStayInsideTheRoot(t *testing.T) {
	outer := t.TempDir()
	write(t, outer, "secret.txt", "secret")
	write(t, outer, "root/in.txt", "in")
	root := filepath.Join(outer, "root")
	if err := os.Symlink(filepath.Join(outer, "secret.txt"), filepath.Join(root, "leak")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outer, filepath.Join(root, "up")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("in.txt", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	fsys := filesystem.New(root)

	for _, path := range []string{"../secret.txt", "..", "a/../../secret.txt", filepath.Join(outer, "secret.txt"), "/etc/hosts", "leak", "up/secret.txt"} {
		if _, err := fsys.Read(path); !errors.Is(err, filesystem.ErrOutsideRoot) {
			t.Errorf("Read(%q) = %v, want ErrOutsideRoot", path, err)
		}
		if _, err := fsys.GitDiff(path); !errors.Is(err, filesystem.ErrOutsideRoot) {
			t.Errorf("GitDiff(%q) = %v, want ErrOutsideRoot", path, err)
		}
	}
	for _, dir := range []string{"..", "up", "/"} {
		if _, err := fsys.List(dir); !errors.Is(err, filesystem.ErrOutsideRoot) {
			t.Errorf("List(%q) = %v, want ErrOutsideRoot", dir, err)
		}
	}
	// A symlink that stays inside the root, and ".." that does too, read.
	for _, path := range []string{"alias", "sub/../in.txt"} {
		if got, err := fsys.Read(path); err != nil || got.Text != "in" {
			t.Errorf("Read(%q) = %+v %v", path, got, err)
		}
	}
}

func TestGitStatusAndDiff(t *testing.T) {
	root := repo(t)
	fsys := filesystem.New(root)
	if entries, err := fsys.GitStatus(); err != nil || len(entries) != 0 {
		t.Fatalf("clean repo status = %+v %v", entries, err)
	}

	write(t, root, "a.txt", "one\ntwo\n")       // modified, unstaged
	write(t, root, "docs/new.md", "new\n")      // untracked
	write(t, root, "staged.txt", "staged\n")    // added
	git(t, root, "add", "staged.txt")           //
	git(t, root, "rm", "-q", "old.txt")         // deleted, staged
	git(t, root, "mv", "docs/guide.md", "g.md") // renamed, staged

	entries, err := fsys.GitStatus()
	if err != nil {
		t.Fatalf("GitStatus: %v", err)
	}
	got := map[string]filesystem.GitEntry{}
	for _, e := range entries {
		got[e.Path] = e
	}
	want := map[string]struct {
		code, status string
		staged       bool
	}{
		"a.txt":       {" M", "modified", false},
		"docs/new.md": {"??", "untracked", false},
		"staged.txt":  {"A ", "added", true},
		"old.txt":     {"D ", "deleted", true},
		"g.md":        {"R ", "renamed", true},
	}
	if len(got) != len(want) {
		t.Errorf("status has %d entries, want %d: %+v", len(got), len(want), entries)
	}
	for path, w := range want {
		e, ok := got[path]
		if !ok || e.Code() != w.code || e.Status != w.status || e.Staged() != w.staged {
			t.Errorf("%s = %+v (found %v), want %+v", path, e, ok, w)
		}
	}
	if got["g.md"].OrigPath != "docs/guide.md" {
		t.Errorf("rename came from %q", got["g.md"].OrigPath)
	}

	diff, err := fsys.GitDiff("a.txt")
	if err != nil || !strings.Contains(diff, "+two") || !strings.Contains(diff, "a/a.txt") {
		t.Errorf("GitDiff(a.txt) = %q %v", diff, err)
	}
	if diff, err := fsys.GitDiff("staged.txt"); err != nil || !strings.Contains(diff, "+staged") {
		t.Errorf("a staged change should show against HEAD: %q %v", diff, err)
	}
	all, err := fsys.GitDiff("")
	if err != nil || !strings.Contains(all, "+two") || !strings.Contains(all, "+staged") || !strings.Contains(all, "-bye") {
		t.Errorf("whole diff = %q %v", all, err)
	}

	// Rooted in a subdirectory, paths are relative to that root.
	sub := filesystem.New(filepath.Join(root, "docs"))
	subEntries, err := sub.GitStatus()
	if err != nil || !slices.ContainsFunc(subEntries, func(e filesystem.GitEntry) bool { return e.Path == "new.md" && e.Status == "untracked" }) {
		t.Errorf("docs status = %+v %v", subEntries, err)
	}
	if slices.ContainsFunc(subEntries, func(e filesystem.GitEntry) bool { return e.Path == "a.txt" }) {
		t.Errorf("docs status reaches outside its root: %+v", subEntries)
	}
}

func TestGitBeforeTheFirstCommitAndOutsideARepo(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init", "-q")
	write(t, root, "first.txt", "first\n")
	git(t, root, "add", "first.txt")
	fsys := filesystem.New(root)
	if diff, err := fsys.GitDiff("first.txt"); err != nil || !strings.Contains(diff, "+first") {
		t.Errorf("diff with no HEAD = %q %v", diff, err)
	}

	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	plain := filesystem.New(t.TempDir())
	if _, err := plain.GitStatus(); err == nil {
		t.Error("GitStatus outside a repository succeeded")
	}
}

func TestFilesReadAsRecords(t *testing.T) {
	root := repo(t)
	write(t, root, "a.txt", "changed\n")
	fsys := filesystem.New(root)
	reader := fsys.Reader()

	schema, ok := reader.Schema(filesystem.Kind)
	if !ok || schema.Plural != "Files" || schema.SummaryField != "name" {
		t.Fatalf("schema = %+v %v", schema, ok)
	}
	fsys.ToggleHidden()
	set, err := reader.Query(values.QuerySpec{Kind: filesystem.Kind})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	var got []string
	for _, rec := range set.Items() {
		got = append(got, rec.Ref().ID+"="+rec.Field("type").DisplayText()+"/"+rec.Field("gitStatus").DisplayText())
	}
	if want := []string{".git=dir/", "docs=dir/", "a.txt=file/modified", "old.txt=file/"}; !slices.Equal(got, want) {
		t.Errorf("records = %v, want %v", got, want)
	}
	files, err := reader.Query(values.QuerySpec{Kind: filesystem.Kind, Where: values.Map{"type": "file"}, SortBy: "name", Desc: true, Page: values.NewPagination(1, 1)})
	if err != nil || files.Len() != 1 || files.TotalItems() != 2 || files.Items()[0].Title() != "old.txt" {
		t.Errorf("paged files = %d of %d %v", files.Len(), files.TotalItems(), err)
	}
	docs, err := reader.Query(values.QuerySpec{Kind: filesystem.Kind, Where: values.Map{"dir": "docs"}})
	if err != nil || docs.Len() != 1 || docs.Items()[0].Ref().ID != "docs/guide.md" {
		t.Errorf("docs = %v %v", docs.Items(), err)
	}
	rec, err := reader.Load(values.Ref{Kind: filesystem.Kind, ID: "docs/guide.md"})
	if err != nil || rec.Field("dir").DisplayText() != "docs" || rec.Field("name").DisplayText() != "guide.md" {
		t.Errorf("Load = %v %v", rec.Raw(), err)
	}
	children, err := reader.Related(values.Ref{Kind: filesystem.Kind, ID: "docs"}, filesystem.Kind)
	if err != nil || len(children) != 1 {
		t.Errorf("Related = %v %v", children, err)
	}
	if _, err := reader.Load(values.Ref{Kind: filesystem.Kind, ID: "../x"}); !errors.Is(err, filesystem.ErrOutsideRoot) {
		t.Errorf("Load outside = %v", err)
	}
	if reader.Rev() == 0 {
		t.Error("Rev of an existing root is zero")
	}
}

func TestNamedInstances(t *testing.T) {
	root := t.TempDir()
	write(t, root, "n.txt", "named")
	filesystem.Register("tmp", filesystem.New(root))
	t.Cleanup(func() { filesystem.Remove("tmp") })
	inst, ok := filesystem.Get("tmp")
	if !ok || !slices.Contains(filesystem.Keys(), "tmp") {
		t.Fatalf("tmp not registered: %v", filesystem.Keys())
	}
	if got, err := inst.Read("n.txt"); err != nil || got.Text != "named" {
		t.Errorf("Read = %+v %v", got, err)
	}

	filesystem.Register("", filesystem.New(root))
	t.Cleanup(func() { filesystem.Remove(filesystem.DefaultKey) })
	if entries, err := filesystem.List(""); err != nil || len(entries) != 1 {
		t.Errorf("shorthand List = %+v %v", entries, err)
	}
	if got, err := filesystem.Read("n.txt"); err != nil || got.Text != "named" {
		t.Errorf("shorthand Read = %+v %v", got, err)
	}
	real, _ := filepath.EvalSymlinks(root)
	if filesystem.Root() != real {
		t.Errorf("Root = %q, want %q", filesystem.Root(), real)
	}
	if _, ok := filesystem.Reader().Schema(filesystem.Kind); !ok {
		t.Error("shorthand Reader has no file schema")
	}
}
