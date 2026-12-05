package app

import (
	"regexp"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	verbdefs "ofam.dev/matomeru/defaults/verbs"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
)

// trailAppSurface is one mtm region that swaps its content as the user
// drills in: open leaves it drilled at least two levels with the focus in
// it and says what the region shows; verbs are the drill verbs it answers.
type trailAppSurface struct {
	name  string
	verbs []string
	open  func(t *testing.T) (a *App, d *Driver, shows func() string)
}

func trailAppSurfaces() []trailAppSurface {
	return []trailAppSurface{
		{name: "Show tab history", verbs: []string{"record.open"}, open: func(t *testing.T) (*App, *Driver, func() string) {
			a, d := demo(t)
			var refs []core.Ref
			for _, title := range []string{"Trail one", "Trail two", "Trail three"} {
				refs = append(refs, mkRec(t, a, data.KindTask, map[string]any{"title": title}).Ref())
			}
			for _, ref := range refs {
				a.Shell.State = a.settle(a.show(a.State(), ref))
			}
			return a, d, func() string {
				if vt := a.viewTabByID(a.State().ActivePage); vt != nil {
					return a.title(vt.currentRef())
				}
				return ""
			}
		}},
		{name: "outline hoist", verbs: []string{"tree.hoist.in", CmdOutlineScopeInto}, open: func(t *testing.T) (*App, *Driver, func() string) {
			a, d := demo(t)
			root := mkRec(t, a, data.KindTask, map[string]any{"title": "Hoist root"})
			mid := mkRec(t, a, data.KindTask, map[string]any{"title": "Hoist mid", "parent": root.Ref()})
			leaf := mkRec(t, a, data.KindTask, map[string]any{"title": "Hoist leaf", "parent": mid.Ref()})
			mkRec(t, a, data.KindTask, map[string]any{"title": "Hoist below", "parent": leaf.Ref()})
			d.Keys("T")
			if a.Modal() != "outline" {
				t.Fatalf("T opened %q", a.Modal())
			}
			for _, rec := range []data.Record{root, mid, leaf} {
				d.Send(core.CommandEvent{Command: core.Command{ID: "tree.hoist.in", Args: map[string]any{"id": rec.ID}, Actor: User}})
			}
			return a, d, func() string {
				tm := a.trees.outlineModel()
				if p := tm.HoistPath(); len(p) > 0 {
					return p[len(p)-1].Label
				}
				return ""
			}
		}},
		{name: "Explorer to a record", verbs: []string{"route.open"}, open: func(t *testing.T) (*App, *Driver, func() string) {
			a, d := demo(t)
			setSettingForTest(t, a, SetExplorerGnOpens, "page")
			setSettingForTest(t, a, SetIndexEnterFocusesPage, true)
			openIndexPage(t, a, d, data.KindTask)
			d.Keys("enter") // focus the record page: drilled into the record
			return a, d, func() string {
				if ref, ok := a.shownInFocus(a.State()); ok {
					return a.title(ref)
				}
				return ""
			}
		}},
		{name: "Explorer regions to a record", verbs: []string{"explorer.open"}, open: func(t *testing.T) (*App, *Driver, func() string) {
			a, d := explorerAt(t, 160, 45, nil, "widgets")
			d.Keys("enter", "l") // the records region, then the record region: Explorer › Widgets › record
			return a, d, func() string {
				if ref, ok := a.shownInFocus(a.State()); ok {
					return a.title(ref)
				}
				return ""
			}
		}},
	}
}

// trailDrillExcused lists mtm verbs that look like drilling in (their last
// word is drill, into, in, open or enter) with no trail surface above, and
// why.
var trailDrillExcused = map[string]string{
	"tree.fold.in":               "moves the cursor to a child; the tree keeps its content",
	"tree.fold.open":             "unfolds a node; the tree keeps its content",
	"pathpicker.open":            "ochazuke's path picker states its trail (ochazuke TestTrailContract)",
	"project.section.pick.drill": "alias of picker.drill: ochazuke's nested picker states its trail (ochazuke TestTrailContract)",
	"files.browse.open":          "Files browse states its trail (views.BrowseTrail; views TestFilesBrowseView)",
	"files.browse.enter":         "Files browse states its trail (views.BrowseTrail; views TestFilesBrowseView)",
	"files.browse.target.open":   "opens the target of a link in Files browse: the same trail as files.browse.open",
	"markdown.link.open":         "the reader replaces its document in place; its trail is follow-up work (plan lane B4: threads, reader, code viewer)",
	"code.open":                  "the code viewer replaces its file in place; its trail is follow-up work (plan lane B4)",
	"threads.open":               "the threads page swaps a thread in place; its trail is follow-up work (plan lane B4)",
	"project.content.open":       "the project portal content panel keeps one level; its trail is follow-up work (plan lane B4)",
	"site.page.open":             "enters page mode on one site page (one level); its trail is follow-up work (plan lane B4)",
	"paste.into":                 "pastes text; swaps nothing",
	"composer.enter":             "focuses the composer; swaps nothing",
}

// opensItsOwnPage are verbs whose last word says open but that open a page,
// tab, modal or outside program of their own: nothing drills a level of the
// region they run from.
var opensItsOwnPage = []string{
	"bindings.open", "captures.open", "change.open", "clipboard.open", "features.item.open", "files.open",
	"focus.center.open", "focus.project.open", "help.open", "idea.open", "input.picker.open", "inspect.open",
	"jobs.open", "notedeck.open", "outline.open", "palette.open", "path.open", "project.context.open",
	"project.page.open", "project.tab.open", "query.zerofield.open", "queue.open", "registers.open", "reminders.alert.open",
	"reminders.open", "search.query.open", "session.sandbox.open", "sessions.open", "sessions.pane.open", "settings.open",
	"shell.open", "web.open", "work.extra.open",
}

// Every mtm region that swaps its content states a trail once drilled: at
// least two crumbs, the last naming what the region shows; trail.to on a
// middle crumb returns the region to that level. A catalog verb that looks
// like drilling in is a listed surface or excused with a reason.
func TestTrailContract(t *testing.T) {
	listed := map[string]bool{}
	for _, s := range trailAppSurfaces() {
		for _, v := range s.verbs {
			listed[v] = true
		}
		t.Run(s.name, func(t *testing.T) {
			a, d, shows := s.open(t)
			trail := ui.TrailAt(a.View(a.State()), a.State().ActiveFrame().FocusID)
			if len(trail) < 2 {
				t.Fatalf("drilled region states no trail: %q\n%s", ui.TrailPath(trail, ""), d.Frame())
			}
			if last := trail[len(trail)-1].Label; last != shows() {
				t.Fatalf("last crumb %q, region shows %q", last, shows())
			}
			mid := len(trail) - 2
			d.Send(core.CommandEvent{Command: core.Command{ID: traits.CmdTrailTo, Args: map[string]any{"level": mid}, Actor: User}})
			after := ui.TrailAt(a.View(a.State()), a.State().ActiveFrame().FocusID)
			if len(after) < mid+1 || after[len(after)-1].Label != trail[mid].Label {
				t.Fatalf("trail.to %d: trail %q, want it to end at %q\n%s", mid, ui.TrailPath(after, ""), trail[mid].Label, d.Frame())
			}
		})
	}

	verbs, err := verbdefs.Load()
	if err != nil {
		t.Fatal(err)
	}
	drill := regexp.MustCompile(`\.(drill|into|in|open|enter)$`)
	var unlisted []string
	for _, v := range verbs {
		if drill.MatchString(v.ID) && !listed[v.ID] && trailDrillExcused[v.ID] == "" && !slices.Contains(opensItsOwnPage, v.ID) {
			unlisted = append(unlisted, v.ID)
		}
	}
	if len(unlisted) > 0 {
		t.Fatalf("drill-like verbs with no trail surface and no listed reason (add a trailAppSurfaces row or a trailDrillExcused reason): %v", unlisted)
	}
}
