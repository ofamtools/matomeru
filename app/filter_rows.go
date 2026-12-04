package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/query"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/markdown"
)

// rowMatcher is the "/" line over rows the app narrows itself (ui.page
// tables, trees and markdown, the project nav): the same row query every
// ochazuke list runs (query.CompileRowQuery), so free text, field clauses
// ("status:open", "!draft", "a|b") and the match mode mean the same on
// every surface. It compiles once per set of field names.
type rowMatcher struct {
	line     string
	mode     traits.MatchMode
	compiled map[string]query.RowQuery
}

// jobsQuery compiles the Jobs list's "/" line through the row query every
// list shares, over the jobs rows' field names.
func jobsQuery(line string, mode traits.MatchMode) query.RowQuery {
	defs := make([]query.FieldDef, len(views.JobFieldNames))
	for i, name := range views.JobFieldNames {
		defs[i] = query.FieldDef{Name: name}
	}
	return query.CompileRowQuery(line, mode, "", defs)
}

func newRowMatcher(line string, mode traits.MatchMode) *rowMatcher {
	return &rowMatcher{line: line, mode: mode, compiled: map[string]query.RowQuery{}}
}

// keep reports whether a row with fields (drawn or not) and drawn texts
// passes the line.
func (m *rowMatcher) keep(fields map[string]any, texts ...string) bool {
	names := slices.Sorted(maps.Keys(fields))
	key := strings.Join(names, "\x00")
	q, ok := m.compiled[key]
	if !ok {
		defs := query.RowFieldDefs(m.line, nil, func(yield func(traits.RowSubject) bool) { yield(traits.RowSubject{Fields: fields}) })
		q = query.CompileRowQuery(m.line, m.mode, "", defs)
		m.compiled[key] = q
	}
	return q.Match(traits.RowSubject{Fields: fields, Texts: texts})
}

// keepPairs is keep over alternating name, value pairs: blank values are
// left out; every value is drawn text.
func (m *rowMatcher) keepPairs(pairs ...string) bool {
	fields := map[string]any{}
	var texts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		if v := strings.TrimSpace(pairs[i+1]); v != "" {
			fields[pairs[i]] = v
			texts = append(texts, v)
		}
	}
	return m.keep(fields, texts...)
}

func applyDynamicFilterToNode(n *ui.ViewNode, line string, mode traits.MatchMode) {
	if n.Facts == nil {
		n.Facts = map[string]any{}
	}
	n.Facts["hasFilter"] = true
	n.Facts["filterQuery"] = line
	if n.Kind == ui.KindPanel {
		n.Badges = append(slices.Clone(n.Badges), ui.Badge{Text: "/" + line, Tone: "accent"})
	}
	filterDynamicNodeContent(n, newRowMatcher(line, mode))
}

func filterDynamicNodeContent(n *ui.ViewNode, rm *rowMatcher) bool {
	if matched, handled := filterDynamicLeafKind(n, rm, true); handled {
		return matched
	}
	if len(n.Children) > 0 {
		var kept []ui.ViewNode
		for i := range n.Children {
			ch := n.Children[i]
			if filterDynamicSubtree(&ch, rm) {
				kept = append(kept, ch)
			}
		}
		if len(kept) == 0 {
			kept = []ui.ViewNode{{
				ID:        n.ID + ".filter.empty",
				Kind:      ui.KindText,
				Scope:     n.Scope,
				Focusable: true,
				Tone:      "muted",
				Props:     map[string]any{"text": " No matches."},
				Facts:     map[string]any{"empty": true, "hasFilter": true},
			}}
		}
		n.Children = kept
		return true
	}
	return keepViewNode(*n, rm)
}

func filterDynamicLeafKind(n *ui.ViewNode, rm *rowMatcher, fallbackEmpty bool) (bool, bool) {
	switch n.Kind {
	case ui.KindTable:
		return filterDynamicTableProps(n, rm) > 0, true
	case ui.KindTree:
		return filterDynamicTreeProps(n, rm) > 0, true
	case ui.KindMarkdown:
		md, ok := n.Props["markdown"].(string)
		if !ok {
			return false, false
		}
		filtered, matched, _ := markdown.FilterLines(md, rm.line, rm.mode)
		if matched {
			n.Props["markdown"] = filtered
		} else if fallbackEmpty {
			n.Props["markdown"] = "_No matches._"
		}
		return matched, true
	}
	return false, false
}

func filterDynamicSubtree(n *ui.ViewNode, rm *rowMatcher) bool {
	if matched, handled := filterDynamicLeafKind(n, rm, false); handled {
		return matched
	}
	if len(n.Children) > 0 {
		var kept []ui.ViewNode
		for i := range n.Children {
			ch := n.Children[i]
			if filterDynamicSubtree(&ch, rm) {
				kept = append(kept, ch)
			}
		}
		if len(kept) > 0 {
			n.Children = kept
			return true
		}
	}
	return keepViewNode(*n, rm)
}

// keepViewNode matches a node's title, badges and text props.
func keepViewNode(n ui.ViewNode, rm *rowMatcher) bool {
	pairs := []string{"title", n.Title}
	for _, b := range n.Badges {
		pairs = append(pairs, "badge", b.Text)
	}
	for _, k := range []string{"text", "summary", "label", "subtitle", "markdown"} {
		if s, ok := n.Props[k].(string); ok {
			pairs = append(pairs, k, s)
		}
	}
	return rm.keepPairs(pairs...)
}

func dynamicTableColKeys(props map[string]any) []string {
	raw, ok := props["columns"].([]any)
	if !ok {
		return nil
	}
	keys := make([]string, len(raw))
	for i, c := range raw {
		switch x := c.(type) {
		case map[string]any:
			for _, f := range []string{"key", "title", "label", "name"} {
				if s, ok := x[f].(string); ok && s != "" {
					keys[i] = strings.ToLower(s)
					break
				}
			}
		case string:
			keys[i] = strings.ToLower(x)
		}
	}
	return keys
}

// dynamicRowFields are a ui.page table row's cells by column key (or
// position) and their drawn text.
func dynamicRowFields(row any, colKeys []string) (map[string]any, []string) {
	if m, ok := row.(map[string]any); ok {
		if _, hasCells := m["cells"].([]any); !hasCells {
			var texts []string
			for _, k := range slices.Sorted(maps.Keys(m)) {
				texts = append(texts, fmt.Sprint(m[k]))
			}
			return maps.Clone(m), texts
		}
	}
	cells, ok := dynamicRowCells(row)
	if !ok {
		return nil, []string{fmt.Sprint(row)}
	}
	return keyedCells(cells, colKeys)
}

// dynamicRowCells are the cells of a ui.page table row in any of its
// shapes, and whether row has that shape.
func dynamicRowCells(row any) ([]any, bool) {
	switch r := row.(type) {
	case ui.TableRowSpec:
		return r.Cells, true
	case *ui.TableRowSpec:
		if r == nil {
			return nil, true
		}
		return r.Cells, true
	case []any:
		return r, true
	case []string:
		cells := make([]any, len(r))
		for i, s := range r {
			cells[i] = s
		}
		return cells, true
	case map[string]any:
		cells, ok := r["cells"].([]any)
		return cells, ok
	}
	return nil, false
}

// keyedCells names each non-empty cell by its column key and lists the
// cells' text.
func keyedCells(cells []any, colKeys []string) (map[string]any, []string) {
	fields := map[string]any{}
	texts := make([]string, 0, len(cells))
	for i, v := range cells {
		s := strings.TrimSpace(fmt.Sprint(v))
		if s == "" || s == "<nil>" {
			continue
		}
		texts = append(texts, s)
		if i < len(colKeys) && colKeys[i] != "" {
			fields[colKeys[i]] = s
		}
	}
	return fields, texts
}

func filterMatchingSlice[T any](rows []T, colKeys []string, rm *rowMatcher) []T {
	out := make([]T, 0, len(rows))
	for _, r := range rows {
		if fields, texts := dynamicRowFields(r, colKeys); rm.keep(fields, texts...) {
			out = append(out, r)
		}
	}
	return out
}

func filterDynamicTableProps(n *ui.ViewNode, rm *rowMatcher) int {
	if n.Props == nil {
		return 0
	}
	colKeys := dynamicTableColKeys(n.Props)
	keptCount := 0
	switch rows := n.Props["rows"].(type) {
	case []any:
		out := filterMatchingSlice(rows, colKeys, rm)
		n.Props["rows"], keptCount = out, len(out)
	case []ui.TableRowSpec:
		out := filterMatchingSlice(rows, colKeys, rm)
		n.Props["rows"], keptCount = out, len(out)
	case [][]string:
		out := filterMatchingSlice(rows, colKeys, rm)
		n.Props["rows"], keptCount = out, len(out)
	case [][]any:
		out := filterMatchingSlice(rows, colKeys, rm)
		n.Props["rows"], keptCount = out, len(out)
	}
	clampDynamicSelection(n, keptCount)
	return keptCount
}

func clampDynamicSelection(n *ui.ViewNode, keptCount int) {
	if sel, ok := n.Props["selected"].(int); ok {
		if keptCount == 0 {
			n.Props["selected"] = -1
		} else if sel >= keptCount {
			n.Props["selected"] = keptCount - 1
		}
	}
	if n.Facts != nil {
		n.Facts["rowCount"] = keptCount
	}
}

func filterDynamicTreeProps(n *ui.ViewNode, rm *rowMatcher) int {
	if n.Props == nil {
		return 0
	}
	if rawNodes, ok := n.Props["nodes"].([]any); ok {
		out := filterDynamicTreeMaps(rawNodes, rm)
		n.Props["nodes"] = out
		return len(out)
	}
	switch items := n.Props["items"].(type) {
	case []any:
		out := make([]any, 0, len(items))
		for _, it := range items {
			if rm.keep(nil, fmt.Sprint(it)) {
				out = append(out, it)
			}
		}
		n.Props["items"] = out
		return len(out)
	case []string:
		out := make([]string, 0, len(items))
		for _, it := range items {
			if rm.keep(nil, it) {
				out = append(out, it)
			}
		}
		n.Props["items"] = out
		return len(out)
	}
	return 0
}

func filterDynamicTreeMaps(nodes []any, rm *rowMatcher) []any {
	var out []any
	for _, raw := range nodes {
		m, ok := raw.(map[string]any)
		if !ok {
			if rm.keep(nil, fmt.Sprint(raw)) {
				out = append(out, raw)
			}
			continue
		}
		var visKids []any
		if kids, ok := m["children"].([]any); ok {
			visKids = filterDynamicTreeMaps(kids, rm)
		}
		if !keepTreeMap(m, rm) && len(visKids) == 0 {
			continue
		}
		cp := maps.Clone(m)
		if len(visKids) > 0 {
			cp["children"] = visKids
			cp["folded"] = false
		} else {
			delete(cp, "children")
		}
		out = append(out, cp)
	}
	return out
}

// keepTreeMap matches a ui.page tree node: its drawn label, title,
// subtitle, badge, id and text, and any other scalar field it carries.
func keepTreeMap(m map[string]any, rm *rowMatcher) bool {
	fields := map[string]any{}
	var texts []string
	for k, v := range m {
		switch v.(type) {
		case []any, map[string]any:
			continue
		}
		fields[k] = v
	}
	for _, k := range []string{"label", "title", "subtitle", "badge", "id", "text"} {
		if v, ok := m[k].(string); ok && v != "" {
			texts = append(texts, v)
		}
	}
	return rm.keep(fields, texts...)
}

// filterProjectNavItems filters Project Page left-nav sections and their
// nodes, keeping a section when its own label or key matches or any
// descendant does.
func filterProjectNavItems(items []views.ProjectNavSection, line string, mode traits.MatchMode) []views.ProjectNavSection {
	if strings.TrimSpace(line) == "" {
		return items
	}
	rm := newRowMatcher(line, mode)
	var out []views.ProjectNavSection
	for _, it := range items {
		visKids := filterProjectNavNodes(it.Children, rm)
		if !rm.keepPairs("section", it.Key, "label", it.Label, "group", it.Group, "badge", it.Badge) && len(visKids) == 0 {
			continue
		}
		cp := it
		if len(visKids) > 0 {
			cp.Children = visKids
			cp.Expanded = true
		}
		out = append(out, cp)
	}
	return out
}

func filterProjectNavNodes(nodes []views.ProjectNavNode, rm *rowMatcher) []views.ProjectNavNode {
	var out []views.ProjectNavNode
	for _, nd := range nodes {
		visKids := filterProjectNavNodes(nd.Children, rm)
		if !rm.keepPairs("section", nd.Section, "label", nd.Label, "badge", nd.Badge, "id", nd.ID) && len(visKids) == 0 {
			continue
		}
		cp := nd
		if len(visKids) > 0 {
			cp.Children = visKids
			cp.Expanded = true
		}
		out = append(out, cp)
	}
	return out
}
