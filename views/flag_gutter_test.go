package views

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/tree"
)

// flagFixture is one plain record, one starred, one pinned (through the
// style's Pinned lookup) and one with all three flags, and style options
// that pin the "pinned" and "all" records.
func flagFixture() (data.Schema, []data.Record, StyleOptions) {
	schema := data.Schema{Kind: "note", SummaryField: "title", Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}}}
	rec := func(id, title, star, archive string) data.Record {
		return data.Record{Kind: "note", ID: id, Fields: map[string]any{"title": title}, StarStatus: star, ArchiveStatus: archive}
	}
	recs := []data.Record{
		rec("plain", "Plain", data.StarUnstarred, data.ArchiveActive),
		rec("star", "Starred", data.StarStarred, data.ArchiveActive),
		rec("pin", "Pinned", data.StarUnstarred, data.ArchiveActive),
		rec("all", "Everything", data.StarStarred, data.ArchiveArchived),
	}
	opts := DefaultStyleOptions()
	opts.Pinned = func(ref core.Ref) bool { return ref.ID == "pin" || ref.ID == "all" }
	return schema, recs, opts
}

// lineWith is the frame's line holding text, "" when none does.
func lineWith(frame, text string) string {
	for _, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

// checkGutter asserts each title's line shows its flags in the same fixed
// columns right before the title: the title starts at the same column on
// every line, so no row shifts.
func checkGutter(t *testing.T, frame string, want map[string]string) {
	t.Helper()
	col := -1
	for title, flags := range want {
		line := lineWith(frame, title)
		if !strings.Contains(line, flags) {
			t.Fatalf("%s: line %q lacks the gutter %q\n%s", title, line, flags, frame)
		}
		at := len([]rune(line[:strings.Index(line, title)]))
		if col >= 0 && at != col {
			t.Fatalf("%s starts at column %d, another title at %d: rows shift\n%s", title, at, col, frame)
		}
		col = at
	}
}

var wantFlags = map[string]string{"Plain": "    ", "Starred": "★   ", "Pinned": " ⌖  ", "Everything": "★⌖▣ "}

func TestFlagGutterIndexTable(t *testing.T) {
	schema, recs, opts := flagFixture()
	tbl := TableFromRecordsWith(schema, recs, opts)
	ApplyFlagGutter(tbl, opts)
	out := frame(t, tbl.View("t"), "", 60, 8)
	t.Log("\n" + out)
	checkGutter(t, out, wantFlags)
	if strings.Contains(out, "★ starred") {
		t.Fatalf("the star badge repeats the gutter:\n%s", out)
	}
	// Grouped, the group headers keep the first column and every record's
	// title still starts at the same screen column, flagged or not.
	tbl.GroupField = "starStatus"
	grouped := frame(t, tbl.View("t"), "", 60, 10)
	t.Log("\n" + grouped)
	checkGutter(t, grouped, wantFlags)
	if !strings.Contains(grouped, "starred (2)") || !strings.Contains(grouped, "unstarred (2)") {
		t.Fatalf("group headers lost their text:\n%s", grouped)
	}
	// ui.flagsOnLeft off: the legacy flags column at the right end.
	opts.FlagsOnLeft = false
	tbl = TableFromRecordsWith(schema, recs, opts)
	ApplyFlagGutter(tbl, opts)
	if last := tbl.Columns[len(tbl.Columns)-1].Key; last != FlagsField || tbl.Rows[3].CellIcons[tbl.Columns[0].Key] != "" {
		t.Fatalf("flags off the left: columns %+v, first icons %v", tbl.Columns, tbl.Rows[3].CellIcons)
	}
}

func TestFlagGutterTree(t *testing.T) {
	schema, recs, opts := flagFixture()
	nodes := make([]data.TreeNode, len(recs))
	for i, r := range recs {
		nodes[i] = data.TreeNode{Record: r}
	}
	to := DefaultTreeOptions()
	to.Style, to.GapTopLevel = opts, false
	tm := TreeFromNodes(schema, nodes, to)
	out := frame(t, tm.View("tr"), "", 60, 8)
	checkGutter(t, out, map[string]string{"Plain": "   ", "Starred": "★  ", "Pinned": " ⌖ ", "Everything": "★⌖▣"})
	if strings.Contains(lineWith(out, "Everything"), "archived") {
		t.Fatalf("the archived mark repeats the gutter:\n%s", out)
	}
}

func TestFlagGutterPicker(t *testing.T) {
	_, recs, opts := flagFixture()
	pm := PickerFromRecordsWith(nil, "Pick", recs, opts)
	out := frame(t, pm.View("p"), "", 60, 8)
	t.Log("\n" + out)
	checkGutter(t, out, wantFlags)
}

func TestFlagGutterProjectNav(t *testing.T) {
	_, recs, opts := flagFixture()
	var children []ProjectNavNode
	for _, r := range recs {
		ref := r.Ref()
		children = append(children, ProjectNavNode{ID: r.ID, Section: "notes", Label: r.Text("title"), Ref: &ref, Flags: opts.RowFlagsOf(r, r.CreatedAt)})
	}
	for _, mode := range []string{ProjectNavModeSections, ProjectNavModeByPane} {
		pane := ProjectNavSection{Key: "pane.p1", Label: "Agent pane", Group: "Panes", Expandable: true, Expanded: true, Children: children,
			Flags: RowFlags{Starred: true, Pinned: true}}
		view := ProjectWorkspaceView(ProjectWorkspaceSpec{ProjectID: "p", NavMode: mode, HideHeader: true, NavRatio: 0.7,
			NavOptions: ProjectNavOptions{FlagGutter: opts.FlagGutter}, NavItems: []ProjectNavSection{pane}})
		out := frame(t, view, "", 80, 12)
		t.Log("\n" + out)
		// Columns 0 and 1 are the unread dot and the current marker; the
		// flags follow from column 2.
		for title, flags := range wantFlags {
			if line := lineWith(out, title); !strings.HasPrefix(strings.TrimLeft(line, "│ "), flags) && !strings.Contains(line, "  "+flags) {
				t.Fatalf("%s: %s line %q lacks the gutter %q\n%s", mode, title, line, flags, out)
			}
		}
		if line := lineWith(out, "Agent pane"); !strings.Contains(line, "★⌖ ") {
			t.Fatalf("%s: pane section %q lacks its flags\n%s", mode, line, out)
		}
	}
}

func TestFlagGutterRawTable(t *testing.T) {
	_, recs, opts := flagFixture()
	var ideas []IdeaRow
	for _, r := range recs {
		ideas = append(ideas, IdeaRow{ID: r.ID, Ref: r.Ref(), Title: r.Text("title"), Flags: opts.RowFlagsOf(r, r.CreatedAt)})
	}
	out := frame(t, IdeasView(IdeasViewSpec{Ideas: ideas, SelectedIdx: -1, FlagGutter: opts.FlagGutter}), "", 80, 10)
	checkGutter(t, out, map[string]string{"Plain": "     ✧", "Starred": "★    ✧", "Pinned": " ⌖   ✧", "Everything": "★⌖▣  ✧"})
}

// AppendFlagGutter keeps a schema gutter rule's cell first and puts the
// flags after it.
func TestAppendFlagGutterKeepsRuleCell(t *testing.T) {
	nd := tree.Node{Gutter: "│", GutterTone: "accent"}
	AppendFlagGutter(&nd, RowFlags{Pinned: true}, DefaultStyleOptions(), true)
	got := ""
	for _, c := range nd.Gutters {
		got += c.Glyph
	}
	if got != "│ ⌖ " || nd.Gutter != "" {
		t.Fatalf("gutter = %q (single %q), want the rule cell then the flags", got, nd.Gutter)
	}
}

// A pane TOC entry keeps its open-page ◆ in its own column and draws the
// flag gutter after it; the entry's own star and pin marks go.
func TestFlagGutterSiteTOC(t *testing.T) {
	page := data.Record{Kind: data.KindPage, ID: "p1", Fields: map[string]any{"title": "Notes", "pinned": true}, StarStatus: data.StarStarred}
	flags := tocFlags{cols: data.FlagGutterColumnNames()}
	open := compactTOCRow(page, true, false, flags).Props["text"]
	plain := compactTOCRow(data.Record{Kind: data.KindPage, ID: "p2", Fields: map[string]any{"title": "Notes"}}, false, false, flags).Props["text"]
	nb := func(s string) string { return strings.ReplaceAll(s, " ", "\u00a0") }
	if open != nb("◆ ★⌖  ≡ ")+"Notes" || plain != nb("      ≡ ")+"Notes" {
		t.Fatalf("TOC entries = %q and %q", open, plain)
	}
}

// A related record's row on a record page leads with the unread cell and
// the flag cells in its marker column.
func TestFlagGutterShowEntryMarker(t *testing.T) {
	ev := entryView{flags: RowFlags{Starred: true, Archived: true}, flagCols: data.FlagGutterColumnNames()}
	if text, tone := entryMarker(true, ev); text != " ★ ▣ " || tone != "icon.star" {
		t.Fatalf("marker = %q %q", text, tone)
	}
	ev.unread = true
	if text, tone := entryMarker(true, ev); text != "●★ ▣ " || tone != "warning" {
		t.Fatalf("unread marker = %q %q", text, tone)
	}
}
