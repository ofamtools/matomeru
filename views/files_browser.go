package views

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// FilesTabBrowse is the Files page tab that walks the disk one directory at a time.
const FilesTabBrowse = "browse"

// BrowseViewSpec is everything the Browse tab draws: the listing (entries
// already narrowed by any filter) and the cursor within it.
type BrowseViewSpec struct {
	Listing     data.BrowseListing
	SelectedIdx int
}

// browseKind is how one kind of entry looks: its icon and theme tone.
type browseKind struct {
	icon, tone string
}

// browseKinds is the look of each entry kind; browseExtKinds maps file
// extensions onto them. Both are data, so a new kind is a row, not a branch.
var browseKinds = map[string]browseKind{
	"dir":     {"▸", "accent"},
	"symlink": {"↪", "info"},
	"doc":     {"≡", "success"},
	"code":    {"λ", "row.attention"},
	"image":   {"◩", "warning"},
	"file":    {"·", "text"},
}

var browseExtKinds = map[string]string{
	".md": "doc", ".markdown": "doc", ".mmd": "doc", ".html": "doc", ".htm": "doc", ".txt": "doc", ".pdf": "doc", ".rst": "doc",
	".go": "code", ".py": "code", ".rb": "code", ".js": "code", ".ts": "code", ".tsx": "code", ".jsx": "code",
	".rs": "code", ".c": "code", ".h": "code", ".cpp": "code", ".java": "code", ".sh": "code", ".zsh": "code",
	".json": "code", ".yaml": "code", ".yml": "code", ".toml": "code", ".sql": "code", ".css": "code", ".lua": "code",
	".png": "image", ".jpg": "image", ".jpeg": "image", ".gif": "image", ".svg": "image", ".webp": "image", ".heic": "image",
}

// BrowseEntryKind names the kind used to style an entry.
func BrowseEntryKind(e data.BrowseEntry) string {
	switch {
	case e.IsSymlink:
		return "symlink"
	case e.IsDir:
		return "dir"
	}
	if kind, ok := browseExtKinds[e.Ext]; ok {
		return kind
	}
	return "file"
}

var browseColumns = []any{
	map[string]any{"title": "Name", "key": "name"},
	map[string]any{"title": "Size", "key": "size", "align": "right", "width": 8},
	map[string]any{"title": "Modified", "key": "modified", "align": "right", "width": 10},
}

func browseRows(spec BrowseViewSpec, now time.Time) []filesRow {
	rows := make([]filesRow, 0, len(spec.Listing.Entries))
	for _, e := range spec.Listing.Entries {
		look := browseKinds[BrowseEntryKind(e)]
		name, size := e.Name, HumanSize(e.Size)
		if e.IsDir {
			name, size = name+"/", "—"
		}
		tone := ""
		if e.Dotfile {
			tone = "dim"
		}
		nameTone := look.tone
		if look.tone == "text" {
			nameTone = ""
		}
		rows = append(rows, filesRow{path: e.Path, isDir: e.IsDir, rich: &ui.TableRowSpec{
			Cells:     []any{name, size, filesAge(now, e.ModTime)},
			Tone:      tone,
			CellTones: []string{nameTone, "muted", "muted"},
			CellIcons: []string{look.icon, "", ""},
			IconTones: []string{look.tone, "", ""},
		}})
	}
	return rows
}

func browseEmptyText(l data.BrowseListing) string {
	switch {
	case l.Err != "":
		return "Cannot read this directory: " + l.Err
	case l.HiddenCount > 0 && !l.ShowHidden:
		return fmt.Sprintf("Only hidden files here (%d) · . shows them.", l.HiddenCount)
	default:
		return "Empty directory."
	}
}

// BrowseTrail is the trail of the listed directory: one crumb per path
// segment (Breadcrumbs), each opening its directory with files.browse.open.
func BrowseTrail(l data.BrowseListing) []ui.Crumb {
	out := make([]ui.Crumb, len(l.Breadcrumbs))
	for i, c := range l.Breadcrumbs {
		out[i] = ui.Crumb{Label: c.Label, Ref: &core.Ref{Kind: "fs.path", ID: c.Path}}
		if i < len(l.Breadcrumbs)-1 {
			out[i].Command, out[i].Args = "files.browse.open", map[string]any{"path": c.Path}
		}
	}
	return out
}

// browseBar is the listing's status line: counts, hidden and sort state,
// and the jump keys. Where the listing stands is its trail (BrowseTrail).
func browseBar(spec BrowseViewSpec) ui.ViewNode {
	l := spec.Listing
	var line strings.Builder
	var spans []ui.ToneSpan
	cursor := 0
	write := func(value, tone string) {
		line.WriteString(value)
		end := cursor + utf8.RuneCountInString(value)
		if tone != "" {
			spans = append(spans, ui.ToneSpan{From: cursor, To: end, Tone: tone})
		}
		cursor = end
	}
	write(fmt.Sprintf(" %d items", l.EntryCount), "muted")
	if l.HiddenCount > 0 {
		state := "hidden"
		if l.ShowHidden {
			state = "shown"
		}
		write(fmt.Sprintf(" · %d dotfiles %s", l.HiddenCount, state), "dim")
	}
	write("  ", "")
	write(" Sort: "+BrowseSortLabel(l.Sort)+" ", "badge.accent")
	if l.Err != "" {
		write("  ", "")
		write("⚠ unreadable", "warning")
	}
	write("   ~ home · \\ root · b jump", "dim")
	return fixed(ui.ViewNode{
		ID:    "files.browse.bar",
		Kind:  ui.KindText,
		Props: map[string]any{"text": line.String(), "spans": spans},
	}, 1)
}

// BrowseSortLabel is the display name of a Browse sort mode.
func BrowseSortLabel(mode data.BrowseSortMode) string {
	switch mode {
	case data.BrowseSortMTime:
		return "Modified"
	case data.BrowseSortSize:
		return "Size"
	default:
		return "Name"
	}
}

func browseFacts(spec BrowseViewSpec, facts map[string]any) {
	l := spec.Listing
	facts["browseDir"] = l.Dir
	facts["browseAtRoot"] = l.ParentDir == ""
	facts["browseShowHidden"] = l.ShowHidden
	facts["browseSort"] = string(l.Sort)
	facts["browseError"] = l.Err
}

// HumanSize renders a byte count with a binary unit (B, K, M, G, T).
func HumanSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%dB", n)
	}
	value, unit := float64(n), 0
	units := []string{"B", "K", "M", "G", "T", "P"}
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if value < 10 {
		return fmt.Sprintf("%.1f%s", value, units[unit])
	}
	return fmt.Sprintf("%.0f%s", value, units[unit])
}
