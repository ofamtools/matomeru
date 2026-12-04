package app

import (
	"encoding/json"
	"maps"
	"path"
	"slices"
	"sync"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The noun and field nouns list the schema registry: every noun the app
// has (built in, from schemas.json, from a mounted extension's catalog) and
// every field each declares.

// schemasConfigFile is the user's noun overlay in the config directory.
const schemasConfigFile = "schemas.json"

func (a *App) registerSchemaDefinitions() {
	a.registerDefinitionSource("nouns", (*App).nounDefinitions, (*App).nounStamp)
	a.registerDefinitionSource("fields", (*App).fieldDefinitions, (*App).fieldStamp)
}

// fieldStamp is the schema stamp and the generation of the prop usage
// (fieldUsageStamp), so field records follow the records' props too.
func (a *App) fieldStamp() []any {
	return append(a.schemaStamp(), a.fieldUsageStamp())
}

// schemaStamp moves when a schema is registered or an overlay replaces
// schemas, and when a mounted extension takes a noun.
func (a *App) schemaStamp() []any {
	return []any{a.Store.Registry().Revision(), len(a.ext.kindSources)}
}

// nounStamp is the schema stamp and what the noun records' counts read: the
// store's revision, each served noun's last read, and the archived column's
// setting.
func (a *App) nounStamp() []any {
	return append(a.schemaStamp(), a.storeRev(), a.servedGeneration(), a.settingBoolOr(SetExplorerCountArchived, true))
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
	countArchived := a.settingBoolOr(SetExplorerCountArchived, true)
	schemas := a.Store.Registry().List()
	out := make([]definition, 0, len(schemas))
	for _, sc := range schemas {
		fields := jsonFields(sc)
		fields["fieldCount"] = len(sc.Fields)
		active, archived, counted := a.nounTally(sc.Kind)
		if !counted {
			active = -1 // the registry being listed: its own definitions, below
		}
		fields["recordCount"] = active
		if countArchived {
			fields["archivedCount"] = archived
		}
		source, definedIn := origin.noun(sc.Kind)
		out = append(out, definition{ID: sc.Kind, Fields: fields, Source: source, DefinedIn: definedIn})
	}
	for _, d := range out {
		if d.Fields["recordCount"] == -1 {
			d.Fields["recordCount"] = len(out)
		}
	}
	return out
}

// The relations the schema registry serves between nouns and fields.
const (
	kindField   = "field"
	relDeclares = "declares" // noun -> each field and record column it declares
	relUses     = "uses"     // noun -> each prop set on at least one of its records
	relTargets  = "targets"  // field -> each registered noun a ref field points at
)

// universalFieldsFile is the repository path of the universal properties' file.
const universalFieldsFile = "data/universal_fields.json"

// fieldDefinitions lists every prop of every registered noun as a field
// record, by <kind>.<name>: each field the noun declares, each universal
// property every record has (universal_fields.json), and each prop set on its
// stored records that it does not declare (declared false). With the usage
// scan on (fields.usageScan), each carries its usage, and the noun uses it
// when one of its records holds a value in it. Each field serves the
// relations from its noun (declares, uses) and to the nouns a ref field
// points at (targets).
func (a *App) fieldDefinitions() []definition {
	origin := a.schemaOrigin()
	usage := a.fieldUsageSnapshot()
	schemas := a.Store.Registry().List()
	registered := make(map[string]bool, len(schemas))
	for _, sc := range schemas {
		registered[sc.Kind] = true
	}
	var out []definition
	for _, sc := range schemas {
		p := fieldProjection{noun: core.Ref{Kind: kindNoun, ID: sc.Kind}, usage: usage, registered: registered, listed: map[string]bool{}}
		for _, f := range sc.Fields {
			source, definedIn := origin.field(sc.Kind, f.Name)
			out = append(out, p.field(f.Name, jsonFields(f), f.RefKinds, true, source, definedIn))
		}
		for _, f := range a.Store.Registry().UniversalFields() {
			if p.listed[f.Name] {
				continue // the noun declares a field of the property's name
			}
			fields := jsonFields(f)
			fields["universal"] = true
			out = append(out, p.field(f.Name, fields, nil, true, data.ProvenanceBuiltin, universalFieldsFile))
		}
		for _, name := range slices.Sorted(maps.Keys(usage[sc.Kind])) {
			if p.listed[name] {
				continue
			}
			fields := map[string]any{"name": name, "type": undeclaredType(usage[sc.Kind][name].ValueTypes)}
			out = append(out, p.field(name, fields, nil, false, data.ProvenanceStore, data.ProvenanceStore+":"+sc.Kind))
		}
	}
	return out
}

// fieldProjection makes the field records of one noun.
type fieldProjection struct {
	noun       core.Ref
	usage      data.FieldUsage
	registered map[string]bool
	listed     map[string]bool
	declared   int
	used       int
}

// field is the field record of one prop of the noun, with its usage and
// relations.
func (p *fieldProjection) field(name string, fields map[string]any, refKinds []string, declared bool, source, definedIn string) definition {
	p.listed[name] = true
	ref := core.Ref{Kind: kindField, ID: p.noun.ID + "." + name}
	fields["noun"] = refValue(kindNoun, p.noun.ID)
	fields["declared"] = declared
	fields["key"] = data.PropertyKey(p.noun.ID, name)
	var rels []data.Relation
	if declared {
		rels = append(rels, servedRelation(p.noun, relDeclares, ref, p.declared))
		p.declared++
	}
	if p.usage != nil {
		use, used := p.usage[p.noun.ID][name]
		fields["used"], fields["usedCount"] = used, use.Count
		if !use.First.IsZero() {
			fields["firstUsedAt"] = use.First.Format(time.RFC3339)
		}
		if !use.Last.IsZero() {
			fields["lastUsedAt"] = use.Last.Format(time.RFC3339)
		}
		fields["valueTypes"] = stringList(use.ValueTypes)
		if used {
			rels = append(rels, servedRelation(p.noun, relUses, ref, p.used))
			p.used++
		}
	}
	for i, kind := range refKinds {
		if p.registered[kind] {
			rels = append(rels, servedRelation(ref, relTargets, core.Ref{Kind: kindNoun, ID: kind}, i))
		}
	}
	return definition{ID: ref.ID, Fields: fields, Source: source, DefinedIn: definedIn, Relations: rels}
}

// undeclaredType is the field type of a prop no schema declares, from the
// JSON types of its values: the one type they share, else none.
func undeclaredType(jsonTypes []string) string {
	byJSON := map[string]string{"text": "string", "integer": "int", "real": "float", "true": "bool", "false": "bool",
		"array": "list", "object": "object"}
	out := ""
	for _, t := range jsonTypes {
		mapped := byJSON[t]
		if out != "" && mapped != out {
			return ""
		}
		out = mapped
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
