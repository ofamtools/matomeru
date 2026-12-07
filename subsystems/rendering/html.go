package rendering

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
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
	write func(d *HTMLDocument, props map[string]any, value any)
}

func (p htmlPayload) writeIfPresent(doc *HTMLDocument, props map[string]any) {
	if value, ok := props[p.prop]; ok {
		p.write(doc, props, value)
	}
}

var htmlPayloads = []htmlPayload{
	{"text", (*HTMLDocument).writeParagraphs},
	{"markdown", (*HTMLDocument).writeMarkdown},
	{"value", (*HTMLDocument).writeValue},
	{"rows", (*HTMLDocument).writeTable},
	{"nodes", (*HTMLDocument).writeTreeNodes},
	{"items", (*HTMLDocument).writeItems},
	{"lines", (*HTMLDocument).writeLines},
	{"ansi", (*HTMLDocument).writeANSI},
}

type htmlAttr struct{ name, value string }

type htmlWriter struct {
	b     strings.Builder
	depth int
}

// HTMLDocument renders one painted tree as semantic HTML.
type HTMLDocument struct {
	w       htmlWriter
	painted Painted
}

// NewHTMLDocument prepares a semantic document for p.
func NewHTMLDocument(p Painted) *HTMLDocument {
	return &HTMLDocument{painted: p}
}

func paintHTML(p Painted) ([]byte, error) {
	return NewHTMLDocument(p).Render()
}

// Render writes the document around the tree and any fallback notifications.
func (d *HTMLDocument) Render() ([]byte, error) {
	return d.WriteShell(d.writeBody)
}

func (d *HTMLDocument) writeBody() error {
	tree := d.painted.Tree
	if err := d.WriteNode(tree.Root()); err != nil {
		return err
	}
	d.WriteFallbackToasts(tree)
	return nil
}

// WriteShell wraps the given body in a complete HTML document.
func (d *HTMLDocument) WriteShell(body func() error) ([]byte, error) {
	d.w = htmlWriter{}
	d.openShell()
	if err := body(); err != nil {
		return nil, err
	}
	d.w.close("body")
	d.w.close("html")
	return d.w.bytes(), nil
}

func (d *HTMLDocument) openShell() {
	p := d.painted
	d.w.line("<!DOCTYPE html>")
	d.w.open("html")
	d.w.open("head")
	d.w.line(`<meta charset="utf-8">`)
	d.w.leaf("title", p.Tree.Root().Title)
	d.w.close("head")
	d.w.open("body",
		htmlAttr{"data-theme", p.Theme.Name},
		htmlAttr{"data-focus", p.Tree.FocusID()},
		htmlAttr{"data-size", fmt.Sprintf("%dx%d", p.Size.Width, p.Size.Height)})
}

func (w *htmlWriter) bytes() []byte { return []byte(strings.TrimRight(w.b.String(), "\n")) }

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

// WriteNode renders a node, its own content and its children.
func (d *HTMLDocument) WriteNode(n ui.ViewNode) error {
	props, err := plainProps(n.Props)
	if err != nil {
		return fmt.Errorf("node %q props: %w", n.ID, err)
	}
	tag := tagFor(n.Kind)
	d.w.open(tag, d.nodeAttrs(n)...)
	defer d.w.close(tag)
	d.WriteHeader(n)
	d.WritePayloads(props)
	return d.writeChildren(n.Children)
}

func tagFor(kind string) string {
	if tag, ok := htmlTags[kind]; ok {
		return tag
	}
	return htmlDefaultTag
}

func (d *HTMLDocument) writeChildren(children []ui.ViewNode) error {
	for _, child := range children {
		if err := d.WriteNode(child); err != nil {
			return err
		}
	}
	return nil
}

// WritePayloads renders content for each property the node carries.
func (d *HTMLDocument) WritePayloads(props map[string]any) {
	for _, payload := range htmlPayloads {
		payload.writeIfPresent(d, props)
	}
}

func (d *HTMLDocument) nodeAttrs(n ui.ViewNode) []htmlAttr {
	return []htmlAttr{
		{"id", n.ID},
		{"data-kind", n.Kind},
		{"data-scope", n.Scope},
		{"data-tone", n.Tone},
		{"data-traits", strings.Join(n.Traits, " ")},
		attrWhen(n.ID != "" && n.ID == d.painted.Tree.FocusID(), "data-focused", "true"),
		attrWhen(n.Focusable, "tabindex", "0"),
		attrWhen(n.Unread, "data-unread", "true"),
		attrWhen(n.Kind == ui.KindOverlay, "open", "open"),
		d.rectAttr(n.ID),
	}
}

func attrWhen(cond bool, name, value string) htmlAttr {
	if cond {
		return htmlAttr{name, value}
	}
	return htmlAttr{}
}

func (d *HTMLDocument) rectAttr(id string) htmlAttr {
	if r, ok := d.painted.Layout.RectOf(id); ok {
		return htmlAttr{"data-rect", fmt.Sprintf("%d,%d,%d,%d", r.X, r.Y, r.W, r.H)}
	}
	return htmlAttr{}
}

// WriteHeader renders a node's title, badges and key hints if present.
func (d *HTMLDocument) WriteHeader(n ui.ViewNode) {
	if n.Title == "" && len(n.Badges) == 0 && len(n.Actions) == 0 {
		return
	}
	d.w.open("header")
	if n.Title != "" {
		d.w.leaf("h2", n.Title)
	}
	for _, badge := range n.Badges {
		d.w.leaf("span", badge.Text, htmlAttr{"class", "badge"}, htmlAttr{"data-tone", badge.Tone})
	}
	for _, action := range n.Actions {
		d.w.leaf("kbd", action.Label, htmlAttr{"data-key", action.Key}, htmlAttr{"data-command", action.Command})
	}
	d.w.close("header")
}

// WriteFallbackToasts renders screen notifications when the view tree has
// no notification node of its own.
func (d *HTMLDocument) WriteFallbackToasts(tree viewtree.ViewTree) {
	if !treeHasNodeID(tree.Root(), "toasts") {
		d.writeToasts(tree.Screen().Notifications())
	}
}

func (d *HTMLDocument) writeToasts(toasts []values.Toast) {
	if len(toasts) == 0 {
		return
	}
	d.w.open("aside", htmlAttr{"data-kind", "toasts"})
	for _, toast := range toasts {
		d.w.leaf("output", toast.Message, htmlAttr{"role", "status"}, htmlAttr{"data-tone", toast.Tone})
	}
	d.w.close("aside")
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

func (d *HTMLDocument) writeParagraphs(_ map[string]any, value any) {
	for _, line := range strings.Split(labelOf(value), "\n") {
		d.w.leaf("p", line)
	}
}

func (d *HTMLDocument) writeMarkdown(_ map[string]any, value any) {
	d.w.leaf("pre", labelOf(value), htmlAttr{"data-format", "markdown"})
}

func (d *HTMLDocument) writeValue(_ map[string]any, value any) {
	d.w.leaf("output", labelOf(value))
}

func (d *HTMLDocument) writeLines(_ map[string]any, value any) {
	lines := make([]string, 0, len(listOf(value)))
	for _, line := range listOf(value) {
		lines = append(lines, labelOf(line))
	}
	d.w.leaf("pre", strings.Join(lines, "\n"))
}

func (d *HTMLDocument) writeANSI(_ map[string]any, value any) {
	d.w.leaf("pre", StripEscapes(labelOf(value)))
}

func (d *HTMLDocument) writeItems(_ map[string]any, value any) {
	d.w.open("ul")
	for _, item := range listOf(value) {
		d.w.leaf("li", labelOf(item))
	}
	d.w.close("ul")
}

func (d *HTMLDocument) writeTreeNodes(_ map[string]any, value any) {
	d.WriteTree(listOf(value))
}

// WriteTree renders a nested list for tree nodes.
func (d *HTMLDocument) WriteTree(nodes []any) {
	if len(nodes) == 0 {
		return
	}
	d.w.open("ul")
	for _, node := range nodes {
		m, _ := node.(map[string]any)
		children := listOf(m["children"])
		expanded, hasExpansion := m["expanded"].(bool)
		if len(children) == 0 || (hasExpansion && !expanded) {
			d.w.leaf("li", labelOf(node))
			continue
		}
		d.w.open("li")
		d.w.leaf("span", labelOf(node))
		d.WriteTree(children)
		d.w.close("li")
	}
	d.w.close("ul")
}

func (d *HTMLDocument) writeTable(props map[string]any, value any) {
	d.WriteTable(listOf(props["columns"]), listOf(value))
}

// WriteTable renders column headings and cells for a table payload.
func (d *HTMLDocument) WriteTable(columns, rows []any) {
	d.w.open("table")
	d.writeTableHead(columns)
	d.writeTableBody(rows, columns)
	d.w.close("table")
}

func (d *HTMLDocument) writeTableHead(columns []any) {
	if len(columns) == 0 {
		return
	}
	d.w.open("thead")
	d.w.open("tr")
	for _, col := range columns {
		d.w.leaf("th", labelOf(col), htmlAttr{"scope", "col"})
	}
	d.w.close("tr")
	d.w.close("thead")
}

func (d *HTMLDocument) writeTableBody(rows, columns []any) {
	d.w.open("tbody")
	for _, row := range rows {
		d.w.open("tr")
		for _, cell := range rowCells(row, columns) {
			d.w.leaf("td", labelOf(cell))
		}
		d.w.close("tr")
	}
	d.w.close("tbody")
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
