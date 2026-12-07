package filesystem

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// ErrOutsideRoot is returned for a path that would leave the root.
var ErrOutsideRoot = errors.New("filesystem: path is outside the root")

// Entry is one file or directory of a listing.
type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"` // relative to the root, slash-separated
	IsDir   bool      `json:"isDir"`
	Size    int64     `json:"size"`
	Mode    string    `json:"mode"`
	ModTime time.Time `json:"modTime"`
}

// FileContent is one file as read. Text is empty for a Binary file, whose
// bytes are in Data.
type FileContent struct {
	Path   string `json:"path"`
	Text   string `json:"text"`
	Data   []byte `json:"-"`
	Size   int64  `json:"size"`
	Binary bool   `json:"binary"`
}

// engine runs the filesystem operations under one root directory.
type engine struct {
	root string

	mu         sync.Mutex
	dir        string
	showHidden bool
	rev        int64
	dirStamp   time.Time
}

// newEngine roots an engine at rootDir, made absolute and, when it exists,
// free of symlinks, so the traversal guard compares real paths.
func newEngine(rootDir string) *engine {
	root, err := filepath.Abs(rootDir)
	if err != nil {
		root = filepath.Clean(rootDir)
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	return &engine{root: root, dir: root}
}

func (e *engine) Root() string { return e.root }

// resolve turns rel into its slash-separated relative path ("" for the
// root) and absolute path, refusing an absolute path, one that climbs out
// with "..", and a symlink that leads outside the root.
func (e *engine) resolve(rel string) (string, string, error) {
	clean := filepath.Clean(filepath.FromSlash(strings.TrimSpace(rel)))
	if clean == "." {
		return "", e.root, nil
	}
	if !filepath.IsLocal(clean) {
		return "", "", fmt.Errorf("%w: %s", ErrOutsideRoot, rel)
	}
	abs := filepath.Join(e.root, clean)
	if real, err := filepath.EvalSymlinks(abs); err == nil && !e.within(real) {
		return "", "", fmt.Errorf("%w: %s", ErrOutsideRoot, rel)
	}
	return filepath.ToSlash(clean), abs, nil
}

// within reports whether the real path abs is the root or below it.
func (e *engine) within(abs string) bool {
	rel, err := filepath.Rel(e.root, abs)
	return err == nil && filepath.IsLocal(rel)
}

func (e *engine) List(relDir string) ([]Entry, error) {
	rel, abs, err := e.resolve(relDir)
	if err != nil {
		return nil, err
	}
	return listDir(rel, abs)
}

func listDir(rel, abs string) ([]Entry, error) {
	items, err := os.ReadDir(abs)
	if err != nil {
		return nil, fmt.Errorf("filesystem: list %q: %w", rel, err)
	}
	entries := make([]Entry, 0, len(items))
	for _, item := range items {
		info, err := item.Info()
		if err != nil {
			continue // removed while listing
		}
		entry := entryOf(rel, info)
		if info.Mode()&os.ModeSymlink != 0 {
			if target, err := os.Stat(filepath.Join(abs, item.Name())); err == nil {
				entry.IsDir = target.IsDir()
			}
		}
		entries = append(entries, entry)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, nil
}

// entryOf describes info, a child of directory relDir.
func entryOf(relDir string, info fs.FileInfo) Entry {
	return Entry{
		Name: info.Name(), Path: filepath.ToSlash(filepath.Join(relDir, info.Name())), IsDir: info.IsDir(),
		Size: info.Size(), Mode: info.Mode().String(), ModTime: info.ModTime(),
	}
}

// stat describes the file or directory at relPath.
func (e *engine) stat(relPath string) (Entry, error) {
	rel, abs, err := e.resolve(relPath)
	if err != nil {
		return Entry{}, err
	}
	return statPath(rel, abs)
}

func statPath(path, abs string) (Entry, error) {
	info, err := os.Stat(abs)
	if err != nil {
		return Entry{}, fmt.Errorf("filesystem: stat %q: %w", path, err)
	}
	entry := entryOf(parentOf(path), info)
	entry.Path = path
	return entry, nil
}

// parentOf is the directory holding rel ("" for the root's children).
func parentOf(rel string) string {
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[:i]
	}
	return ""
}

func (e *engine) Read(relPath string) (FileContent, error) {
	rel, abs, err := e.resolve(relPath)
	if err != nil {
		return FileContent{}, err
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return FileContent{}, fmt.Errorf("filesystem: read %q: %w", rel, err)
	}
	content := FileContent{Path: rel, Data: b, Size: int64(len(b)), Binary: isBinary(b)}
	if !content.Binary {
		content.Text = string(b)
	}
	return content, nil
}

// isBinary reports whether b is not text: it holds a NUL byte or is not
// valid UTF-8.
func isBinary(b []byte) bool {
	return bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b)
}
