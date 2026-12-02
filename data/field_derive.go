package data

import (
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
)

// FieldDerive declares a field computed at read time: the named probe reads
// the record's From field and returns the value shown. Probes are I/O
// adapters registered by name (RegisterFieldProbe); a noun file picks one.
type FieldDerive struct {
	Probe string `json:"probe"`
	From  string `json:"from"`
}

// FieldProbe computes a derived value from a field's value.
type FieldProbe func(value any) any

// ProbePathExists is the probe that says whether a path is on disk.
const ProbePathExists = "path.exists"

// ProbeFileSize is the probe that reads a file's size in bytes (nil when
// the path is not on disk).
const ProbeFileSize = "file.size"

var fieldProbes = struct {
	sync.RWMutex
	byName map[string]FieldProbe
}{byName: map[string]FieldProbe{
	ProbePathExists: func(v any) any {
		p := strings.TrimSpace(Text(v))
		if p == "" {
			return false
		}
		_, err := os.Stat(cleanLinkPath(p))
		return err == nil
	},
	ProbeFileSize: func(v any) any {
		p := strings.TrimSpace(Text(v))
		if p == "" {
			return nil
		}
		st, err := os.Stat(cleanLinkPath(p))
		if err != nil {
			return nil
		}
		return st.Size()
	},
}}

// RegisterFieldProbe adds or replaces a named probe.
func RegisterFieldProbe(name string, probe FieldProbe) {
	fieldProbes.Lock()
	defer fieldProbes.Unlock()
	fieldProbes.byName[name] = probe
}

func fieldProbe(name string) FieldProbe {
	fieldProbes.RLock()
	defer fieldProbes.RUnlock()
	return fieldProbes.byName[name]
}

// FieldProbeNames lists the registered probes.
func FieldProbeNames() []string {
	fieldProbes.RLock()
	defer fieldProbes.RUnlock()
	return slices.Sorted(maps.Keys(fieldProbes.byName))
}

// WithDerivedFields returns rec with every derived field of schema computed
// now. Records of a schema without derived fields come back unchanged.
func WithDerivedFields(schema Schema, rec Record) Record {
	var out map[string]any
	for _, f := range schema.Fields {
		if f.Derive == nil {
			continue
		}
		probe := fieldProbe(f.Derive.Probe)
		if probe == nil {
			continue
		}
		if out == nil {
			out = maps.Clone(rec.Fields)
			if out == nil {
				out = map[string]any{}
			}
		}
		v, _ := rec.Value(f.Derive.From)
		out[f.Name] = probe(v)
	}
	if out != nil {
		rec.Fields = out
		if len(rec.Local) > 0 {
			rec.Local = maps.Clone(rec.Local)
			for _, f := range schema.Fields {
				if f.Derive != nil {
					delete(rec.Local, f.Name)
				}
			}
		}
	}
	return rec
}
