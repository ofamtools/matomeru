package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/dbsource"
	"ofam.dev/ochazuke/core"
)

// motionSurface opens one content component and leaves the focus on it.
type motionSurface struct {
	name string
	open func(t *testing.T) (*App, *Driver)
	// skip lists keys of the motion set the surface answers differently,
	// with the reason.
	skip map[string]string
	// stepsFocus: the component's rows are focusable nodes, so a motion
	// moves the focus between them.
	stepsFocus bool
	// top is the reset before each downward key (default g g): the record
	// page starts on its header, above the region it scrolls.
	top string
}

// downKeys move toward the end, upKeys toward the start; each must change
// what is drawn, or leave the focus on a node whose facts say it is at that
// edge.
var (
	downKeys = []string{"j", "G", "ctrl+d", "ctrl+f", "ctrl+e", "}"}
	upKeys   = []string{"k", "g g", "ctrl+u", "ctrl+b", "ctrl+y", "{"}
	edgeFact = map[string]string{
		"j": "atBottom", "G": "atBottom", "ctrl+d": "atBottom", "ctrl+f": "atBottom", "ctrl+e": "atBottom", "}": "atLastBlock",
		"k": "atTop", "g g": "atTop", "ctrl+u": "atTop", "ctrl+b": "atTop", "ctrl+y": "atTop", "{": "atFirstBlock",
	}
)

func motionSurfaces() []motionSurface {
	return []motionSurface{
		{name: "index table", open: func(t *testing.T) (*App, *Driver) {
			a, d, _, _ := explorerFixture(t, 40)
			openIndexPage(t, a, d, dbsource.KindRow)
			return a, d
		}},
		{name: "settings form", open: func(t *testing.T) (*App, *Driver) {
			a, d, _ := settingsForm(t, nil, 120, 30)
			d.Keys("j", "j", "j")
			return a, d
		}},
		{name: "outline modal", open: func(t *testing.T) (*App, *Driver) {
			a, d := demo(t)
			for i := range 30 {
				root := mkRec(t, a, data.KindTask, map[string]any{"title": fmt.Sprintf("Motion Root %02d", i)})
				mkRec(t, a, data.KindTask, map[string]any{"title": fmt.Sprintf("Motion Leaf %02d", i), "parent": root.Ref()})
			}
			d.Keys("T")
			if a.Modal() != "outline" {
				t.Fatalf("T opened %q", a.Modal())
			}
			return a, d
		}},
		{name: "help picker", open: func(t *testing.T) (*App, *Driver) {
			a, d := demo(t)
			d.Keys("?")
			return a, d
		}, skip: map[string]string{"}": "a picker has no blocks", "{": "a picker has no blocks"}},
		{name: "markdown reader", open: func(t *testing.T) (*App, *Driver) {
			a, d := demoLegacy(t)
			var b strings.Builder
			for i := range 60 {
				b.WriteString("## Part " + strings.Repeat("x", i%3+1) + "\n\nParagraph line.\n\n")
			}
			path := filepath.Join(t.TempDir(), "long.md")
			if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
				t.Fatal(err)
			}
			doc := mkRec(t, a, data.KindDocument, map[string]any{"title": "Long", "filePath": path})
			browseTo(t, a, d, doc)
			d.Keys("o")
			if a.Mode() != ModeReader {
				t.Fatalf("o did not open the reader (mode %q)", a.Mode())
			}
			return a, d
		}},
		{name: "record page", open: func(t *testing.T) (*App, *Driver) {
			a, d, _, tid := explorerFixture(t, 40)
			setAppSetting(a, SetIndexPaneRelationRows, false) // the 40-row section makes the page scroll
			ref := core.Ref{Kind: dbsource.KindTable, ID: tid}
			a.Shell.State = a.openRecordPage(a.State(), ref, "")
			return a, d
		}, stepsFocus: true, top: "g g j", skip: map[string]string{"/": slashExcused["record page"]}},
		{name: "ui.page table", open: func(t *testing.T) (*App, *Driver) {
			a, d, dbRec, _ := explorerFixture(t, 130)
			queryResultPage(t, a, d, dbRec)
			return a, d
		}, skip: map[string]string{
			"}": "in page mode } and { move between headings (canvas.heading.next)", "{": "in page mode } and { move between headings",
		}},
		{name: "db.query result on its Show page", open: queryResultShowPage, skip: map[string]string{"}": "the result table has no groups", "{": "the result table has no groups"}},
		{name: "reminder alerts popup", open: func(t *testing.T) (*App, *Driver) {
			f, d := openReminderAlerts(t, 14, 100, 16)
			return f.app, d
		}},
	}
}

// slashExcused are the content surfaces where / does not start a filter,
// each with the reason; a surface's skip of "/" must be listed here, and an
// entry here must name a surface that skips it (TestSlashExcusesAreListed).
var slashExcused = map[string]string{
	"record page": "the motions leave the focus on a property row; / filters a record page section's table or list (TestRecordPageSectionFilter), not the property rows",
}

// A content surface is excused from / only with a listed, non-empty reason.
func TestSlashExcusesAreListed(t *testing.T) {
	skipping := map[string]bool{}
	for _, sf := range motionSurfaces() {
		reason, skips := sf.skip["/"]
		if !skips {
			continue
		}
		skipping[sf.name] = true
		if listed := slashExcused[sf.name]; listed == "" || listed != reason {
			t.Errorf("%s skips / (%q) without the same reason in slashExcused", sf.name, reason)
		}
	}
	for name := range slashExcused {
		if !skipping[name] {
			t.Errorf("slashExcused lists %q, which no longer skips /: drop the entry", name)
		}
	}
}

// keys presses a space-separated key sequence.
func pressSeq(d *Driver, seq string) { d.Keys(strings.Fields(seq)...) }

// atEdge reports whether the focused node's facts say it is at the edge a
// key moves toward.
func atEdge(a *App, key string) bool {
	root := a.View(a.State())
	n := root.Find(a.Focus())
	return n != nil && n.Facts[edgeFact[key]] == true
}

// motionPrint is what a motion can change: the focus, the focused node's
// cursor and offset props, and the drawn frame (a plain-text frame does not
// show a highlighted row, so the cursor props are read too).
func motionPrint(a *App, d *Driver) string {
	root := a.View(a.State())
	n := root.Find(a.Focus())
	var props string
	if n != nil {
		props = fmt.Sprint(n.Props["selected"], n.Props["active"], n.Props["offset"], n.Props["cursor"])
	}
	return a.Focus() + "|" + props + "|" + d.Frame()
}

// Every key of the motion set moves the cursor or the view of each content
// component, or leaves it at an edge its facts report.
func TestMotionKeysMoveEveryContentComponent(t *testing.T) {
	for _, sf := range motionSurfaces() {
		t.Run(sf.name, func(t *testing.T) {
			a, d := sf.open(t)
			focus := a.Focus()
			check := func(reset, key string) {
				if _, ok := sf.skip[key]; ok {
					return
				}
				pressSeq(d, reset)
				before := motionPrint(a, d)
				pressSeq(d, key)
				after := motionPrint(a, d)
				if !sf.stepsFocus && a.Focus() != focus {
					t.Errorf("%s after %s moved the focus off the component: %q -> %q", key, reset, focus, a.Focus())
				}
				if before == after && !atEdge(a, key) {
					t.Errorf("%s after %s changed nothing and reports no edge (%s):\n%s", key, reset, edgeFact[key], d.Frame())
				}
			}
			top := sf.top
			if top == "" {
				top = "g g"
			}
			for _, k := range downKeys {
				check(top, k)
			}
			for _, k := range upKeys {
				check("G", k)
			}
			if _, skip := sf.skip["/"]; !skip {
				pressSeq(d, "/")
				if a.Mode() != ModeFilter && a.Mode() != ModePickerFilter && a.Mode() != ModeFormEdit {
					t.Errorf("/ did not start a filter (mode %q)", a.Mode())
				}
			}
		})
	}
}
