package config

import (
	"encoding/json"
	"regexp"
	"strings"

	"ofam.dev/ochazuke/ui"
)

var (
	patternVarRe  = regexp.MustCompile(`\{([A-Za-z][A-Za-z0-9_.]*)\}`)
	templateVarRe = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)
)

// MatchRoute matches a page route against the template's route patterns, in
// order: the first pattern that matches gives its route and the variables
// its {name} segments bind (each binds one or more characters).
func (p PageDefinition) MatchRoute(route string) (PageRoute, map[string]string, bool) {
	for _, r := range p.Routes {
		if vars, ok := matchPattern(r.Pattern, route); ok {
			return r, vars, true
		}
	}
	return PageRoute{}, nil, false
}

func matchPattern(pattern, route string) (map[string]string, bool) {
	var b strings.Builder
	var names []string
	last := 0
	for _, m := range patternVarRe.FindAllStringSubmatchIndex(pattern, -1) {
		b.WriteString(regexp.QuoteMeta(pattern[last:m[0]]))
		b.WriteString("(.+)")
		names = append(names, pattern[m[2]:m[3]])
		last = m[1]
	}
	b.WriteString(regexp.QuoteMeta(pattern[last:]))
	re, err := regexp.Compile("^" + b.String() + "$")
	if err != nil {
		return nil, false
	}
	m := re.FindStringSubmatch(route)
	if m == nil {
		return nil, false
	}
	vars := make(map[string]string, len(names))
	for i, name := range names {
		vars[name] = m[i+1]
	}
	return vars, true
}

// Instantiate expands a template page for one route: every {{name}} in its
// title and page tree is replaced by vars[name] (an unknown name expands to
// nothing), the title is the route's own title when it has one, and the
// instance is an app page whose slug is the route.
func (p PageDefinition) Instantiate(route string, r PageRoute, vars map[string]string) (PageDefinition, error) {
	out := p
	out.Routes, out.PageKind, out.Slug, out.ID = nil, AppPageKind, route, route
	if r.Title != "" {
		out.Title = r.Title
	}
	out.Title = ExpandTemplate(out.Title, vars)
	raw, err := json.Marshal(p.Root)
	if err != nil {
		return out, err
	}
	expanded := templateVarRe.ReplaceAllStringFunc(string(raw), func(m string) string {
		value, _ := json.Marshal(vars[strings.TrimSpace(templateVarRe.FindStringSubmatch(m)[1])])
		return strings.Trim(string(value), `"`)
	})
	var root ui.ViewNode
	if err := json.Unmarshal([]byte(expanded), &root); err != nil {
		return out, err
	}
	out.Root = root
	return out, out.Validate()
}

// ExpandTemplate replaces every {{name}} in text by vars[name].
func ExpandTemplate(text string, vars map[string]string) string {
	return templateVarRe.ReplaceAllStringFunc(text, func(m string) string {
		return vars[strings.TrimSpace(templateVarRe.FindStringSubmatch(m)[1])]
	})
}
