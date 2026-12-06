package rendering

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

// htmlTags maps a ViewNode kind to the semantic element that wraps it. A kind
// with no entry is wrapped in htmlDefaultTag.
var htmlTags = map[string]string{
	ui.KindPanel:    "section",
	ui.KindCard:     "article",
	ui.KindOverlay:  "dialog",
	ui.KindTabs:     "nav",
	ui.KindTable:    "figure",
	ui.KindTree:     "nav",
	ui.KindPicker:   "menu",
	ui.KindForm:     "form",
	ui.KindInput:    "label",
	ui.KindMarkdown: "article",
}

const htmlDefaultTag = "div"

// htmlPayload writes the content one prop carries. Payloads are tried in
// order on every node, whatever its kind: a prop that is present is drawn.
type htmlPayload struct {
	prop  string
	write func(w *htmlWriter, props map[string]any, value any)
}

var htmlPayloads = []htmlPayload{
	{"text", writeParagraphs},
	{"markdown", writeMarkdown},
	{"value", writeValue},
	{"rows", writeTable},
	{"nodes", writeTreeNodes},
	{"items", writeItems},
	{"lines", writeLines},
	{"ansi", writeANSI},
}

type htmlAttr struct{ name, value string }

type htmlWriter struct {
	b       strings.Builder
	depth   int
	focusID string
	layout  values.Layout
}

func paintHTML(p Painted) ([]byte, error) {
	w := &htmlWriter{focusID: p.Tree.FocusID(), layout: p.Layout}
	w.line("<!DOCTYPE html>")
	w.open("html")
	w.open("head")
	w.line(`<meta charset="utf-8">`)
	w.leaf("title", p.Tree.Root().Title)
	w.close("head")
	w.open("body",
		htmlAttr{"data-theme", p.Theme.Name},
		htmlAttr{"data-focus", p.Tree.FocusID()},
		htmlAttr{"data-size", fmt.Sprintf("%dx%d", p.Size.Width, p.Size.Height)})
	if err := w.node(p.Tree.Root()); err != nil {
		return nil, err
	}
	if !treeHasNodeID(p.Tree.Root(), "toasts") {
		w.toasts(p.Tree.Screen().Notifications())
	}
	w.close("body")
	w.close("html")
	return []byte(strings.TrimRight(w.b.String(), "\n")), nil
}

func (w *htmlWriter) line(s string) {
	w.b.WriteString(strings.Repeat("  ", w.depth))
	w.b.WriteString(s)
	w.b.WriteByte('\n')
}

func startTag(tag string, attrs []htmlAttr) string {
	var b strings.Builder
	b.WriteString("<" + tag)
	for _, a := range attrs {
		if a.value != "" {
			b.WriteString(" " + a.name + `="` + html.EscapeString(a.value) + `"`)
		}
	}
	b.WriteString(">")
	return b.String()
}

func (w *htmlWriter) open(tag string, attrs ...htmlAttr) {
	w.line(startTag(tag, attrs))
	w.depth++
}

func (w *htmlWriter) close(tag string) {
	w.depth--
	w.line("</" + tag + ">")
}

func (w *htmlWriter) leaf(tag, text string, attrs ...htmlAttr) {
	w.line(startTag(tag, attrs) + html.EscapeString(text) + "</" + tag + ">")
}

func (w *htmlWriter) node(n ui.ViewNode) error {
	props, err := plainProps(n.Props)
	if err != nil {
		return fmt.Errorf("node %q props: %w", n.ID, err)
	}
	tag, ok := htmlTags[n.Kind]
	if !ok {
		tag = htmlDefaultTag
	}
	w.open(tag, w.nodeAttrs(n)...)
	w.header(n)
	for _, payload := range htmlPayloads {
		if value, ok := props[payload.prop]; ok {
			payload.write(w, props, value)
		}
	}
	for _, child := range n.Children {
		if err := w.node(child); err != nil {
			return err
		}
	}
	w.close(tag)
	return nil
}

func (w *htmlWriter) nodeAttrs(n ui.ViewNode) []htmlAttr {
	attrs := []htmlAttr{
		{"id", n.ID},
		{"data-kind", n.Kind},
		{"data-scope", n.Scope},
		{"data-tone", n.Tone},
		{"data-traits", strings.Join(n.Traits, " ")},
	}
	if n.ID != "" && n.ID == w.focusID {
		attrs = append(attrs, htmlAttr{"data-focused", "true"})
	}
	if n.Focusable {
		attrs = append(attrs, htmlAttr{"tabindex", "0"})
	}
	if n.Unread {
		attrs = append(attrs, htmlAttr{"data-unread", "true"})
	}
	if n.Kind == ui.KindOverlay {
		attrs = append(attrs, htmlAttr{"open", "open"})
	}
	if r, ok := w.layout.RectOf(n.ID); ok {
		attrs = append(attrs, htmlAttr{"data-rect", fmt.Sprintf("%d,%d,%d,%d", r.X, r.Y, r.W, r.H)})
	}
	return attrs
}

func (w *htmlWriter) header(n ui.ViewNode) {
	if n.Title == "" && len(n.Badges) == 0 && len(n.Actions) == 0 {
		return
	}
	w.open("header")
	if n.Title != "" {
		w.leaf("h2", n.Title)
	}
	for _, badge := range n.Badges {
		w.leaf("span", badge.Text, htmlAttr{"class", "badge"}, htmlAttr{"data-tone", badge.Tone})
	}
	for _, action := range n.Actions {
		w.leaf("kbd", action.Label, htmlAttr{"data-key", action.Key}, htmlAttr{"data-command", action.Command})
	}
	w.close("header")
}

func (w *htmlWriter) toasts(toasts []values.Toast) {
	if len(toasts) == 0 {
		return
	}
	w.open("aside", htmlAttr{"data-kind", "toasts"})
	for _, toast := range toasts {
		w.leaf("output", toast.Message, htmlAttr{"role", "status"}, htmlAttr{"data-tone", toast.Tone})
	}
	w.close("aside")
}

func treeHasNodeID(n ui.ViewNode, id string) bool {
	if n.ID == id {
		return true
	}
	for _, child := range n.Children {
		if treeHasNodeID(child, id) {
			return true
		}
	}
	return false
}

func writeParagraphs(w *htmlWriter, _ map[string]any, value any) {
	for _, line := range strings.Split(labelOf(value), "\n") {
		w.leaf("p", line)
	}
}

func writeMarkdown(w *htmlWriter, _ map[string]any, value any) {
	w.leaf("pre", labelOf(value), htmlAttr{"data-format", "markdown"})
}

func writeValue(w *htmlWriter, _ map[string]any, value any) {
	w.leaf("output", labelOf(value))
}

func writeLines(w *htmlWriter, _ map[string]any, value any) {
	lines := make([]string, 0, len(listOf(value)))
	for _, line := range listOf(value) {
		lines = append(lines, labelOf(line))
	}
	w.leaf("pre", strings.Join(lines, "\n"))
}

func writeANSI(w *htmlWriter, _ map[string]any, value any) {
	w.leaf("pre", StripEscapes(labelOf(value)))
}

func writeItems(w *htmlWriter, _ map[string]any, value any) {
	w.open("ul")
	for _, item := range listOf(value) {
		w.leaf("li", labelOf(item))
	}
	w.close("ul")
}

func writeTreeNodes(w *htmlWriter, props map[string]any, value any) {
	nodes := listOf(value)
	if len(nodes) == 0 {
		return
	}
	w.open("ul")
	for _, node := range nodes {
		m, _ := node.(map[string]any)
		children := listOf(m["children"])
		if len(children) == 0 {
			w.leaf("li", labelOf(node))
			continue
		}
		w.open("li")
		w.leaf("span", labelOf(node))
		writeTreeNodes(w, props, children)
		w.close("li")
	}
	w.close("ul")
}

func writeTable(w *htmlWriter, props map[string]any, value any) {
	columns := listOf(props["columns"])
	w.open("table")
	if len(columns) > 0 {
		w.open("thead")
		w.open("tr")
		for _, col := range columns {
			w.leaf("th", labelOf(col), htmlAttr{"scope", "col"})
		}
		w.close("tr")
		w.close("thead")
	}
	w.open("tbody")
	for _, row := range listOf(value) {
		w.open("tr")
		for _, cell := range rowCells(row, columns) {
			w.leaf("td", labelOf(cell))
		}
		w.close("tr")
	}
	w.close("tbody")
	w.close("table")
}

// rowCells returns a row's cells: the row itself when it is a list, its
// "cells" list when it has one, else its value under each column's key.
func rowCells(row any, columns []any) []any {
	m, isMap := row.(map[string]any)
	if !isMap {
		return listOf(row)
	}
	if cells, ok := m["cells"]; ok {
		return listOf(cells)
	}
	cells := make([]any, len(columns))
	for i, col := range columns {
		cells[i] = m[keyOf(col)]
	}
	return cells
}

var (
	labelKeys = []string{"label", "title", "text", "name", "key", "value"}
	keyKeys   = []string{"key", "name", "title", "label"}
)

// labelOf is the display text of a prop value: a string as is, a map by its
// first label-like key, anything else in its default format.
func labelOf(v any) string { return describe(v, labelKeys) }

// keyOf is the lookup key of a column: a string as is, a map by its first key-like key.
func keyOf(v any) string { return describe(v, keyKeys) }

func describe(v any, keys []string) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case map[string]any:
		for _, k := range keys {
			if val, ok := x[k]; ok {
				return describe(val, keys)
			}
		}
		return ""
	}
	return fmt.Sprint(v)
}

func listOf(v any) []any {
	list, _ := v.([]any)
	return list
}

// plainProps returns props as plain JSON values (maps, lists, strings,
// numbers, bools), so typed prop values read the same as decoded ones.
func plainProps(props map[string]any) (map[string]any, error) {
	if len(props) == 0 {
		return nil, nil
	}
	data, err := json.Marshal(props)
	if err != nil {
		return nil, err
	}
	var plain map[string]any
	if err := json.Unmarshal(data, &plain); err != nil {
		return nil, err
	}
	return plain, nil
}
