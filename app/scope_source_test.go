package app

import (
	"testing"

	"ofam.dev/ochazuke/core"
)

// The scope noun lists every scope in use (binding rows, drawn nodes, trait
// frames, the app frame); a binding's scopedTo always names a scope record,
// and a scope that names a noun relates to it.
func TestScopeSourceResolvesBindingScopes(t *testing.T) {
	a, _ := viewApp(t)
	scopes := map[string]map[string]any{}
	for _, rec := range listDefinitions(t, a, kindScope) {
		scopes[rec.ID] = rec.Fields
	}
	for _, want := range []string{appScope, "index", "trait.filter", "task"} {
		if scopes[want] == nil {
			t.Errorf("scope %q not served", want)
		}
	}
	if scopes["task"]["class"] != scopeClassNoun || scopes["trait.filter"]["class"] != scopeClassTrait {
		t.Errorf("classes: task %v, trait.filter %v", scopes["task"]["class"], scopes["trait.filter"]["class"])
	}
	scopeSrc := a.ext.recordSources[definitionSourcePrefix+"scopes"].(*definitionSource)
	if !relationTo(scopeSrc.Relations(core.Ref{Kind: kindScope, ID: "task"}), core.Ref{Kind: kindScope, ID: "task"}, relNames, core.Ref{Kind: kindNoun, ID: "task"}) {
		t.Error("scope task does not name the task noun")
	}
	bindSrc := a.ext.recordSources[definitionSourcePrefix+"bindings"].(*definitionSource)
	checked := 0
	for _, rec := range listDefinitions(t, a, kindBinding) {
		scope, _ := rec.Fields["scope"].(string)
		if scope == "" {
			continue
		}
		checked++
		if !relationTo(bindSrc.Relations(rec.Ref()), rec.Ref(), relScopedTo, core.Ref{Kind: kindScope, ID: scope}) {
			t.Fatalf("binding %s (scope %q) has no scopedTo scope", rec.ID, scope)
		}
		if scopes[scope] == nil {
			t.Fatalf("binding %s names scope %q, which is not served", rec.ID, scope)
		}
	}
	if checked == 0 {
		t.Fatal("no scoped binding rows")
	}
}

// The trait and component nouns list ochazuke's traits and view kinds with
// no records created.
func TestUIConceptSourcesListLibraryDefinitions(t *testing.T) {
	a, _ := viewApp(t)
	traitsByID, comps := map[string]bool{}, map[string]bool{}
	for _, rec := range listDefinitions(t, a, kindTrait) {
		traitsByID[rec.ID] = true
	}
	for _, rec := range listDefinitions(t, a, kindComponent) {
		comps[rec.ID] = true
	}
	for _, name := range []string{"filter", "nav", "scroll"} {
		if !traitsByID[name] {
			t.Errorf("trait %q not served", name)
		}
	}
	for _, kind := range []string{"table", "tree", "picker", "form"} {
		if !comps[kind] {
			t.Errorf("component %q not served", kind)
		}
	}
}
