package views

import (
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/ui"
)

func TestFilesBrowseView(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	listing := data.BrowseListing{
		Dir: "/home/me/docs", ParentDir: "/home/me",
		Breadcrumbs: data.BrowseBreadcrumbs("/home/me/docs", "/home/me"),
		Entries: []data.BrowseEntry{
			{Name: "src", Path: "/home/me/docs/src", IsDir: true},
			{Name: "link", Path: "/home/me/docs/link", IsDir: true, IsSymlink: true},
			{Name: "guide.md", Path: "/home/me/docs/guide.md", Ext: ".md", Size: 2048, ModTime: now.Add(-3 * time.Hour)},
			{Name: ".env", Path: "/home/me/docs/.env", Dotfile: true, Size: 12},
		},
		EntryCount: 4, HiddenCount: 1, ShowHidden: true, Sort: data.BrowseSortSize,
	}
	root := FilesViewAt(FilesViewSpec{ActiveTab: FilesTabBrowse, Browse: BrowseViewSpec{Listing: listing}, SelectedIdx: 2}, now)
	facts := root.Facts
	if facts["filesTab"] != FilesTabBrowse || facts["selectedPath"] != "/home/me/docs/guide.md" || facts["selectedIsDir"] != false ||
		facts["browseDir"] != "/home/me/docs" || facts["browseAtRoot"] != false || facts["sortMode"] != "size" {
		t.Fatalf("facts = %+v", facts)
	}
	bar := root.Find("files.browse.bar")
	if bar == nil {
		t.Fatal("breadcrumb bar missing")
	}
	text, _ := bar.Props["text"].(string)
	if got := ui.TrailPath(root.Find("files.listing").TrailCrumbs(), "/"); got != "~ / docs" {
		t.Fatalf("trail %q, want ~ / docs", got)
	}
	for _, want := range []string{"4 items", "1 dotfiles shown", "Sort: Size"} {
		if !strings.Contains(text, want) {
			t.Fatalf("bar %q lacks %q", text, want)
		}
	}
	rows, _ := root.Find(FilesListID).Props["rows"].([]ui.TableRowSpec)
	if len(rows) != 4 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].Cells[0] != "src/" || rows[0].CellIcons[0] != "▸" || rows[1].CellIcons[0] != "↪" {
		t.Fatalf("dir/symlink rows = %+v %+v", rows[0], rows[1])
	}
	if rows[2].Cells[1] != "2.0K" || rows[2].Cells[2] != "3h ago" || rows[2].CellIcons[0] != "≡" {
		t.Fatalf("doc row = %+v", rows[2])
	}
	if rows[3].Tone != "dim" {
		t.Fatalf("dotfile row tone = %q", rows[3].Tone)
	}

	listing.Entries, listing.EntryCount, listing.Err = nil, 0, "permission denied"
	root = FilesViewAt(FilesViewSpec{ActiveTab: FilesTabBrowse, Browse: BrowseViewSpec{Listing: listing}}, now)
	if body := root.Find(FilesListID); body == nil || !strings.Contains(body.Props["text"].(string), "permission denied") {
		t.Fatalf("unreadable directory body = %+v", body)
	}
}

func TestHumanSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0B", 1023: "1023B", 1536: "1.5K", 50 << 20: "50M", 3 << 30: "3.0G"} {
		if got := HumanSize(n); got != want {
			t.Errorf("HumanSize(%d) = %q, want %q", n, got, want)
		}
	}
}
