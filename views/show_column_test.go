package views

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/ui"
)

// The column layout at a narrow width: one line per related record, cut
// with "…" to the column, and a rule (a Markdown thematic break, drawn at
// the column's width) between each two rows.
func TestShowColumnNarrowWidth(t *testing.T) {
	w := build(t)
	if _, _, err := w.store.Create(data.CreateInput{Kind: data.KindTask, ID: "long", Fields: map[string]any{
		"title": strings.Repeat("a very long subtask title ", 6), "parent": w.project.Ref()}}, owner); err != nil {
		t.Fatal(err)
	}
	opts := DefaultShowOptions()
	opts.Layout, opts.Width = ShowLayoutColumn, 44
	root, err := loadShowWith(w.store, w.project.Ref(), "show.header", opts)
	if err != nil {
		t.Fatal(err)
	}
	var sec *ui.ViewNode
	var find func(n *ui.ViewNode)
	find = func(n *ui.ViewNode) {
		for i := range n.Children {
			if c := n.Children[i]; c.Ref != nil && c.Ref.ID == "long" && strings.HasPrefix(n.ID, "show.sec.") {
				sec = n
			}
			find(&n.Children[i])
		}
	}
	find(&root)
	if sec == nil {
		t.Fatalf("no subtasks section:\n%s", ui.ExportMarkdown(root))
	}
	rules := 0
	for _, n := range sec.Children {
		line, _ := n.Props["text"].(string)
		if runeLen(line) > opts.Width-1 {
			t.Errorf("row %s is wider than the column: %q", n.ID, line)
		}
		if strings.Contains(n.ID, ".rule.") {
			rules++
			if md, _ := n.Props["markdown"].(string); n.Kind != ui.KindMarkdown || md != "---" {
				t.Errorf("rule %s is not a thematic break: %+v", n.ID, n)
			}
		}
		if n.Ref != nil && n.Ref.ID == "long" && !strings.Contains(line, "…") {
			t.Errorf("the long title is not cut with …: %q", line)
		}
	}
	if rows := len(sec.Children) - 1 - rules; rules != rows-1 {
		t.Fatalf("%d rules between %d rows, want one between each", rules, rows)
	}
}
