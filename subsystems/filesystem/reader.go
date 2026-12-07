package filesystem

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"ofam.dev/matomeru/subsystems/values"
)

// Kind is the noun a file or directory reads as.
const Kind = "file"

// dirField is the QuerySpec.Where key naming the directory to list.
const dirField = "dir"

// fileSchemaJSON is the file noun's schema.
//
//go:embed file.json
var fileSchemaJSON []byte

var fileSchema = mustFileSchema()

func mustFileSchema() values.Schema {
	var schema values.Schema
	if err := json.Unmarshal(fileSchemaJSON, &schema); err != nil {
		panic("subsystems/filesystem: file.json: " + err.Error())
	}
	return schema
}

var _ values.GraphReader = (*engine)(nil)

// record is entry as a record of the file noun, with its git status word.
func (e *engine) record(entry Entry, status map[string]string) values.Record {
	kind := "file"
	if entry.IsDir {
		kind = "dir"
	}
	return values.NewRecord(values.Ref{Kind: Kind, ID: entry.Path}, fileSchema, values.Map{
		"name": entry.Name, "path": entry.Path, dirField: parentOf(entry.Path), "type": kind,
		"size": entry.Size, "mode": entry.Mode, "modifiedAt": entry.ModTime.UTC().Format(time.RFC3339),
		"gitStatus": status[entry.Path],
	}, e, nil)
}

// statusByPath is each changed path's status word; empty outside a git
// repository.
func (e *engine) statusByPath() map[string]string {
	entries, _ := e.GitStatus()
	words := make(map[string]string, len(entries))
	for _, entry := range entries {
		words[entry.Path] = entry.Status
	}
	return words
}

// Load returns the file ref names by its relative path.
func (e *engine) Load(ref values.Ref) (values.Record, error) {
	if ref.Kind != Kind {
		return values.Record{}, fmt.Errorf("filesystem: load %s: not a %s", ref, Kind)
	}
	entry, err := e.stat(ref.ID)
	if err != nil {
		return values.Record{}, err
	}
	return e.record(entry, e.statusByPath()), nil
}

// Query lists the directory spec.Where["dir"] names (the root when absent)
// as file records, then applies the rest of spec: its other Where
// properties, SortBy, Limit and Page.
func (e *engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
	if spec.Kind != Kind {
		return values.RecordSet{}, fmt.Errorf("filesystem: query %q: not a %s", spec.Kind, Kind)
	}
	entries, err := e.List(values.Args(spec.Where).String(dirField, ""))
	if err != nil {
		return values.RecordSet{}, err
	}
	status := e.statusByPath()
	recs := make([]values.Record, 0, len(entries))
	for _, entry := range entries {
		recs = append(recs, e.record(entry, status))
	}
	items := refine(values.NewRecordSet(recs, e), spec).Items()
	if spec.Page == nil {
		return values.NewQueriedRecordSet(items, e, spec), nil
	}
	start := min(spec.Page.Offset(), len(items))
	return values.NewPagedRecordSet(items[start:min(start+spec.Page.MaxSize(), len(items))], e, spec, *spec.Page, len(items)), nil
}

// refine applies spec's Where (but the directory), SortBy and Limit to set.
func refine(set values.RecordSet, spec values.QuerySpec) values.RecordSet {
	for field, want := range spec.Where {
		if field != dirField {
			set = set.Where(field, want)
		}
	}
	if spec.SortBy != "" {
		set = set.SortBy(spec.SortBy, spec.Desc)
	}
	return set.Limit(spec.Limit)
}

// Related lists a directory's files when asked for the file kind; files
// have no other relations.
func (e *engine) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	if from.Kind != Kind || targetKind != Kind {
		return nil, nil
	}
	entry, err := e.stat(from.ID)
	if err != nil || !entry.IsDir {
		return nil, err
	}
	set, err := e.Query(values.QuerySpec{Kind: Kind, Where: values.Map{dirField: from.ID}})
	return set.Items(), err
}

// Schema returns the file noun's schema.
func (e *engine) Schema(kind string) (values.Schema, bool) { return fileSchema, kind == Kind }

// Rev grows when the root directory's entries change.
func (e *engine) Rev() int64 {
	info, err := os.Stat(e.root)
	if err != nil {
		return 0
	}
	return info.ModTime().UnixNano()
}
