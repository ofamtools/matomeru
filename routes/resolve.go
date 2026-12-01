package routes

import (
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/expr"
)

// ShowName is the route every fallback chain ends at.
const ShowName = "show"

// ArchivedName is the route the archived fallback tries first.
const ArchivedName = "archived"

// RecordFacts derives a record's facts from its schema alone (no kind
// checks): archived, starred, kind, has.<field> for every field (true when
// set), hasProject, rel.<relKind> (how many active records the subject
// relates to by that relation kind), the primary status field's value (under
// its own name and as status) and settings, nested by their dotted keys.
func RecordFacts(schema data.Schema, subj Subject) map[string]any {
	rec, projectID := subj.Rec, subj.ProjectID
	has := map[string]any{}
	for _, f := range schema.Fields {
		has[f.Name] = false
	}
	for name, v := range rec.MergedFields() {
		has[name] = isSet(v)
	}
	facts := map[string]any{
		"archived":            rec.IsArchived(),
		"starred":             rec.IsStarred(),
		"kind":                rec.Kind,
		"id":                  rec.ID,
		"has":                 has,
		"hasProject":          projectID != "",
		"projectId":           projectID,
		"projectFocusRefused": subj.ProjectFocusRefused,
		"rel":                 subj.relCounts(),
		"settings":            Nest(subj.Settings),
	}
	if field, _, ok := schema.PrimaryStatusField(); ok {
		facts[field] = rec.Text(field)
		facts["status"] = rec.Text(field)
	}
	return facts
}

func isSet(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(x) != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// Nest turns dotted keys ("routes.jumpStatusLine") into nested maps, so a
// guard reads settings.routes.jumpStatusLine. A key that would replace a
// nested map with a scalar (or the reverse) keeps the nested map.
func Nest(flat map[string]any) map[string]any {
	out := map[string]any{}
	for _, key := range slices.Sorted(maps.Keys(flat)) {
		nestOne(out, strings.Split(key, "."), flat[key])
	}
	return out
}

func nestOne(into map[string]any, path []string, v any) {
	cur := into
	for _, seg := range path[:len(path)-1] {
		next, ok := cur[seg].(map[string]any)
		if !ok {
			if _, taken := cur[seg]; taken {
				return
			}
			next = map[string]any{}
			cur[seg] = next
		}
		cur = next
	}
	last := path[len(path)-1]
	if _, isMap := cur[last].(map[string]any); !isMap {
		cur[last] = v
	}
}

// Env is the environment a route's when guard is evaluated in: facts.* and
// settings.* (the same names the bindings when language uses).
func Env(facts map[string]any) map[string]any {
	return map[string]any{"facts": facts, "settings": facts["settings"]}
}

// Guard evaluates a when expression. An empty guard holds; one that does not
// parse fails (the picker shows it, the chain moves on).
func Guard(when string, facts map[string]any) (bool, error) {
	if strings.TrimSpace(when) == "" {
		return true, nil
	}
	e, err := expr.Parse(when)
	if err != nil {
		return false, err
	}
	return e.Eval(Env(facts)), nil
}

// Step is one route tried while resolving, and why it was or was not taken.
type Step struct {
	Name    string // the name in the chain
	Route   Route  // the route it named (zero when Missing)
	Missing bool   // no route has that name for the kind
	Passed  bool   // its guard held
	Err     string // its guard did not parse
}

// Resolution is the route chosen and every route tried on the way.
type Resolution struct {
	Route  Route
	OK     bool   // a route was found (false only when the set has no show route)
	Start  string // the route the chain started at
	Trail  []Step
	Forced bool // no guard in the chain held: Route is the last route tried
}

// Lookup finds the route named name (by name or path) among routes, a kind's
// own route before an AnyKind one.
func Lookup(routes []Route, name string) (Route, bool) {
	for _, own := range []bool{true, false} {
		for _, r := range routes {
			if (r.SubjectKind != AnyKind) == own && r.Matches(name) {
				return r, true
			}
		}
	}
	return Route{}, false
}

// ActDefaultName is the route a record opens at when a surface acts on it
// (Needs Me, the Queue's J, a record card): the kind's own actDefault route,
// else an AnyKind one, else "" (the kind's default route, as @ opens).
func ActDefaultName(routes []Route) string {
	for _, own := range []bool{true, false} {
		for _, r := range routes {
			if r.ActDefault && (r.SubjectKind != AnyKind) == own {
				return r.Name
			}
		}
	}
	return ""
}

// DefaultName is the route a jump starts at: the override (the
// routes.default.<kind> setting), else the kind's own isDefault route, else
// an AnyKind isDefault route, else show.
func DefaultName(routes []Route, override string) string {
	if override != "" {
		return override
	}
	for _, own := range []bool{true, false} {
		for _, r := range routes {
			if r.IsDefault && (r.SubjectKind != AnyKind) == own {
				return r.Name
			}
		}
	}
	return ShowName
}

// Chain is the ordered route names tried from start: start, its declared
// fallback, and show. With archivedFallback on, a start route that declares
// no fallback tries archived first when the record is archived.
func Chain(routes []Route, start string, facts map[string]any, archivedFallback bool) []string {
	chain := []string{start}
	if r, ok := Lookup(routes, start); ok {
		chain = append(chain, r.Fallback...)
		if len(r.Fallback) == 0 && archivedFallback && facts["archived"] == true {
			chain = append(chain, ArchivedName)
		}
	}
	chain = append(chain, ShowName)
	var out []string
	for _, name := range chain {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// Resolve picks the route a record opens at: wantName when given, else the
// default, then the fallback chain, ending at show. It never refuses: when
// no guard holds it returns the last route found, marked Forced.
func Resolve(routes []Route, facts map[string]any, wantName, defaultOverride string, archivedFallback bool) Resolution {
	start := wantName
	if start == "" {
		start = DefaultName(routes, defaultOverride)
	}
	res := Resolution{Start: start}
	for _, name := range Chain(routes, start, facts, archivedFallback) {
		step := tryRoute(routes, name, facts)
		res.Trail = append(res.Trail, step)
		if step.Missing {
			continue
		}
		res.Route, res.OK = step.Route, true
		if step.Passed {
			return res
		}
	}
	res.Forced = res.OK
	return res
}

func tryRoute(routes []Route, name string, facts map[string]any) Step {
	r, ok := Lookup(routes, name)
	if !ok {
		return Step{Name: name, Missing: true}
	}
	passed, err := Guard(r.When, facts)
	step := Step{Name: name, Route: r, Passed: passed}
	if err != nil {
		step.Err = err.Error()
	}
	return step
}

// Skipped lists the routes tried before the chosen one whose guard failed
// or that do not exist, as "name (needs when)" for a status line.
func (res Resolution) Skipped() []string {
	var out []string
	for _, st := range res.Trail {
		switch {
		case st.Passed:
			return out
		case st.Missing:
			out = append(out, st.Name+" (no such route)")
		case st.Route.Path == res.Route.Path && res.Forced:
			return out
		default:
			out = append(out, st.Route.Name+" (needs "+st.Route.When+")")
		}
	}
	return out
}
