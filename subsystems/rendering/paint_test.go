package rendering

import (
	"encoding/json"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
	"ofam.dev/ochazuke/ui"
)

var testSize = values.Size{Width: 100, Height: 30}

func sampleRoot(cardText string) ui.ViewNode {
	nav := ui.ViewNode{
		ID: "nav", Kind: ui.KindPanel, Title: "Tasks", Border: true, Focusable: true,
		Children: []ui.ViewNode{{
			ID: "tasks", Kind: ui.KindTable,
			Props: map[string]any{
				"columns": []any{"Title", map[string]any{"title": "State", "key": "state"}},
				"rows": []any{
					[]any{"Write <paint>", "open"},
					ui.TableRowSpec{Cells: []any{"Ship & tag", "done"}},
					map[string]any{"Title": "Review", "state": "waiting"},
				},
			},
		}},
	}
	detail := ui.ViewNode{
		ID: "detail", Kind: ui.KindPanel, Title: "Detail", Border: true, Focusable: true,
		Badges: []ui.Badge{{Text: "open", Tone: "accent"}},
		Children: []ui.ViewNode{
			{ID: "card", Kind: ui.KindCard, Title: "Summary", Focusable: true,
				Children: []ui.ViewNode{{ID: "body", Kind: ui.KindText, Props: map[string]any{"text": cardText}}}},
			{ID: "notes", Kind: ui.KindMarkdown, Focusable: true, Props: map[string]any{"markdown": "# Notes\n\nplain *words*"}},
		},
	}
	modal := ui.ViewNode{
		ID: "modal", Kind: ui.KindOverlay, Title: "Confirm", Border: true,
		Children: []ui.ViewNode{{ID: "ask", Kind: ui.KindText, Props: map[string]any{"text": "Really close?"}}},
	}
	return ui.ViewNode{
		ID: "root", Kind: ui.KindVStack, Title: "Sample page",
		Children: []ui.ViewNode{
			{ID: "split", Kind: ui.KindSplit, Ratio: 0.4, Children: []ui.ViewNode{nav, detail}},
			modal,
		},
	}
}

func sampleTree(cardText, focusID string) viewtree.ViewTree {
	screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "sample"}), "", testSize).
		Notify(values.Toast{Message: "Saved <ok>", Tone: "success"})
	return viewtree.New(sampleRoot(cardText), focusID, nil, nil, screen)
}

func paint(t *testing.T, e *engine, tree viewtree.ViewTree, surface values.Surface) values.Frame {
	t.Helper()
	frame, err := e.Paint(tree, values.RenderTarget{Surface: surface, Theme: "ochazuke-light", Size: testSize})
	if err != nil {
		t.Fatalf("Paint(%s): %v", surface, err)
	}
	return frame
}

func TestPaintTerminalUsesRealRenderer(t *testing.T) {
	tree := sampleTree("first body", "nav")
	frame := paint(t, newEngine(), tree, values.SurfaceTerminal)

	want, _ := ui.Render(tree.Root(), ResolveTheme("ochazuke-light"), "nav", testSize.Width, testSize.Height)
	if frame.String() != want.ANSI {
		t.Fatalf("terminal frame differs from ochazuke ui.Render output")
	}
	if frame.Surface() != values.SurfaceTerminal || frame.FocusID() != "nav" || frame.Size() != testSize {
		t.Fatalf("frame metadata = %s %q %+v", frame.Surface(), frame.FocusID(), frame.Size())
	}
	if len(frame.Lines()) != testSize.Height {
		t.Fatalf("terminal lines = %d, want %d", len(frame.Lines()), testSize.Height)
	}
	if !strings.ContainsRune(frame.String(), escByte) {
		t.Fatalf("terminal frame carries no styling escapes")
	}
}

func TestPaintThemeFallsBackToDefault(t *testing.T) {
	if got := ResolveTheme("no-such-theme").Name; got != ui.DefaultDarkTheme().Name {
		t.Fatalf("fallback theme = %q", got)
	}
	tree := sampleTree("first body", "nav")
	e := newEngine()
	light := paint(t, e, tree, values.SurfaceTerminal)
	dark, err := e.Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Theme: "no-such-theme", Size: testSize})
	if err != nil {
		t.Fatal(err)
	}
	if light.String() == dark.String() {
		t.Fatalf("theme name does not change the terminal frame")
	}
}

func TestPaintTextStripsEscapes(t *testing.T) {
	frame := paint(t, newEngine(), sampleTree("first body", "nav"), values.SurfaceText)
	out := frame.String()
	if strings.ContainsRune(out, escByte) {
		t.Fatalf("text frame still has escape bytes")
	}
	for _, want := range []string{"Tasks", "Detail", "Write <paint>", "Ship & tag", "first body", "Really close?"} {
		if !strings.Contains(out, want) {
			t.Errorf("text frame lacks %q\n%s", want, out)
		}
	}
	for i, line := range frame.Lines() {
		if strings.HasSuffix(line, " ") {
			t.Fatalf("line %d has trailing blanks", i)
		}
	}
	if _, ok := frame.Layout().RectOf("nav"); !ok {
		t.Fatalf("text frame has no solved layout")
	}
}

func TestStripEscapes(t *testing.T) {
	esc := string(rune(escByte))
	in := esc + "[1;38;5;12mbold" + esc + "[0m " + esc + "]8;;http://x" + esc + "\\link" + esc + "]0;t" + string(rune(bellByte)) + esc + "7end" + esc
	if got := StripEscapes(in); got != "bold linkend" {
		t.Fatalf("StripEscapes = %q", got)
	}
}

func TestPaintHTMLIsSemanticAndEscaped(t *testing.T) {
	frame := paint(t, newEngine(), sampleTree("a < b & c", "nav"), values.SurfaceHTML)
	out := frame.String()
	for _, want := range []string{
		"<!DOCTYPE html>",
		"<title>Sample page</title>",
		`<body data-theme="ochazuke-light" data-focus="nav" data-size="100x30">`,
		`<section id="nav" data-kind="panel" data-focused="true" tabindex="0"`,
		`<div id="split" data-kind="split"`,
		`<figure id="tasks" data-kind="table"`,
		`<th scope="col">State</th>`,
		"<td>Write &lt;paint&gt;</td>",
		"<td>Ship &amp; tag</td>",
		"<td>waiting</td>",
		`<article id="card" data-kind="card"`,
		"<h2>Summary</h2>",
		"<p>a &lt; b &amp; c</p>",
		`<span class="badge" data-tone="accent">open</span>`,
		`<pre data-format="markdown"># Notes`,
		`<dialog id="modal" data-kind="overlay" open="open"`,
		`<aside data-kind="toasts">`,
		`<output role="status" data-tone="success">Saved &lt;ok&gt;</output>`,
		"</html>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("html lacks %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "<paint>") || strings.ContainsRune(out, escByte) {
		t.Fatalf("html output is not escaped")
	}
	if strings.Count(out, "<section") != strings.Count(out, "</section>") || strings.Count(out, "<div") != strings.Count(out, "</div>") {
		t.Fatalf("html tags are unbalanced")
	}
	if _, ok := frame.Layout().RectOf("detail"); !ok {
		t.Fatalf("html frame has no solved layout")
	}
}

func TestPaintJSONRoundTrips(t *testing.T) {
	tree := sampleTree("first body", "detail")
	frame := paint(t, newEngine(), tree, values.SurfaceJSON)
	if !strings.Contains(frame.String(), "\n  \"focusId\": \"detail\"") {
		t.Fatalf("json is not indented:\n%s", frame.String())
	}
	var doc Document
	if err := json.Unmarshal(frame.Bytes(), &doc); err != nil {
		t.Fatalf("json does not parse: %v", err)
	}
	if doc.Surface != values.SurfaceJSON || doc.Theme != "ochazuke-light" || doc.Size != testSize || doc.FocusID != "detail" {
		t.Fatalf("document header = %+v", doc)
	}
	if doc.Root.ID != "root" || doc.Root.ByID("notes") == nil || doc.Root.ByID("notes").Props["markdown"] == "" {
		t.Fatalf("document root lost nodes")
	}
	rect, ok := frame.Layout().RectOf("nav")
	if !ok || doc.Layout["nav"] != (RectJSON{X: rect.X, Y: rect.Y, W: rect.W, H: rect.H}) {
		t.Fatalf("document layout nav = %+v, frame layout = %+v", doc.Layout["nav"], rect)
	}
}

func TestLayoutRectsAndNeighbors(t *testing.T) {
	for _, surface := range newEngine().Surfaces() {
		layout := paint(t, newEngine(), sampleTree("first body", "nav"), surface).Layout()
		nav, okNav := layout.RectOf("nav")
		detail, okDetail := layout.RectOf("detail")
		card, okCard := layout.RectOf("card")
		notes, okNotes := layout.RectOf("notes")
		if !okNav || !okDetail || !okCard || !okNotes {
			t.Fatalf("%s: missing rects in %v", surface, layout.Rects())
		}
		if nav.W <= 0 || nav.H <= 0 || detail.X < nav.X+nav.W || nav.W >= detail.W {
			t.Fatalf("%s: split not solved 40/60: nav=%+v detail=%+v", surface, nav, detail)
		}
		if card.X < detail.X || card.Y < detail.Y || notes.Y < card.Y+card.H {
			t.Fatalf("%s: detail children misplaced: card=%+v notes=%+v", surface, card, notes)
		}
		if _, ok := layout.RectOf("missing"); ok {
			t.Fatalf("%s: RectOf finds a node that is not in the tree", surface)
		}

		regions := []string{"nav", "detail", "card", "notes"}
		for _, tc := range []struct {
			from string
			dir  values.Dir
			want string
		}{
			{"nav", values.DirRight, "detail"},
			{"detail", values.DirLeft, "nav"},
			{"card", values.DirLeft, "nav"},
			{"card", values.DirDown, "notes"},
			{"notes", values.DirUp, "card"},
		} {
			if got, ok := layout.Neighbor(tc.from, tc.dir, regions); !ok || got != tc.want {
				t.Errorf("%s: Neighbor(%s, %s) = %q, %v; want %q", surface, tc.from, tc.dir, got, ok, tc.want)
			}
		}
		if got, ok := layout.Neighbor("nav", values.DirLeft, regions); ok {
			t.Errorf("%s: Neighbor(nav, left) = %q, want none", surface, got)
		}
	}
}

func TestFrameDiff(t *testing.T) {
	for _, surface := range []values.Surface{values.SurfaceTerminal, values.SurfaceText, values.SurfaceHTML} {
		e := newEngine()
		prev := paint(t, e, sampleTree("first body", "nav"), surface)
		same := paint(t, e, sampleTree("first body", "nav"), surface)
		next := paint(t, e, sampleTree("other body", "nav"), surface)

		if diff := same.Diff(prev); len(diff) != 0 {
			t.Errorf("%s: identical frames differ by %q", surface, diff)
		}
		diff := string(next.Diff(prev))
		if !strings.Contains(StripEscapes(diff), "other body") || strings.Contains(diff, "Tasks") {
			t.Errorf("%s: diff is not only the changed rows: %q", surface, diff)
		}
		if len(diff) >= len(next.Bytes()) {
			t.Errorf("%s: diff (%d bytes) is not smaller than the frame (%d)", surface, len(diff), len(next.Bytes()))
		}
	}

	e := newEngine()
	text := paint(t, e, sampleTree("first body", "nav"), values.SurfaceText)
	html := paint(t, e, sampleTree("first body", "nav"), values.SurfaceHTML)
	if string(html.Diff(text)) != html.String() {
		t.Errorf("diff across surfaces is not the full frame")
	}
}

func TestPaintErrorsAndDefaults(t *testing.T) {
	e := newEngine()
	tree := sampleTree("first body", "nav")
	if _, err := e.Paint(tree, values.RenderTarget{Surface: "hologram"}); err == nil || !strings.Contains(err.Error(), "hologram") {
		t.Fatalf("unknown surface error = %v", err)
	}
	if _, err := e.Paint(tree, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: -1}}); err == nil {
		t.Fatalf("negative size is accepted")
	}
	frame, err := e.Paint(tree, values.RenderTarget{Surface: values.SurfaceText})
	if err != nil || frame.Size() != DefaultSize || len(frame.Lines()) != DefaultSize.Height {
		t.Fatalf("zero size: %v size=%+v lines=%d", err, frame.Size(), len(frame.Lines()))
	}

	bad := viewtree.New(ui.ViewNode{ID: "bad", Kind: ui.KindText, Props: map[string]any{"fn": func() {}}}, "", nil, nil, values.Screen{})
	for _, surface := range []values.Surface{values.SurfaceHTML, values.SurfaceJSON} {
		if _, err := e.Paint(bad, values.RenderTarget{Surface: surface}); err == nil {
			t.Errorf("%s: unserialisable props are accepted", surface)
		}
	}
	want := []values.Surface{values.SurfaceHTML, values.SurfaceJSON, values.SurfaceTerminal, values.SurfaceText}
	if got := e.Surfaces(); len(got) != len(want) || got[0] != want[0] || got[3] != want[3] {
		t.Fatalf("Surfaces = %v", got)
	}
}
