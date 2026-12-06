package app

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// The TUI exports the node records of the tree it draws to
// <dataDir>/view/<session>.json, debounced like page exports, so a process
// that draws nothing (the CLI, `mtm mcp serve`, an agent) serves the screen
// the owner sees (setting node.exportLive). The file is written only when
// the tree's shape moved since the last write.

// SetNodeExportLive turns the live view export on or off.
const SetNodeExportLive = "node.exportLive"

// viewExportDir is the folder of the exported trees, under the data dir.
const viewExportDir = "view"

// viewExport is what one export file holds.
type viewExport struct {
	Session   string       `json:"session"`
	Focus     string       `json:"focus"`
	WrittenAt time.Time    `json:"writtenAt"`
	Nodes     []viewRecord `json:"nodes"`
}

// viewRecord is one node record as exported: its ID, properties and the
// relations it serves.
type viewRecord struct {
	ID        string          `json:"id"`
	Fields    map[string]any  `json:"fields"`
	Relations []data.Relation `json:"relations,omitempty"`
}

// viewExportState is the export's debounce and the shape last written.
type viewExportState struct {
	pending bool
	shape   uint64
}

// viewSession names this TUI's export file: the mtm session, else "tui".
func viewSession() string {
	if s := strings.TrimSpace(os.Getenv("MTM_SESSION")); s != "" {
		return strings.ReplaceAll(s, string(filepath.Separator), "_")
	}
	return "tui"
}

// viewExportDue reports whether the live export runs: a live TUI (the real
// program, not a test or a headless reader) with node.exportLive on.
func (a *App) viewExportDue() bool {
	return a.opts.Live && a.cfg != nil && a.cfg.Settings != nil && a.cfg.Settings.Bool(SetNodeExportLive, true)
}

// SetNodeExportItemLimit is the most items a list node exports whole; a
// longer flat list exports the items drawn on screen (0: every item).
const SetNodeExportItemLimit = "node.exportItemLimit"

// fieldNodeItemCount is the node property holding a list's full item count
// when the export holds only its drawn items.
const fieldNodeItemCount = "itemCount"

// itemWindow is the part of a node's items list an export keeps: the
// indexes (in the full list, ascending) of the items the renderer drew.
type itemWindow struct {
	indexes []int
	total   int
}

// windowItems cuts a node's items list to the items the renderer drew when
// the list is flat (its kind names no nested Children) and holds more than
// limit items (0: never). It returns d over a copy of the node whose items
// property is the cut list, so the rows off screen are neither copied nor
// marshalled, and the window; d itself and a nil window otherwise.
func windowItems(d drawnNode, solved layout.Solved, limit int) (drawnNode, *itemWindow) {
	spec, ok := ui.KindTraits[d.n.Kind]
	if limit <= 0 || !ok || spec.Items == "" || spec.Children != "" || d.n.Props == nil {
		return d, nil
	}
	list := reflect.ValueOf(d.n.Props[spec.Items])
	if list.Kind() != reflect.Slice || list.Len() <= limit {
		return d, nil
	}
	win := &itemWindow{total: list.Len()}
	for _, it := range solved.Items[d.n.ID].Items {
		if it.Index >= 0 && it.Index < win.total {
			win.indexes = append(win.indexes, it.Index)
		}
	}
	slices.Sort(win.indexes)
	win.indexes = slices.Compact(win.indexes)
	win.indexes = win.indexes[:min(len(win.indexes), limit)]
	cut := make([]any, len(win.indexes))
	for i, at := range win.indexes {
		cut[i] = list.Index(at).Interface()
	}
	n := *d.n
	n.Props = maps.Clone(n.Props)
	n.Props[spec.Items] = cut
	d.n = &n
	return d, win
}

// scheduleViewExport writes the drawn tree after page.exportDebounceMs when
// its shape moved since the last write. The UI goroutine only gathers the
// node records (viewExportSnapshot); the JSON and the file are made off it.
func (a *App) scheduleViewExport() {
	if !a.viewExportDue() || a.drawn.export.pending || a.drawnShape() == a.drawn.export.shape {
		return
	}
	a.drawn.export.pending = true
	wait := time.Duration(a.cfg.Settings.Int(SetPageExportDebounceMs, 500)) * time.Millisecond
	a.background(func(ctx context.Context) func(core.State) core.State {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		return func(s core.State) core.State {
			exp, shape, dir := a.viewExportSnapshot()
			a.background(func(context.Context) func(core.State) core.State {
				_, err := writeViewExportFile(dir, exp)
				return func(s core.State) core.State {
					a.drawn.export.pending = false
					if err == nil {
						a.drawn.export.shape = shape
					}
					return s
				}
			})
			return s
		}
	})
}

// viewExportSnapshot gathers what one export writes: the drawn tree's node
// records as plain values (owned by the caller, safe off the UI goroutine),
// lists longer than node.exportItemLimit cut to their drawn items; the
// shape it was taken at; and the folder of the export files.
func (a *App) viewExportSnapshot() (viewExport, uint64, string) {
	exp := viewExport{Session: viewSession(), Focus: a.drawn.focus, WrittenAt: time.Now().UTC()}
	limit := 0
	if a.cfg != nil && a.cfg.Settings != nil {
		limit = a.cfg.Settings.Int(SetNodeExportItemLimit, 500)
	}
	var defs []definition
	if a.drawn.seq > 0 {
		defs = a.drawnDefinitions(limit)
	}
	for _, def := range plainDefinitions(defs) {
		exp.Nodes = append(exp.Nodes, viewRecord{ID: def.ID, Fields: def.Fields, Relations: def.Relations})
	}
	return exp, a.drawnShape(), filepath.Join(a.dataDir(), viewExportDir)
}

// writeViewExportFile marshals exp and writes it to its session's file in
// dir. It touches nothing of the app, so it runs off the UI goroutine.
func writeViewExportFile(dir string, exp viewExport) (string, error) {
	body, err := json.Marshal(exp)
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, exp.Session+".json")
	if err := writeFileAtomic(file, body); err != nil {
		return "", err
	}
	return file, nil
}

// writeViewExport writes the drawn tree's node records to this session's
// export file, here and now, and returns the file.
func (a *App) writeViewExport() (string, error) {
	exp, shape, dir := a.viewExportSnapshot()
	file, err := writeViewExportFile(dir, exp)
	if err != nil {
		return "", err
	}
	a.drawn.export.shape = shape
	return file, nil
}

// viewExportFile is the export a reader serves: this session's (MTM_SESSION)
// when it has one, else the newest.
func (a *App) viewExportFile() (string, os.FileInfo) {
	dir := filepath.Join(a.dataDir(), viewExportDir)
	if fi, err := os.Stat(filepath.Join(dir, viewSession()+".json")); err == nil {
		return filepath.Join(dir, viewSession()+".json"), fi
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	var best string
	var bestInfo os.FileInfo
	for _, m := range matches {
		if fi, err := os.Stat(m); err == nil && (bestInfo == nil || fi.ModTime().After(bestInfo.ModTime())) {
			best, bestInfo = m, fi
		}
	}
	return best, bestInfo
}

// viewExportStamp moves when the export file a reader serves changes.
func (a *App) viewExportStamp() any {
	file, fi := a.viewExportFile()
	if fi == nil {
		return ""
	}
	return file + "\x00" + fi.ModTime().String()
}

// readViewExport serves the exported tree's node records (none when no TUI
// exported one).
func (a *App) readViewExport() []definition {
	file, fi := a.viewExportFile()
	if fi == nil {
		return nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var exp viewExport
	if json.Unmarshal(raw, &exp) != nil {
		return nil
	}
	out := make([]definition, 0, len(exp.Nodes))
	for _, n := range exp.Nodes {
		out = append(out, definition{ID: n.ID, Fields: n.Fields, Source: registerProvenance, DefinedIn: file, Relations: n.Relations})
	}
	return out
}
