package app

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"

	"ofam.dev/matomeru/actions"
	"ofam.dev/matomeru/data"
	verbdefaults "ofam.dev/matomeru/defaults/verbs"
	"ofam.dev/matomeru/ext"
	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
)

// The verb, binding and mode nouns list the keymap's registries: every
// command (core's, the app's, the bundled catalogs', the user's actions.json
// and mounted extensions'), every binding row of every layer, and every mode.

// traitScopePrefix starts the scope of a binding that works in a trait.
const traitScopePrefix = "trait."

// extensionUnknown is the provenance of a row a mounted catalog added whose
// extension cannot be told from the row.
var extensionUnknown = strings.TrimSuffix(data.ProvenanceExtensionPrefix, ":")

func (a *App) registerKeymapDefinitions() {
	a.registerDefinitionSource("verbs", (*App).verbDefinitions, (*App).keymapStamp)
	a.registerDefinitionSource("bindings", (*App).bindingDefinitions, (*App).keymapStamp)
	a.registerDefinitionSource("modes", (*App).modeDefinitions, (*App).keymapStamp)
}

// keymapStamp moves when a binding layer or the command specs are replaced
// or grow, and when a noun is registered (a verb's noun reference).
func (a *App) keymapStamp() []any {
	return []any{identityOf(a.bind.bindings), identityOf(a.bind.userBindings), identityOf(a.bind.extBindings),
		identityOf(a.bind.specs), len(a.ext.recordActions), a.Store.Registry().Revision()}
}

// coreCommandIDs are the commands ochazuke's core registers itself.
var coreCommandIDs = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for _, sp := range core.DefaultRegistry().List() {
		out[sp.ID] = true
	}
	return out
})

// bundledCatalogFiles are the bundled catalogs' files by catalog name.
var bundledCatalogFiles = sync.OnceValue(ext.BundledCatalogFiles)

// verbOrigin tells where each command comes from.
type verbOrigin struct {
	recordActions map[string]actions.RecordActionSpec
	aliases       map[string]routes.Verb
	actionsFile   string
}

func (a *App) verbOrigin() verbOrigin {
	return verbOrigin{recordActions: a.ext.recordActions, aliases: a.nav.routing.aliases, actionsFile: a.configPath(actions.ActionsFile)}
}

// of is the provenance of command id: a declarative record action's (the
// user's actions.json, a bundled catalog, a mounted extension), a composed
// verb's file, else the Go package that registers it.
func (o verbOrigin) of(id string) (string, string) {
	if spec, ok := o.recordActions[id]; ok {
		return o.recordAction(spec)
	}
	if v, ok := o.aliases[id]; ok {
		return data.ProvenanceBuiltin, v.DefinedIn
	}
	if coreCommandIDs()[id] {
		return data.ProvenanceBuiltin, ochazukeCorePackage
	}
	if file := builtinVerbFiles()[id]; file != "" {
		return data.ProvenanceBuiltin, "defaults/verbs/" + file
	}
	return data.ProvenanceBuiltin, appPackage
}

// builtinVerbFiles are the bundled verb specs' files by verb id.
var builtinVerbFiles = sync.OnceValue(func() map[string]string {
	files, _ := verbdefaults.FilesByID()
	return files
})

func (o verbOrigin) recordAction(spec actions.RecordActionSpec) (string, string) {
	if spec.UserAction {
		return data.ProvenanceUserConfig, o.actionsFile
	}
	if file := bundledCatalogFiles()[spec.Source]; file != "" {
		return data.ProvenanceBuiltin, file
	}
	return data.ProvenanceExtension(spec.Source), spec.Binary
}

// verbDefinitions lists every command with the keys that run it
// (ActionsOf), by command id.
func (a *App) verbDefinitions() []definition {
	origin := a.verbOrigin()
	reg := a.Store.Registry()
	specs := map[string]core.CommandSpec{}
	for _, sp := range a.bind.specs {
		specs[sp.ID] = sp
	}
	infos := ActionsOf(a.bind.bindings, a.bind.specs)
	out := make([]definition, 0, len(infos))
	for _, info := range infos {
		source, definedIn := origin.of(info.ID)
		out = append(out, definition{ID: info.ID, Fields: verbFields(info, specs[info.ID], origin.aliases[info.ID], reg), Source: source, DefinedIn: definedIn})
	}
	return out
}

func verbFields(info ActionInfo, sp core.CommandSpec, alias routes.Verb, reg *data.Registry) map[string]any {
	fields := map[string]any{
		"id": info.ID, "title": specMetaTrimmed(sp, actions.MetaTitle), "description": info.Description,
		"namespace": info.Namespace, "tags": info.Tags, "params": info.Params, "keys": info.Keys, "bound": info.Bound,
		"mode": refValue(kindMode, info.Mode), "when": info.When, "cli": info.CLI, "mcp": info.MCP,
		"internal": info.Internal, "composedOf": alias.ComposedOf,
	}
	if _, ok := reg.Get(info.Namespace); ok {
		fields["noun"] = refValue(kindNoun, info.Namespace)
	}
	return fields
}

// bindingLayers tells which layer a row of the merged keymap came from: a
// row equal to one of bindings.json's is the user's, one equal to a mounted
// catalog's is that catalog's, any other is the app's default keymap.
type bindingLayers struct {
	user, ext map[string]int
	origin    verbOrigin
	userFile  string
}

func (a *App) bindingLayers() bindingLayers {
	return bindingLayers{user: rowCounts(a.bind.userBindings), ext: rowCounts(a.bind.extBindings), origin: a.verbOrigin(),
		userFile: a.configPath(bindingsFileName)}
}

func rowKey(b core.Binding) string {
	raw, _ := json.Marshal(b)
	return string(raw)
}

func rowCounts(rows []core.Binding) map[string]int {
	out := make(map[string]int, len(rows))
	for _, b := range rows {
		out[rowKey(b)]++
	}
	return out
}

func take(counts map[string]int, key string) bool {
	if counts[key] == 0 {
		return false
	}
	counts[key]--
	return true
}

// of is the provenance of row: the user's bindings.json, the catalog that
// added it (the provenance of the verb it runs), else the default keymap.
func (l bindingLayers) of(row core.Binding) (string, string) {
	key := rowKey(row)
	if take(l.user, key) {
		return data.ProvenanceUserConfig, l.userFile
	}
	if !take(l.ext, key) {
		return data.ProvenanceBuiltin, defaultBindingsDir
	}
	if spec, ok := l.origin.recordActions[row.Command]; ok {
		return l.origin.recordAction(spec)
	}
	return extensionUnknown, ""
}

// bindingDefinitions lists every row of the merged keymap, the user's rows
// first, as the keymap reads them.
func (a *App) bindingDefinitions() []definition {
	layers := a.bindingLayers()
	seen := map[string]int{}
	out := make([]definition, 0, len(a.bind.bindings))
	for _, row := range a.bind.bindings {
		source, definedIn := layers.of(row)
		base := bindingID(source, row)
		id := base
		if n := seen[base]; n > 0 {
			id = fmt.Sprintf("%s-%d", base, n+1)
		}
		seen[base]++
		out = append(out, definition{ID: id, Fields: bindingFields(row), Source: source, DefinedIn: definedIn})
	}
	return out
}

// bindingID is a short hash of what makes a row the row it is (its layer,
// mode, scope, keys, guard and what it runs), not its hint: a row has no
// natural id, and a note on it stays with it while those stay the same.
func bindingID(source string, b core.Binding) string {
	b.Hint = ""
	h := fnv.New64a()
	h.Write([]byte(source + "\x00" + rowKey(b)))
	return fmt.Sprintf("%016x", h.Sum64())[:12]
}

func bindingFields(b core.Binding) map[string]any {
	key := strings.Join(b.Keys, " ")
	if key == "" {
		key = "‹" + b.Class + "›"
	}
	fields := map[string]any{
		"key": key, "class": b.Class, "verb": refValue(kindVerb, b.Command), "mode": refValue(kindMode, b.Mode),
		"scope": b.Scope, "when": b.When, "as": b.As, "widget": b.Widget, "args": b.Args, "hint": b.Hint,
		"unbind": b.Unbind, "phase": b.Phase, "layer": b.Layer,
	}
	if name, ok := strings.CutPrefix(b.Scope, traitScopePrefix); ok {
		fields["trait"] = refValue(kindTrait, name)
	}
	return fields
}

// modeDefinitions lists the modes with the mode each falls back to and how
// many bindings name it (ModesOf).
func (a *App) modeDefinitions() []definition {
	infos := ModesOf(Modes(), a.bind.bindings)
	out := make([]definition, 0, len(infos))
	for _, m := range infos {
		fields := map[string]any{"name": m.Name, "base": refValue(kindMode, m.Base), "passthrough": m.Passthrough, "bindingCount": m.Bindings}
		out = append(out, definition{ID: m.Name, Fields: fields, Source: data.ProvenanceBuiltin, DefinedIn: modesFile})
	}
	return out
}
