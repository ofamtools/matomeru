package app

import (
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
)

// The trait and component nouns serve what ochazuke defines: every trait
// (the library's trait binding rows, the traits its kind table gives each
// view kind, and every trait a binding row or a drawn node names) and every
// component (each view kind of the kind table, and each kind a drawn node
// has), so their indexes list them without anyone creating records.
//
//	component -has->     trait   the traits a component's nodes get by default

const (
	traitsPackage   = "ofam.dev/ochazuke/traits"
	kindTableFile   = "ofam.dev/ochazuke/ui/kind_traits.json"
	viewNodePackage = "ofam.dev/ochazuke/ui"
)

func (a *App) registerUIConceptDefinitions() {
	a.registerDefinitionSource("traits", (*App).traitDefinitions, (*App).uiConceptStamp)
	a.registerDefinitionSource("components", (*App).componentDefinitions, (*App).uiConceptStamp)
}

// uiConceptStamp moves with the keymap (a row's trait scope) and the drawn
// tree's shape (a node's kind and traits).
func (a *App) uiConceptStamp() []any {
	return append(a.keymapStamp(), a.drawnShape(), len(ui.KindTraits))
}

// traitVerbs gathers every trait's name with the verbs its rows run.
type traitVerbs map[string][]string

func (m traitVerbs) add(name, verb string) {
	if name == "" {
		return
	}
	if _, ok := m[name]; !ok {
		m[name] = nil
	}
	if verb != "" && !slices.Contains(m[name], verb) {
		m[name] = append(m[name], verb)
	}
}

// traitDefinitions lists every trait by name: the verbs its default rows
// run and the scope its rows work in.
func (a *App) traitDefinitions() []definition {
	verbs := traitVerbs{}
	library := traits.TraitBindingRows()
	for name, rows := range library {
		for _, b := range rows {
			verbs.add(name, b.Command)
		}
	}
	for _, spec := range ui.KindTraits {
		for _, name := range spec.Traits {
			verbs.add(strings.TrimPrefix(name, traitScopePrefix), "")
		}
	}
	for _, b := range a.bind.bindings {
		if name, ok := strings.CutPrefix(b.Scope, traitScopePrefix); ok {
			verbs.add(name, b.Command)
		}
	}
	for _, d := range a.drawnNodes() {
		_, names := frameScopes(d.frames)
		for _, name := range names {
			verbs.add(name, "")
		}
	}
	out := make([]definition, 0, len(verbs))
	for _, name := range slices.Sorted(maps.Keys(verbs)) {
		list := verbs[name]
		slices.Sort(list)
		definedIn := traitsPackage
		if _, ok := library[name]; !ok {
			definedIn = viewNodePackage
		}
		fields := map[string]any{"name": name, "verbs": stringList(list), "scope": refValue(kindScope, traitScopePrefix+name)}
		out = append(out, definition{ID: name, Fields: fields, Source: data.ProvenanceBuiltin, DefinedIn: definedIn})
	}
	return out
}

// componentDefinitions lists every view kind of the kind table, and every
// kind a drawn node has, with the traits it carries by default.
func (a *App) componentDefinitions() []definition {
	specs := map[string]ui.KindSpec{}
	maps.Copy(specs, ui.KindTraits)
	drawn := map[string]int{}
	for _, d := range a.drawnNodes() {
		drawn[d.n.Kind]++
		if _, ok := specs[d.n.Kind]; !ok && d.n.Kind != "" {
			specs[d.n.Kind] = ui.KindSpec{}
		}
	}
	out := make([]definition, 0, len(specs))
	for _, kind := range slices.Sorted(maps.Keys(specs)) {
		spec := specs[kind]
		names := make([]string, 0, len(spec.Traits))
		for _, t := range spec.Traits {
			names = append(names, strings.TrimPrefix(t, traitScopePrefix))
		}
		from := core.Ref{Kind: kindComponent, ID: kind}
		rels := make([]data.Relation, 0, len(names))
		for i, name := range names {
			rels = append(rels, servedRelation(from, relHas, core.Ref{Kind: kindTrait, ID: name}, i))
		}
		fields := map[string]any{"name": kind, "traits": stringList(names), "description": spec.Note,
			"anyNode": spec.AnyNode, "mode": spec.Mode, "cursorProp": spec.Cursor, "itemsProp": spec.Items, "drawnCount": drawn[kind]}
		definedIn := kindTableFile
		if _, ok := ui.KindTraits[kind]; !ok {
			definedIn = viewNodePackage
		}
		out = append(out, definition{ID: kind, Fields: fields, Source: data.ProvenanceBuiltin, DefinedIn: definedIn, Relations: rels})
	}
	return out
}
