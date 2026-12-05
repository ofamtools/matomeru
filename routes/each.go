package routes

import (
	"maps"
	"strings"
)

// ValuePlaceholder is what a template route (one with Each) writes where
// each value goes.
const ValuePlaceholder = "{{value}}"

// SplitFieldPath splits "<kind>.<field>" at its last dot (a kind may hold
// dots, as ui.page does; a field does not).
func SplitFieldPath(s string) (kind, field string, ok bool) {
	i := strings.LastIndex(s, ".")
	if i <= 0 || i == len(s)-1 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

// ExpandEach replaces every template route (Each set) by one route per value
// values gives for its kind and field, with {{value}} replaced in every text
// it holds. A route already in the set under a generated route's key (a
// user's routes.json row) is kept in its place: one generated route is
// overridden by writing a route of the same subject kind and name. A
// template whose values cannot be read stands for no route.
func (s Set) ExpandEach(values func(kind, field string) []string) Set {
	has := map[string]bool{}
	for _, r := range s.all {
		if r.Each == "" {
			has[r.Key()] = true
		}
	}
	var out []Route
	for _, r := range s.all {
		if r.Each == "" {
			out = append(out, r)
			continue
		}
		kind, field, ok := SplitFieldPath(r.Each)
		if !ok || values == nil {
			continue
		}
		for _, v := range values(kind, field) {
			g := r.withValue(v)
			if has[g.Key()] {
				continue
			}
			has[g.Key()] = true
			out = append(out, g)
		}
	}
	return Set{all: out}
}

// withValue is the template r for one value: Each cleared and {{value}}
// replaced.
func (r Route) withValue(v string) Route {
	sub := func(s string) string { return strings.ReplaceAll(s, ValuePlaceholder, v) }
	g := r
	g.Each = ""
	g.Path, g.Name, g.Label = sub(r.Path), sub(r.Name), sub(r.Label)
	g.PageTemplate, g.FocusRef, g.When = sub(r.PageTemplate), sub(r.FocusRef), sub(r.When)
	g.Description, g.Notes, g.Count, g.MenuKey = sub(r.Description), sub(r.Notes), sub(r.Count), sub(r.MenuKey)
	if r.PageParams != nil {
		g.PageParams = maps.Clone(r.PageParams)
		for k, val := range g.PageParams {
			g.PageParams[k] = sub(val)
		}
	}
	return g
}
