package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/actions"
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The relations the keymap's registries serve between verbs, nouns,
// bindings, modes and routes (derived from the verb specs and binding rows,
// never stored):
//
//	verb    -actsOn->   noun     the noun a verb works on
//	verb    -takes->    noun     a param's refKinds names the noun
//	binding -runs->     verb     the command a row runs
//	binding -unbinds->  verb     the command an unbind row takes a key from
//	binding -in->       mode     the mode a row works in (none is normal)
//	binding -scopedTo-> scope   the scope it works in (scope_source.go;
//	                            the scope -names-> the noun or route)
const (
	relActsOn   = "actsOn"
	relTakes    = "takes"
	relRuns     = "runs"
	relUnbinds  = "unbinds"
	relInMode   = "in"
	relScopedTo = "scopedTo"
)

// The bases of verb -actsOn-> noun, named on the relation's meta "via":
// the spec's meta (noun, scope, kinds), the namespace of its ID (task.* ,
// gh.pr.*), and the scope of a binding that runs it.
const (
	viaMeta      = "meta"
	viaNamespace = "namespace"
	viaScope     = "scope"
)

// keymapLinks resolves the names a verb spec or binding row holds to the
// records they name: registered nouns (by kind or by plural), routes and
// modes.
type keymapLinks struct {
	reg     *data.Registry
	plurals map[string]string // lowercased plural → kind
	routes  map[string]bool
	modes   map[string]bool
	// scopes are the scopes of the rows that run each command.
	scopes map[string][]string
}

func (a *App) keymapLinks() keymapLinks {
	reg := a.Store.Registry()
	l := keymapLinks{reg: reg, plurals: map[string]string{}, routes: map[string]bool{}, modes: map[string]bool{},
		scopes: map[string][]string{}}
	for _, sc := range reg.List() {
		if p := strings.ToLower(sc.Plural); p != "" && p != sc.Kind {
			l.plurals[p] = sc.Kind
		}
	}
	for _, r := range a.routeSet().All() {
		l.routes[r.Key()] = true
	}
	for _, m := range Modes() {
		l.modes[m.Name] = true
	}
	for _, b := range a.bind.bindings {
		if b.Command != "" && !b.Unbind && b.Scope != "" && !slices.Contains(l.scopes[b.Command], b.Scope) {
			l.scopes[b.Command] = append(l.scopes[b.Command], b.Scope)
		}
	}
	return l
}

// noun is the registered noun name names, by kind or plural.
func (l keymapLinks) noun(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	if _, ok := l.reg.Get(name); ok {
		return name, true
	}
	kind, ok := l.plurals[strings.ToLower(name)]
	return kind, ok
}

// namespaceNoun is the noun the longest dotted prefix of id names that is
// a noun: gh.pr.merge → gh.pr, task.queue.dispatch → task.
func (l keymapLinks) namespaceNoun(id string) (string, bool) {
	for p := id; ; {
		dot := strings.LastIndexByte(p, '.')
		if dot <= 0 {
			return "", false
		}
		p = p[:dot]
		if kind, ok := l.noun(p); ok {
			return kind, true
		}
	}
}

// metaNames lists the names a spec meta value holds: a string or a list.
func metaNames(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []string:
		return x
	case []any:
		var out []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// linkSet gathers relations from one end, one per far end, in first-seen
// order, with every basis that gave it under meta key.
type linkSet struct {
	from  core.Ref
	kind  string
	key   string
	order []core.Ref
	why   map[core.Ref][]string
}

func newLinkSet(from core.Ref, kind, key string) *linkSet {
	return &linkSet{from: from, kind: kind, key: key, why: map[core.Ref][]string{}}
}

func (s *linkSet) add(to core.Ref, why string) {
	if _, ok := s.why[to]; !ok {
		s.order = append(s.order, to)
	}
	if !slices.Contains(s.why[to], why) {
		s.why[to] = append(s.why[to], why)
	}
}

func (s *linkSet) relations() []data.Relation {
	out := make([]data.Relation, 0, len(s.order))
	for i, to := range s.order {
		rel := servedRelation(s.from, s.kind, to, i)
		rel.Meta = map[string]any{s.key: stringList(s.why[to])}
		out = append(out, rel)
	}
	return out
}

// verbRelations are the nouns verb id acts on and takes: acts on from its
// spec's meta (noun, scope, kinds), its namespace and the scopes of the rows
// that run it; takes from each param whose refKinds names a noun.
func (l keymapLinks) verbRelations(id string, sp core.CommandSpec, params []core.ParamSpec) []data.Relation {
	verb := core.Ref{Kind: kindVerb, ID: id}
	acts := newLinkSet(verb, relActsOn, "via")
	for _, key := range []string{actions.MetaNoun, actions.MetaScope, actions.MetaKinds} {
		for _, name := range metaNames(sp.Meta[key]) {
			if kind, ok := l.noun(name); ok {
				acts.add(core.Ref{Kind: kindNoun, ID: kind}, viaMeta)
			}
		}
	}
	if kind, ok := l.namespaceNoun(id); ok {
		acts.add(core.Ref{Kind: kindNoun, ID: kind}, viaNamespace)
	}
	for _, scope := range l.scopes[id] {
		if kind, ok := l.noun(scope); ok {
			acts.add(core.Ref{Kind: kindNoun, ID: kind}, viaScope)
		}
	}
	takes := newLinkSet(verb, relTakes, "params")
	for _, p := range params {
		for _, k := range p.RefKinds {
			if kind, ok := l.noun(k); ok {
				takes.add(core.Ref{Kind: kindNoun, ID: kind}, p.Name)
			}
		}
	}
	return append(acts.relations(), takes.relations()...)
}

// bindingRelations are the relations of binding row ref: the verb it runs
// (or unbinds), the mode it works in and its scope.
func (l keymapLinks) bindingRelations(ref core.Ref, b core.Binding) []data.Relation {
	var out []data.Relation
	if b.Command != "" {
		kind := relRuns
		if b.Unbind {
			kind = relUnbinds
		}
		out = append(out, servedRelation(ref, kind, core.Ref{Kind: kindVerb, ID: b.Command}, 0))
	}
	mode := b.Mode
	if mode == "" {
		mode = ModeNormal
	}
	if l.modes[mode] {
		out = append(out, servedRelation(ref, relInMode, core.Ref{Kind: kindMode, ID: mode}, 0))
	}
	if b.Scope != "" {
		out = append(out, servedRelation(ref, relScopedTo, core.Ref{Kind: kindScope, ID: b.Scope}, 0))
	}
	return out
}

// scopeRecord is the record a scope string names: a noun (by kind or
// plural), else a route (by its key).
func (l keymapLinks) scopeRecord(scope string) (core.Ref, bool) {
	if kind, ok := l.noun(scope); ok {
		return core.Ref{Kind: kindNoun, ID: kind}, true
	}
	if l.routes[scope] {
		return core.Ref{Kind: kindRoute, ID: scope}, true
	}
	return core.Ref{}, false
}
