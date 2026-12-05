package views

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// relationRowsStore is a parent task with n subtasks, each a record with a
// title, and the parent's subtask section key.
func relationRowsStore(t *testing.T, n int) (*data.Store, core.Ref, string) {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	parent, _, err := store.Create(data.CreateInput{Kind: data.KindTask, ID: "parent", Fields: map[string]any{"title": "Parent task"}}, owner)
	if err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if _, _, err := store.Create(data.CreateInput{Kind: data.KindTask, ID: fmt.Sprintf("kid%d", i), Fields: map[string]any{
			"title": fmt.Sprintf("Kid number %d", i), "parent": parent.Ref()}}, owner); err != nil {
			t.Fatal(err)
		}
	}
	snap, err := store.LoadShowSnapshot(parent.Ref())
	if err != nil {
		t.Fatal(err)
	}
	for _, sec := range snap.Sections {
		if sec.Field == "parent" && len(sec.Links) == n {
			return store, parent.Ref(), sec.Key
		}
	}
	t.Fatalf("no section of the %d subtasks in %+v", n, snap.Sections)
	return nil, core.Ref{}, ""
}

func relationRowOpts(expanded ...string) ShowOptions {
	opts := DefaultShowOptions()
	opts.Layout, opts.Width = ShowLayoutColumn, 80
	opts.RelationRows, opts.RelationCards = true, true
	opts.ExpandedRelations = map[string]bool{}
	for _, key := range expanded {
		opts.ExpandedRelations[key] = true
	}
	return opts
}

// Every relation is a row of the field list: a reference field names its
// record (single-valued), a relation section reads "NOUN (count)" and
// folds; no separate relations region is drawn. RelationRows off keeps the
// separate region and draws no relation rows.
func TestShowRelationRowsInFieldList(t *testing.T) {
	store, parent, key := relationRowsStore(t, 3)
	kid, _, err := store.Create(data.CreateInput{Kind: data.KindTask, ID: "kidref", Fields: map[string]any{"title": "Has a parent", "parent": parent}}, owner)
	if err != nil {
		t.Fatal(err)
	}
	for _, layout := range []string{ShowLayoutColumn, ShowLayoutLedger, ShowLayoutStacked, ShowLayoutClassic} {
		opts := relationRowOpts()
		opts.Layout = layout
		root, err := loadShowWith(store, parent, "show.header", opts)
		if err != nil {
			t.Fatal(err)
		}
		props := root.Find("show.props")
		row := props.Find(relationRowID(key))
		if row == nil || !row.Focusable || row.Scope != ScopeShowRelation {
			t.Fatalf("%s: the subtasks are not a focusable row of the field list: %+v", layout, row)
		}
		if text, _ := row.Props["text"].(string); !strings.Contains(text, "▸ tasks (4)") {
			t.Fatalf("%s: relation row reads %q, want NOUN (count)", layout, text)
		}
		if row.Facts["relationRow"] != true || row.Facts["folded"] != true || row.Facts["count"] != 4 || row.Facts["sectionKey"] != key {
			t.Fatalf("%s: relation row facts %v", layout, row.Facts)
		}
		if root.Find("show.connections") != nil || root.Find("show.sec."+key+".hdr") != nil || root.Find(relationRowID(key)+".cards") != nil {
			t.Fatalf("%s: a folded relation row left a separate section or its cards", layout)
		}
	}

	// Single-valued: the reference field's row names the record, never its ID.
	root, err := loadShowWith(store, kid.Ref(), "show.header", relationRowOpts())
	if err != nil {
		t.Fatal(err)
	}
	ref := root.Find("show.field.parent")
	if text, _ := ref.Props["text"].(string); ref == nil || !strings.Contains(text, "Parent task") || strings.Contains(text, "task:parent") {
		t.Fatalf("single-valued relation row does not name its record: %+v", ref)
	}
	if ref.Ref == nil || *ref.Ref != parent {
		t.Fatalf("single-valued relation row lost its record reference: %+v", ref.Ref)
	}

	// Opt-out: the separate relations section, no relation rows.
	opts := relationRowOpts(key)
	opts.RelationRows = false
	root, err = loadShowWith(store, parent, "show.header", opts)
	if err != nil {
		t.Fatal(err)
	}
	if root.Find(relationRowID(key)) != nil || root.Find("show.sec."+key) == nil {
		t.Fatalf("RelationRows off did not give back the separate relations section")
	}
}

// An unfolded relation row draws its N records as cards in ONE bordered
// block: one frame, one rule line between two cards, no doubled border and
// no blank padding line (CSS border-collapse), for N = 1, 2 and 3.
func TestShowRelationCardsCollapsedBorders(t *testing.T) {
	for _, n := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			store, parent, key := relationRowsStore(t, n)
			root, err := loadShowWith(store, parent, "show.header", relationRowOpts(key))
			if err != nil {
				t.Fatal(err)
			}
			row := root.Find(relationRowID(key))
			if text, _ := row.Props["text"].(string); !strings.Contains(text, fmt.Sprintf("▾ tasks (%d)", n)) || row.Facts["expanded"] != true {
				t.Fatalf("unfolded row reads %q (facts %v)", text, row.Facts)
			}
			block := root.Find(relationRowID(key) + ".cards")
			if block == nil || !block.Border || block.Padding != ([4]int{}) {
				t.Fatalf("no single bordered block without padding: %+v", block)
			}
			var cards, rules, borders int
			var walk func(n *ui.ViewNode, top bool)
			walk = func(nd *ui.ViewNode, top bool) {
				if !top && (nd.Border || nd.Kind == ui.KindPanel || nd.Kind == ui.KindCard) {
					borders++
				}
				if nd.Focusable && nd.Ref != nil {
					cards++
				}
				if nd.Kind == ui.KindMarkdown {
					rules++
				}
				for i := range nd.Children {
					walk(&nd.Children[i], false)
				}
			}
			walk(block, true)
			if cards != n || rules != n-1 || borders != 0 {
				t.Fatalf("block holds %d cards, %d rules, %d inner borders (want %d, %d, 0)", cards, rules, borders, n, n-1)
			}

			frame, _ := ui.Render(root, ui.DefaultDarkTheme(), "show.header", 80, 60)
			lines := strings.Split(stripANSI(frame.ANSI), "\n")
			top := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "─ Subtasks") || strings.Contains(l, "─ Children") })
			if top < 0 {
				top = slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "╭") || strings.Contains(l, "┌") })
			}
			if top < 0 {
				t.Fatalf("no block top border:\n%s", strings.Join(lines, "\n"))
			}
			bottom := -1
			for i := top + 1; i < len(lines); i++ {
				if l := strings.TrimSpace(lines[i]); strings.HasPrefix(l, "╰") || strings.HasPrefix(l, "└") {
					bottom = i
					break
				}
			}
			if bottom < 0 {
				t.Fatalf("no block bottom border:\n%s", strings.Join(lines[top:], "\n"))
			}
			inside := lines[top+1 : bottom]
			dividers := 0
			for i, l := range inside {
				l = strings.TrimSpace(l)
				body := strings.TrimSuffix(strings.TrimPrefix(l, "│"), "│")
				if strings.ContainsAny(body, "╭╮╰╯┌┐└┘") {
					t.Fatalf("a nested box inside the block (doubled border):\n%s", strings.Join(lines[top:bottom+1], "\n"))
				}
				if strings.TrimSpace(body) == "" {
					t.Fatalf("blank padding line %d inside the block:\n%s", i, strings.Join(lines[top:bottom+1], "\n"))
				}
				if strings.Trim(body, "─") == "" {
					dividers++
					if i == 0 || i == len(inside)-1 || strings.Trim(strings.TrimSpace(inside[i-1]), "│─") == "" {
						t.Fatalf("a divider at the block's edge or doubled:\n%s", strings.Join(lines[top:bottom+1], "\n"))
					}
				}
			}
			if dividers != n-1 || len(inside) != 2*n+(n-1) {
				t.Fatalf("%d dividers, %d lines inside (want %d, %d):\n%s", dividers, len(inside), n-1, 3*n-1, strings.Join(lines[top:bottom+1], "\n"))
			}
		})
	}
}

// RelationCards off draws an unfolded relation one line per record, no box;
// every record line keeps its fold facts (h folds back to the row).
func TestShowRelationLinesOptOut(t *testing.T) {
	store, parent, key := relationRowsStore(t, 2)
	opts := relationRowOpts(key)
	opts.RelationCards = false
	root, err := loadShowWith(store, parent, "show.header", opts)
	if err != nil {
		t.Fatal(err)
	}
	if root.Find(relationRowID(key)+".cards") != nil {
		t.Fatal("RelationCards off still drew the card block")
	}
	lines := root.Find(relationRowID(key) + ".lines")
	if lines == nil || len(lines.Children) != 2 {
		t.Fatalf("no one-line-per-record block: %+v", lines)
	}
	for _, fold := range lines.Children {
		rec := fold.Children[0]
		if fold.Scope != ScopeShowRelation || fold.Facts["relationCard"] != true || rec.Ref == nil || !rec.Focusable || rec.Facts["foldRow"] != relationRowID(key) {
			t.Fatalf("record line without its fold frame: %+v", fold)
		}
	}
}
