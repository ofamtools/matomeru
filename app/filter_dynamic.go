package app

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
)

func (a *App) ensureDynamicFilter(id string) *queryFilter {
	if a == nil || a.nav == nil || id == "" {
		return nil
	}
	if a.nav.dynamicFilterIDs == nil {
		a.nav.dynamicFilterIDs = map[string]bool{}
	}
	a.nav.dynamicFilterIDs[id] = true
	return a.ensureQueryFilter(id)
}

func (a *App) dynamicFilterFor(id string) traits.Filterable {
	if a == nil || a.nav == nil || !a.nav.dynamicFilterIDs[id] {
		return nil
	}
	return a.filterRegistry().Get(id)
}

func (a *App) dynamicFiltersMemoKey() string {
	if a == nil || a.nav == nil || len(a.nav.dynamicFilterIDs) == 0 {
		return ""
	}
	keys := make([]string, 0, len(a.nav.dynamicFilterIDs))
	for k := range a.nav.dynamicFilterIDs {
		if f := a.filterRegistry().Get(k); f != nil && f.IsFiltered() {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		f := a.filterRegistry().Get(k)
		fmt.Fprintf(&b, "|df:%s:%q:%s", k, f.FilterQuery(), f.FilterMode())
	}
	return b.String()
}

// filterableNodeID is the one rule for "this node is filterable", shared by
// the filter lookup (resolveNodeFilterSpec) and the dynamic narrowing: a node
// with a FilterSpec filters under the spec's ID (or its own), a node whose
// effective traits (declared, else its kind's defaults from ochazuke's
// kind_traits.json, where table, tree and picker carry filter) include the
// filter trait under its own ID. It returns "" for any other.
func filterableNodeID(id string, spec *ui.FilterSpec, nodeTraits []string) string {
	if spec != nil {
		if spec.ID != "" {
			return spec.ID
		}
		return id
	}
	if id != "" && slices.Contains(nodeTraits, traits.TraitFilter) {
		return id
	}
	return ""
}

// applyDynamicViewFilters walks root and filters any ViewNode whose FilterSpec
// ID is backed by an active dynamic queryFilter (tables, trees, markdown, and
// recursive container children).
func (a *App) applyDynamicViewFilters(root *ui.ViewNode) {
	if a == nil || a.nav == nil || len(a.nav.dynamicFilterIDs) == 0 || root == nil {
		return
	}
	var walk func(n *ui.ViewNode)
	walk = func(n *ui.ViewNode) {
		if id := filterableNodeID(n.ID, n.Filter, n.EffectiveTraits()); id != "" {
			if f := a.dynamicFilterFor(id); f != nil && f.IsFiltered() {
				applyDynamicFilterToNode(n, f.FilterQuery(), f.FilterMode())
				return
			}
		}
		for i := range n.Children {
			walk(&n.Children[i])
		}
	}
	walk(root)
}
