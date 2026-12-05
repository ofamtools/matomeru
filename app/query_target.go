package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/query"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/palette"
)

// Query targets: the list-like components a Zero-Field query (filter, sort,
// group) can act on. A component is one when it is a registered table, or a
// record tree built through the tree builders (which register it with its
// noun and records). The verbs that act on one declare it as a required
// param whose SourceQuery is queryTargetSource; the dispatcher fills it from
// context (focus first, then the nearest such component drawn), and only
// when nothing resolves does the generic missing-arguments form ask, offering
// the components drawn on this page.
//
// Workaround: plan "Search vs filter" lane Q5 replaces this registry with
// ochazuke's query trait (components declare `query`, facts.queryTarget comes
// from the library). Keep its shape (target id, kind, records) so Q5 can map
// it onto the trait.

const (
	// factQueryTarget is true when a query-capable component (a table or a
	// record tree) is focused or drawn on the page. The Zero-Field and field
	// pick key rows are guarded on it.
	factQueryTarget = "queryTarget"

	// queryTargetSource is the SourceQuery of a param whose value is a
	// query-capable component drawn on the current page.
	queryTargetSource = "component:query"

	// queryTargetParam is the param those verbs declare; queryTargetAlias
	// is its former name, still read (Keep actions).
	queryTargetParam = "target"
	queryTargetAlias = "table"
)

// queryTreeTarget is a record tree a query can act on: its noun ("" for a
// tree of several nouns), every record it holds before any filter (each
// answering its relations and root), each record's field values, the field
// set Zero-Field offers (defs) and as ochazuke query fields (lib)
// (query_tree_fields.go). A sourced tree's rows are already a query's
// matches in its order (a bound tree with a query, rich_view.go): the tree
// itself draws only the query's group levels, in placement (or the
// query.treeGroupPlacement settings).
type queryTreeTarget struct {
	kind      string
	records   []data.Record
	values    map[string]map[string]any
	defs      []data.QueryFieldDef
	lib       []query.FieldDef
	sourced   bool
	placement string
}

// noteQueryTree registers treeID as a query target over nodes (unfiltered).
func (a *App) noteQueryTree(treeID, kind string, nodes []data.TreeNode) {
	if kind == "" {
		return
	}
	a.setQueryTree(treeID, a.queryTreeFields(kind, data.TreeRecords(nodes)))
}

// setQueryTree registers treeID as the query target t.
func (a *App) setQueryTree(treeID string, t queryTreeTarget) {
	if a == nil || a.trees == nil || treeID == "" {
		return
	}
	if a.trees.queryTrees == nil {
		a.trees.queryTrees = map[string]queryTreeTarget{}
	}
	a.trees.queryTrees[treeID] = t
}

func (a *App) queryTree(id string) (queryTreeTarget, bool) {
	if a == nil || a.trees == nil {
		return queryTreeTarget{}, false
	}
	t, ok := a.trees.queryTrees[id]
	return t, ok
}

// isQueryComponent reports whether n, as drawn, is a query target.
func (a *App) isQueryComponent(n ui.ViewNode) bool {
	switch n.Kind {
	case ui.KindTable:
		return a.nav != nil && a.nav.tables[n.ID] != nil
	case ui.KindTree:
		_, ok := a.queryTree(n.ID)
		return ok
	}
	return false
}

// isQueryTargetID reports whether id names a query target, drawn or not.
func (a *App) isQueryTargetID(s core.State, id string) bool {
	if id == "" || a.nav == nil {
		return false
	}
	if _, ok := a.queryTree(id); ok {
		return true
	}
	return a.nav.tables[id] != nil || a.lazyListTable(s, id)
}

// queryTargetChoices are the query targets drawn on the page, in drawing
// order.
func (a *App) queryTargetChoices(s core.State) []string {
	a.View(s) // keeps viewMemo.Page current for this state
	var out []string
	var walk func(ui.ViewNode)
	walk = func(n ui.ViewNode) {
		if n.ID != "" && a.isQueryComponent(n) && !slices.Contains(out, n.ID) {
			out = append(out, n.ID)
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(a.viewMemo.Page)
	return out
}

// contextQueryTarget fills a query target from context: the focused
// component when it is one, else the nearest one drawn around the focus
// (the innermost ancestor of the focus that draws one), else none.
func (a *App) contextQueryTarget(s core.State) string {
	if id := a.focusedListID(s); a.isQueryTargetID(s, id) {
		return id
	}
	a.View(s)
	return nearestDrawnID(a.viewMemo.Page, s.ActiveFrame().FocusID, a.isQueryComponent)
}

// nearestDrawnID returns the first node accept takes inside the innermost
// ancestor of focusID that holds one, or the first on the page when focusID
// is not drawn.
func nearestDrawnID(root ui.ViewNode, focusID string, accept func(ui.ViewNode) bool) string {
	path := pathTo(root, focusID)
	for i := len(path) - 1; i >= 0; i-- {
		if id := firstDrawnID(path[i], accept); id != "" {
			return id
		}
	}
	return firstDrawnID(root, accept)
}

// pathTo is the chain of nodes from root down to the node with id, or nil.
func pathTo(root ui.ViewNode, id string) []ui.ViewNode {
	if id == "" {
		return nil
	}
	if root.ID == id {
		return []ui.ViewNode{root}
	}
	for _, ch := range root.Children {
		if p := pathTo(ch, id); p != nil {
			return append([]ui.ViewNode{root}, p...)
		}
	}
	return nil
}

// queryTargetFact reports factQueryTarget without building the view (it
// runs while the view is built): the focus is a target, or the last build
// drew one.
func (a *App) queryTargetFact(s core.State) bool {
	if a.nav == nil {
		return false
	}
	return a.isQueryTargetID(s, a.focusedListID(s)) || a.viewMemo.PageQueryID != ""
}

// queryTargetArg is the target a command names: target, or its alias table.
func queryTargetArg(c core.Command) string {
	if id := strings.TrimSpace(data.Text(c.Args[queryTargetParam])); id != "" {
		return id
	}
	return strings.TrimSpace(data.Text(c.Args[queryTargetAlias]))
}

// paramSource gives a SourceQuery's choices on the current page and the
// value context fills it with.
type paramSource struct {
	choices func(a *App, s core.State) []string
	fill    func(a *App, s core.State) string
}

// paramSources maps a param's SourceQuery to how the app resolves it. A
// param declares its source; the dispatcher never names a verb.
var paramSources = map[string]paramSource{
	queryTargetSource: {
		choices: (*App).queryTargetChoices,
		fill:    (*App).contextQueryTarget,
	},
}

// fillContextArgs fills every empty param that declares a known source from
// context (an alias argument counts as given), returning the command to run.
func (a *App) fillContextArgs(s core.State, c core.Command) core.Command {
	spec, ok := a.lookupCommandSpec(c.ID)
	if !ok {
		return c
	}
	for _, p := range spec.Params {
		src, known := paramSources[p.SourceQuery]
		if !known {
			continue
		}
		if v, set := c.Args[p.Name]; set && !isEmptyParamValue(p, v) {
			continue
		}
		val := ""
		if p.SourceQuery == queryTargetSource {
			val = queryTargetArg(c)
		}
		if val == "" {
			val = src.fill(a, s)
		}
		if val == "" {
			continue
		}
		args := maps.Clone(c.Args)
		if args == nil {
			args = map[string]any{}
		}
		args[p.Name] = val
		c.Args = args
	}
	return c
}

// resolveSourcedArgs fills c's sourced params from context and, for a
// non-interactive caller whose required ones are still empty, swaps fn for
// the structured missing-arguments answer. A command with an over argument
// runs fn once per record it names (withOverArg).
func (a *App) resolveSourcedArgs(s core.State, c core.Command, fn core.Handler) (core.Command, core.Handler) {
	c = a.pinOverSelection(s, c)
	fn = a.withOverArg(c, fn)
	c = a.fillContextArgs(s, c)
	if missing := a.missingSourcedArgs(s, c); missing != nil && !isInteractiveDispatch(c) {
		return c, missingArgsAnswer(a, missing)
	}
	return c, fn
}

// MissingArg is one required param no context could fill, with the values
// it can take here.
type MissingArg struct {
	Name    string   `json:"name"`
	Choices []string `json:"choices"`
}

// MissingArgsError is the answer a non-interactive caller (MCP, CLI) gets
// for a command whose required params nothing resolved: the params and
// their choices, instead of a silent no-op.
type MissingArgsError struct {
	Command string       `json:"command"`
	Missing []MissingArg `json:"missing"`
}

func (e *MissingArgsError) Error() string {
	parts := make([]string, 0, len(e.Missing))
	for _, m := range e.Missing {
		choices := "none on this page"
		if len(m.Choices) > 0 {
			choices = strings.Join(m.Choices, ", ")
		}
		parts = append(parts, fmt.Sprintf("missing %s, choices: %s", m.Name, choices))
	}
	return strings.Join(parts, "; ")
}

// missingSourcedArgs lists the required params with a known source that
// are still empty, each with its choices on this page.
func (a *App) missingSourcedArgs(s core.State, c core.Command) *MissingArgsError {
	spec, ok := a.lookupCommandSpec(c.ID)
	if !ok {
		return nil
	}
	var out *MissingArgsError
	for _, p := range missingRequiredParams(spec.Params, c.Args) {
		src, known := paramSources[p.SourceQuery]
		if !known {
			continue
		}
		if out == nil {
			out = &MissingArgsError{Command: c.ID}
		}
		out.Missing = append(out.Missing, MissingArg{Name: p.Name, Choices: src.choices(a, s)})
	}
	return out
}

// sourcedParamChoices gives a prompt's sourced params their choices on this
// page as an enum, the first preselected.
func (a *App) sourcedParamChoices(s core.State, specs []core.ParamSpec) []core.ParamSpec {
	out := slices.Clone(specs)
	for i := range out {
		src, known := paramSources[out[i].SourceQuery]
		if !known || len(out[i].Enum) > 0 {
			continue
		}
		out[i].Enum = src.choices(a, s)
		if len(out[i].Enum) > 0 {
			out[i].Default = out[i].Enum[0]
		}
	}
	return out
}

// withSourcedParams gives every entry's sourced params (paramSources) their
// choices on this page and their context value as the default, so an
// argument form opens with the target already filled and its choices
// listed. Each source is resolved once.
func (a *App) withSourcedParams(s core.State, entries []palette.Entry) []palette.Entry {
	type resolved struct {
		choices []string
		value   string
	}
	cache := map[string]*resolved{}
	for i := range entries {
		for j, p := range entries[i].Spec.Params {
			src, known := paramSources[p.SourceQuery]
			if !known {
				continue
			}
			r := cache[p.SourceQuery]
			if r == nil {
				r = &resolved{choices: src.choices(a, s), value: src.fill(a, s)}
				cache[p.SourceQuery] = r
			}
			p.Enum = r.choices
			if r.value != "" && !slices.Contains(p.Enum, r.value) {
				p.Enum = append([]string{r.value}, p.Enum...)
			}
			if r.value != "" {
				p.Default = r.value
			} else if len(p.Enum) == 0 {
				p.Description += " · none on this page"
			}
			entries[i].Spec.Params[j] = p
		}
	}
	return entries
}
