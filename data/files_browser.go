package data

import (
	"cmp"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// BrowseSortMode orders the files of a directory listing; directories always
// come first.
type BrowseSortMode string

const (
	BrowseSortName  BrowseSortMode = "name"
	BrowseSortMTime BrowseSortMode = "mtime"
	BrowseSortSize  BrowseSortMode = "size"
)

// BrowseSortModes lists the sort modes in cycle order.
var BrowseSortModes = []BrowseSortMode{BrowseSortName, BrowseSortMTime, BrowseSortSize}

// BrowseOptions selects what ReadDirectory lists and how.
type BrowseOptions struct {
	ShowHidden bool
	Sort       BrowseSortMode
	// Home, when set, is shown as "~" in breadcrumbs.
	Home string
}

// BrowseEntry is one item of a directory listing.
type BrowseEntry struct {
	Name      string
	Path      string
	IsDir     bool // a directory, or a symlink that resolves to one
	IsSymlink bool
	Size      int64
	ModTime   time.Time
	Ext       string // lowercased, with its dot
	Dotfile   bool   // the name starts with a dot
}

// BrowseCrumb is one segment of the path to a listed directory.
type BrowseCrumb struct {
	Label string
	Path  string
}

// BrowseListing is a pure value describing one directory. Err holds a read
// failure (permission denied, missing directory): the listing is still valid,
// only empty.
type BrowseListing struct {
	Dir         string
	ParentDir   string // "" at the filesystem root
	Breadcrumbs []BrowseCrumb
	Entries     []BrowseEntry
	EntryCount  int // entries shown
	HiddenCount int // dotfiles present (shown or not)
	Sort        BrowseSortMode
	ShowHidden  bool
	Err         string
}

// NormalizeBrowseSort returns mode, or BrowseSortName when mode is unknown.
func NormalizeBrowseSort(mode BrowseSortMode) BrowseSortMode {
	if slices.Contains(BrowseSortModes, mode) {
		return mode
	}
	return BrowseSortName
}

// ReadDirectory lists dir. It never fails on an unreadable directory or entry:
// the problem is recorded in the listing's Err and the entries it could read
// are kept. The returned error is only for an empty or unresolvable path.
func ReadDirectory(dir string, opts BrowseOptions) (BrowseListing, error) {
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return BrowseListing{}, err
	}
	l := BrowseListing{
		Dir:         abs,
		ParentDir:   BrowseParent(abs),
		Breadcrumbs: BrowseBreadcrumbs(abs, opts.Home),
		Sort:        NormalizeBrowseSort(opts.Sort),
		ShowHidden:  opts.ShowHidden,
	}
	dirents, err := os.ReadDir(abs)
	if err != nil {
		l.Err = err.Error()
	}
	for _, d := range dirents {
		e := browseEntry(abs, d)
		if e.Dotfile {
			l.HiddenCount++
			if !opts.ShowHidden {
				continue
			}
		}
		l.Entries = append(l.Entries, e)
	}
	SortBrowseEntries(l.Entries, l.Sort)
	l.EntryCount = len(l.Entries)
	return l, nil
}

func browseEntry(dir string, d fs.DirEntry) BrowseEntry {
	name := d.Name()
	e := BrowseEntry{
		Name:      name,
		Path:      filepath.Join(dir, name),
		IsDir:     d.IsDir(),
		IsSymlink: d.Type()&fs.ModeSymlink != 0,
		Ext:       strings.ToLower(filepath.Ext(name)),
		Dotfile:   strings.HasPrefix(name, "."),
	}
	if info, err := d.Info(); err == nil {
		e.Size, e.ModTime = info.Size(), info.ModTime()
	}
	if e.IsSymlink {
		if target, err := os.Stat(e.Path); err == nil {
			e.IsDir = target.IsDir()
			if !e.IsDir {
				e.Size = target.Size()
			}
		}
	}
	if e.IsDir {
		e.Ext = ""
	}
	return e
}

// SortBrowseEntries puts directories first, then orders each group by mode
// (mtime and size newest/largest first), breaking ties by name.
func SortBrowseEntries(entries []BrowseEntry, mode BrowseSortMode) {
	slices.SortStableFunc(entries, func(a, b BrowseEntry) int {
		if a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		var c int
		switch mode {
		case BrowseSortMTime:
			c = b.ModTime.Compare(a.ModTime)
		case BrowseSortSize:
			if !a.IsDir {
				c = cmp.Compare(b.Size, a.Size)
			}
		}
		if c != 0 {
			return c
		}
		if c = cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
}

// BrowseParent is dir's parent, or "" when dir is the filesystem root.
func BrowseParent(dir string) string {
	parent := filepath.Dir(dir)
	if parent == dir {
		return ""
	}
	return parent
}

// BrowseBreadcrumbs splits dir into clickable segments, collapsing home to "~".
func BrowseBreadcrumbs(dir, home string) []BrowseCrumb {
	dir = filepath.Clean(dir)
	var crumbs []BrowseCrumb
	rest := dir
	if home = filepath.Clean(home); home != "." && home != "" && home != string(filepath.Separator) {
		if rel, err := filepath.Rel(home, dir); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			crumbs = append(crumbs, BrowseCrumb{Label: "~", Path: home})
			if rel == "." {
				return crumbs
			}
			return appendCrumbs(crumbs, home, rel)
		}
	}
	vol := filepath.VolumeName(rest)
	root := vol + string(filepath.Separator)
	crumbs = append(crumbs, BrowseCrumb{Label: root, Path: root})
	rel := strings.TrimPrefix(strings.TrimPrefix(rest, vol), string(filepath.Separator))
	if rel == "" {
		return crumbs
	}
	return appendCrumbs(crumbs, root, rel)
}

func appendCrumbs(crumbs []BrowseCrumb, base, rel string) []BrowseCrumb {
	cur := base
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		crumbs = append(crumbs, BrowseCrumb{Label: part, Path: cur})
	}
	return crumbs
}
