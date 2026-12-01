package app

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"os"
	"path/filepath"
	"strconv"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/harness"
)

// harnessSourceName is the record source the harness noun file names.
const harnessSourceName = "harness"

// registerHarnessSource registers the harness record source: one record per
// harness defaults.json and the user's harnesses.json define (disabled and
// not-installed ones too), read from the files each time they change.
func (a *App) registerHarnessSource() {
	a.RegisterRecordSource(harnessSourceName, RecordSourceFuncs{
		List: func(_ context.Context, kind string) ([]data.Record, error) { return a.harnessRecords(kind) },
		Rev:  func(string) int64 { return a.harnessRevision() },
	})
}

func (a *App) harnessFile() string {
	if a.opts.ConfigDir == "" {
		return ""
	}
	return filepath.Join(a.opts.ConfigDir, harnessesFileName)
}

// harnessRevision moves when harnesses.json changes on disk or the installed
// inventory changes.
func (a *App) harnessRevision() int64 {
	h := fnv.New64a()
	if path := a.harnessFile(); path != "" {
		if info, err := os.Stat(path); err == nil {
			h.Write([]byte(info.ModTime().String() + "|" + strconv.FormatInt(info.Size(), 10)))
		}
	}
	a.rt.harnessMu.RLock()
	gen := a.rt.harnessGen
	a.rt.harnessMu.RUnlock()
	h.Write([]byte("|" + strconv.FormatInt(gen, 10)))
	return int64(h.Sum64())
}

// harnessRecords reads harnesses.json again, so an edit made by any program
// shows in the list and reaches the next launch, and lists every harness.
func (a *App) harnessRecords(kind string) ([]data.Record, error) {
	path := a.harnessFile()
	var cfg harness.FileConfig
	if path != "" {
		loaded, err := harness.LoadFile(path)
		if err != nil {
			return nil, err
		}
		cfg = loaded
	}
	a.rt.harnessMu.Lock()
	installed := a.rt.harnessInstalled
	a.rt.harnessCfg = cfg
	a.rt.harnessEntries = harness.MergeInstalled(installed, cfg)
	a.rt.harnessMu.Unlock()
	listed := harness.List(installed, cfg, path)
	out := make([]data.Record, 0, len(listed))
	for _, l := range listed {
		rec, err := harnessRecord(kind, l)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

// harnessRecord turns a listed harness into a record whose fields are its
// JSON keys (the harness noun file declares the same names).
func harnessRecord(kind string, l harness.Listed) (data.Record, error) {
	raw, err := json.Marshal(l)
	if err != nil {
		return data.Record{}, err
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return data.Record{}, err
	}
	return data.Record{Kind: kind, ID: l.ID, Fields: fields}, nil
}
