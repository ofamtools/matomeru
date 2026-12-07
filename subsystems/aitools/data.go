package aitools

import (
	"embed"
	"encoding/json"

	"ofam.dev/matomeru/subsystems/values"
)

// The nouns this subsystem answers.
const (
	ToolKind        = "ai_tool"
	RunKind         = "ai_run"
	ArtifactKind    = "artifact"
	FileHandlerKind = "file_handler"
)

// The tool kinds, sources and the built-in harness name discovery writes.
const (
	toolSkill   = "skill"
	toolAgent   = "agent"
	toolCommand = "command"
	toolTool    = "tool"

	sourceSystem  = "system"
	sourceBuiltin = "builtin"
	sourceBoth    = "both"

	harnessBuiltin = "matomeru"
)

//go:embed ai_tool.json ai_run.json artifact.json file_handler.json harnesses.json tools.json
var dataFiles embed.FS

// schemas holds each noun's schema, by kind.
var schemas = mustSchemas(ToolKind, RunKind, ArtifactKind, FileHandlerKind)

// Kinds lists the nouns this subsystem reads as records.
func Kinds() []string { return []string{ToolKind, RunKind, ArtifactKind, FileHandlerKind} }

func mustSchemas(kinds ...string) map[string]values.Schema {
	out := make(map[string]values.Schema, len(kinds))
	for _, kind := range kinds {
		var schema values.Schema
		mustJSON(kind+".json", &schema)
		out[kind] = schema
	}
	return out
}

func mustJSON(name string, into any) {
	raw, err := dataFiles.ReadFile(name)
	if err == nil {
		err = json.Unmarshal(raw, into)
	}
	if err != nil {
		panic("subsystems/aitools: " + name + ": " + err.Error())
	}
}

// harnessCLI is how one harness's CLI takes a model and extra directories.
type harnessCLI struct {
	ID        string `json:"id"`
	Bin       string `json:"bin"`
	ModelFlag string `json:"modelFlag"`
	DirFlag   string `json:"dirFlag"`
}

// harnessTable is harnesses.json: the harness order, the CLIs, and the
// default scan roots relative to the home directory.
type harnessTable struct {
	Order []string     `json:"order"`
	CLIs  []harnessCLI `json:"clis"`
	Roots []ScanRoot   `json:"roots"`
}

type builtinTool struct {
	Name        string `json:"name"`
	Location    string `json:"location"`
	Description string `json:"description"`
}

var (
	builtinTools = mustTable[[]builtinTool]("tools.json")
	harnesses    = mustTable[harnessTable]("harnesses.json")
)

func mustTable[T any](name string) T {
	var t T
	mustJSON(name, &t)
	return t
}

// cli returns the CLI of harness id.
func (t harnessTable) cli(id string) (harnessCLI, bool) {
	for _, c := range t.CLIs {
		if c.ID == id {
			return c, true
		}
	}
	return harnessCLI{}, false
}

// rank orders harness id in Order; unknown harnesses sort after.
func (t harnessTable) rank(id string) int {
	for i, h := range t.Order {
		if h == id {
			return i
		}
	}
	return len(t.Order)
}
