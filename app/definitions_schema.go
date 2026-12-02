package app

import (
	"encoding/json"
	"path"
	"sync"

	"ofam.dev/matomeru/data"
)

// The noun and field nouns list the schema registry: every noun the app
// has (built in, from schemas.json, from a mounted extension's catalog) and
// every field each declares.

// schemasConfigFile is the user's noun overlay in the config directory.
const schemasConfigFile = "schemas.json"

func (a *App) registerSchemaDefinitions() {
	a.registerDefinitionSource("nouns", (*App).nounDefinitions, (*App).schemaStamp)
	a.registerDefinitionSource("fields", (*App).fieldDefinitions, (*App).schemaStamp)
}

// schemaStamp moves when a schema is registered or an overlay replaces
// schemas, and when a mounted extension takes a noun.
func (a *App) schemaStamp() []any {
	return []any{a.Store.Registry().Revision(), len(a.ext.kindSources)}
}

// builtinSchemas are the nouns of the embedded noun files, by kind: what
// built in means for a noun and its fields.
var builtinSchemas = sync.OnceValue(func() map[string]data.Schema {
	schemas, _ := data.EmbeddedSchemas()
	out := make(map[string]data.Schema, len(schemas))
	for _, s := range schemas {
		out[s.Kind] = s
	}
	return out
})

// nounFile is the repository path of a built-in noun's file.
func nounFile(kind string) string { return path.Join("data", data.NounFilesDir, kind+".json") }

// schemaOrigin tells where each registered noun comes from.
type schemaOrigin struct {
	builtin  map[string]data.Schema
	binaries map[string]string // noun -> the extension binary that serves it
	userFile string
}

func (a *App) schemaOrigin() schemaOrigin {
	return schemaOrigin{builtin: builtinSchemas(), binaries: a.extCatalogBinaries(), userFile: a.configPath(schemasConfigFile)}
}

// noun is the provenance of a noun: a mounted extension's, an embedded
// noun file's, else the user's schemas.json.
func (o schemaOrigin) noun(kind string) (string, string) {
	if bin := o.binaries[kind]; bin != "" {
		return data.ProvenanceExtension(extensionID(bin)), bin
	}
	if _, ok := o.builtin[kind]; ok {
		return data.ProvenanceBuiltin, nounFile(kind)
	}
	return data.ProvenanceUserConfig, o.userFile
}

// field is the provenance of a field: its noun's, except a field
// schemas.json adds to a built-in noun.
func (o schemaOrigin) field(kind, name string) (string, string) {
	source, definedIn := o.noun(kind)
	if source != data.ProvenanceBuiltin {
		return source, definedIn
	}
	if _, declared := o.builtin[kind].Field(name); declared {
		return source, definedIn
	}
	return data.ProvenanceUserConfig, o.userFile
}

// nounDefinitions lists every registered noun with every key of its
// definition, as its noun file spells it.
func (a *App) nounDefinitions() []definition {
	origin := a.schemaOrigin()
	schemas := a.Store.Registry().List()
	out := make([]definition, 0, len(schemas))
	for _, sc := range schemas {
		fields := jsonFields(sc)
		fields["fieldCount"] = len(sc.Fields)
		source, definedIn := origin.noun(sc.Kind)
		out = append(out, definition{ID: sc.Kind, Fields: fields, Source: source, DefinedIn: definedIn})
	}
	return out
}

// fieldDefinitions lists every field of every registered noun, by
// <kind>.<name>, with every key of its definition.
func (a *App) fieldDefinitions() []definition {
	origin := a.schemaOrigin()
	var out []definition
	for _, sc := range a.Store.Registry().List() {
		for _, f := range sc.Fields {
			fields := jsonFields(f)
			fields["noun"] = refValue(kindNoun, sc.Kind)
			source, definedIn := origin.field(sc.Kind, f.Name)
			out = append(out, definition{ID: sc.Kind + "." + f.Name, Fields: fields, Source: source, DefinedIn: definedIn})
		}
	}
	return out
}

// jsonFields is v's JSON object as fields.
func jsonFields(v any) map[string]any {
	out := map[string]any{}
	if b, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}
