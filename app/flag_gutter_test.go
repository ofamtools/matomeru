package app

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/pathpicker"
)

var ansiEscape = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

// The Panes rail draws each pane's star, pin (the workspace pin relation and
// the pinned-agent field alike) and archive mark in the left flag gutter, in
// fixed columns; ui.flagGutterColumns empty turns the gutter off.
func TestFlagGutterPanesRail(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	a, err := New(store, Options{FS: pathpicker.OSFS{}, Now: func() time.Time { return now }, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	mk := func(title string, fields map[string]any) data.Record {
		t.Helper()
		if fields == nil {
			fields = map[string]any{}
		}
		fields["title"] = title
		rec, _, err := store.Create(data.CreateInput{Kind: data.KindPane, Fields: fields}, User)
		if err != nil {
			t.Fatal(err)
		}
		return *rec
	}
	mk("plain pane", nil)
	starred := mk("starred pane", nil)
	pinned := mk("pinned pane", nil)
	mk("agent pane", map[string]any{"pinned": true})
	all := mk("every flag", nil)
	for _, ref := range []data.Record{starred, all} {
		if _, _, err := store.Star(ref.Ref(), User); err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range []data.Record{pinned, all} {
		if _, err := store.Pin(ref.Ref(), User); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := store.Archive(all.Ref(), User); err != nil {
		t.Fatal(err)
	}
	a.nav.showArchived = true

	render := func() string {
		f, _ := ui.Render(a.buildRail().View(railTable), ui.DefaultDarkTheme(), "", 50, 10)
		return ansiEscape.ReplaceAllString(f.ANSI, "")
	}
	out := render()
	col := -1
	for title, flags := range map[string]string{"plain pane": "   ", "starred pane": "★  ", "pinned pane": " ⌖ ", "agent pane": " ⌖ ", "every flag": "★⌖▣"} {
		var line string
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, title) {
				line = l
			}
		}
		at := strings.Index(line, flags)
		if at < 0 || at > strings.Index(line, title) {
			t.Fatalf("%s: rail line %q lacks the gutter %q\n%s", title, line, flags, out)
		}
		if c := len([]rune(line[:strings.Index(line, title)])); col >= 0 && c != col {
			t.Fatalf("%s starts at column %d, another pane at %d: rows shift\n%s", title, c, col, out)
		} else {
			col = c
		}
	}
	if strings.Contains(out, "★ agent pane") {
		t.Fatalf("the pinned agent keeps its old ★ title marker beside the gutter\n%s", out)
	}

	a.cfg.userSettings[SetFlagGutterColumns] = ""
	a.reloadSettings()
	a.applySettings()
	if out := render(); strings.Contains(out, "⌖") || strings.Contains(out, "▣") {
		t.Fatalf("ui.flagGutterColumns empty still draws the gutter\n%s", out)
	}
}
