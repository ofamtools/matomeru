package data

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestReadDirectoryOrderHiddenAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(filepath.Join(dir, "zeta"), 0o755))
	must(os.Mkdir(filepath.Join(dir, "Alpha"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "big.go"), make([]byte, 300), 0o644))
	must(os.WriteFile(filepath.Join(dir, "a.md"), make([]byte, 10), 0o644))
	must(os.WriteFile(filepath.Join(dir, ".env"), nil, 0o644))
	must(os.Symlink(filepath.Join(dir, "zeta"), filepath.Join(dir, "link")))
	old := time.Now().Add(-time.Hour)
	must(os.Chtimes(filepath.Join(dir, "big.go"), old, old))

	names := func(l BrowseListing) []string {
		var out []string
		for _, e := range l.Entries {
			out = append(out, e.Name)
		}
		return out
	}
	l, err := ReadDirectory(dir, BrowseOptions{})
	must(err)
	if want := []string{"Alpha", "link", "zeta", "a.md", "big.go"}; !slices.Equal(names(l), want) {
		t.Fatalf("name order = %v, want %v", names(l), want)
	}
	if l.HiddenCount != 1 || l.EntryCount != 5 || l.Err != "" {
		t.Fatalf("counts = %d hidden, %d shown, err %q", l.HiddenCount, l.EntryCount, l.Err)
	}
	if link := l.Entries[1]; !link.IsSymlink || !link.IsDir {
		t.Fatalf("symlink to a dir = %+v", link)
	}
	if l.Entries[3].Ext != ".md" {
		t.Fatalf("ext = %q", l.Entries[3].Ext)
	}

	l, _ = ReadDirectory(dir, BrowseOptions{Sort: BrowseSortSize, ShowHidden: true})
	if want := []string{"Alpha", "link", "zeta", "big.go", "a.md", ".env"}; !slices.Equal(names(l), want) {
		t.Fatalf("size order with hidden = %v, want %v", names(l), want)
	}
	l, _ = ReadDirectory(dir, BrowseOptions{Sort: BrowseSortMTime})
	if got := names(l)[3:]; !slices.Equal(got, []string{"a.md", "big.go"}) {
		t.Fatalf("mtime file order = %v", got)
	}
}

func TestReadDirectoryUnreadableIsNonFatal(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone")
	l, err := ReadDirectory(missing, BrowseOptions{})
	if err != nil || l.Err == "" || len(l.Entries) != 0 || l.Dir != missing {
		t.Fatalf("missing dir listing = %+v, err %v", l, err)
	}
}

func TestBrowseBreadcrumbsAndParent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX paths")
	}
	crumbs := BrowseBreadcrumbs("/home/me/claude/docs", "/home/me")
	var labels []string
	for _, c := range crumbs {
		labels = append(labels, c.Label)
	}
	if !slices.Equal(labels, []string{"~", "claude", "docs"}) || crumbs[2].Path != "/home/me/claude/docs" {
		t.Fatalf("home crumbs = %+v", crumbs)
	}
	if crumbs := BrowseBreadcrumbs("/usr/lib", "/home/me"); len(crumbs) != 3 || crumbs[0].Label != "/" || crumbs[1].Path != "/usr" {
		t.Fatalf("root crumbs = %+v", crumbs)
	}
	if crumbs := BrowseBreadcrumbs("/", ""); len(crumbs) != 1 || crumbs[0].Path != "/" {
		t.Fatalf("bare root crumbs = %+v", crumbs)
	}
	if BrowseParent("/") != "" || BrowseParent("/usr") != "/" {
		t.Fatal("parent of root must be empty and of /usr must be /")
	}
}
