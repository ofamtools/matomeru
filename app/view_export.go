package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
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

// scheduleViewExport writes the drawn tree after page.exportDebounceMs when
// its shape moved since the last write.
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
			a.drawn.export.pending = false
			_, _ = a.writeViewExport()
			return s
		}
	})
}

// writeViewExport writes the drawn tree's node records to this session's
// export file and returns the file.
func (a *App) writeViewExport() (string, error) {
	exp := viewExport{Session: viewSession(), Focus: a.drawn.focus, WrittenAt: time.Now().UTC()}
	for _, def := range plainDefinitions(a.viewDefinitions()) {
		exp.Nodes = append(exp.Nodes, viewRecord{ID: def.ID, Fields: def.Fields, Relations: def.Relations})
	}
	body, err := json.Marshal(exp)
	if err != nil {
		return "", err
	}
	file := filepath.Join(a.dataDir(), viewExportDir, exp.Session+".json")
	if err := writeFileAtomic(file, body); err != nil {
		return "", err
	}
	a.drawn.export.shape = a.drawnShape()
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
