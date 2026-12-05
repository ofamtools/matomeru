package app

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The scope noun serves every scope in use: each scope string a binding row
// names, each scope a drawn node sets (its own and its trait frames) and
// the app frame's. A scope is a string in ochazuke (ViewNode.Scope, a
// context frame's Scope, "trait.<name>"); here it is a record, so a
// binding's scopedTo relation always has a target.
//
//	binding -scopedTo-> scope   the scope a row works in (verb_links.go)
//	scope   -names->    noun|route  the noun or route a scope string names
//	scope   -within->   scope   a scope drawn inside another (the nearest
//	                            enclosing node's own scope)

const (
	relNames  = "names"
	relWithin = "within"
	// appScope is the scope of the context chain's outermost frame
	// (ui.ContextChain).
	appScope = "app"
)

// The classes of a scope: what its string names.
const (
	scopeClassApp   = "app"
	scopeClassNoun  = "noun"
	scopeClassRoute = "route"
	scopeClassTrait = "trait"
	scopeClassView  = "view"
)

func (a *App) registerScopeDefinitions() {
	a.registerDefinitionSource("scopes", (*App).scopeDefinitions, (*App).scopeStamp)
}

// scopeStamp moves with the keymap, the routes and the drawn tree's shape.
func (a *App) scopeStamp() []any {
	return append(append(a.keymapStamp(), a.routesStamp()...), a.drawnShape())
}

// scopeUse gathers what one scope is used by.
type scopeUse struct {
	bindings int
	nodes    int
	within   []string
}

// scopeUses maps every scope in use to what uses it.
type scopeUses map[string]*scopeUse

func (m scopeUses) of(scope string) *scopeUse {
	u := m[scope]
	if u == nil {
		u = &scopeUse{}
		m[scope] = u
	}
	return u
}

// scopeDefinitions lists every scope in use, by its string.
func (a *App) scopeDefinitions() []definition {
	uses := scopeUses{appScope: {}}
	for _, b := range a.bind.bindings {
		if b.Scope != "" {
			uses.of(b.Scope).bindings++
		}
	}
	a.drawnScopeUses(uses)
	links := a.keymapLinks()
	out := make([]definition, 0, len(uses))
	for _, scope := range slices.Sorted(maps.Keys(uses)) {
		u := uses[scope]
		from := core.Ref{Kind: kindScope, ID: scope}
		class, rels := scopeClass(links, from)
		for i, outer := range u.within {
			rels = append(rels, servedRelation(from, relWithin, core.Ref{Kind: kindScope, ID: outer}, i))
		}
		fields := map[string]any{"name": scope, "class": class, "bindingCount": u.bindings, "nodeCount": u.nodes,
			"drawn": u.nodes > 0}
		out = append(out, definition{ID: scope, Fields: fields, Source: data.ProvenanceBuiltin, DefinedIn: scopeDefinedIn(class),
			Relations: rels})
	}
	return out
}

// drawnScopeUses counts the scopes the drawn nodes set (their own and
// their trait frames), each within the nearest enclosing node's own scope.
func (a *App) drawnScopeUses(uses scopeUses) {
	own := map[string]string{} // node id → its own scope, else its nearest ancestor's
	for _, d := range a.drawnNodes() {
		enclosing := own[d.parent]
		scope, traitNames := frameScopes(d.frames)
		scopes := make([]string, 0, len(traitNames)+1)
		if scope != "" {
			scopes = append(scopes, scope)
		}
		for _, name := range traitNames {
			scopes = append(scopes, traitScopePrefix+name)
		}
		for _, sc := range scopes {
			u := uses.of(sc)
			u.nodes++
			if enclosing != "" && enclosing != sc && !slices.Contains(u.within, enclosing) {
				u.within = append(u.within, enclosing)
			}
		}
		own[d.id] = cmp.Or(scope, enclosing)
	}
}

// scopeClass is what a scope string names (its class) and the relation to
// the noun, route or trait it names.
func scopeClass(links keymapLinks, from core.Ref) (string, []data.Relation) {
	scope := from.ID
	if scope == appScope {
		return scopeClassApp, nil
	}
	if name, ok := strings.CutPrefix(scope, traitScopePrefix); ok {
		return scopeClassTrait, []data.Relation{servedRelation(from, relNames, core.Ref{Kind: kindTrait, ID: name}, 0)}
	}
	to, named := links.scopeRecord(scope)
	if !named {
		return scopeClassView, nil
	}
	class := scopeClassRoute
	if to.Kind == kindNoun {
		class = scopeClassNoun
	}
	return class, []data.Relation{servedRelation(from, relNames, to, 0)}
}

// scopeDefinedIn is where a scope's class is declared: trait scopes and the
// app frame by ochazuke, the rest by the app's bindings and pages.
func scopeDefinedIn(class string) string {
	switch class {
	case scopeClassTrait, scopeClassApp:
		return "ofam.dev/ochazuke/ui"
	}
	return defaultBindingsDir
}
