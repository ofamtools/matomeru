package app

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/ui/themecheck"
	"ofam.dev/ochazuke/widgets/tree"
)

const laneStripTitle = "Striped work item"

type laneStripFixture struct {
	a    *App
	d    *Driver
	task data.Record
}

// newLaneStripFixture: one task with two top-level lanes, the first with 3
// child lanes and the second with 6, in every status group.
func newLaneStripFixture(t *testing.T) laneStripFixture {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	seed := core.Actor{Kind: "system", ID: "seed"}
	mk := func(kind string, fields map[string]any) data.Record {
		t.Helper()
		rec, _, err := store.Create(data.CreateInput{Kind: kind, Fields: fields}, seed)
		if err != nil {
			t.Fatal(err)
		}
		return *rec
	}
	task := mk(data.KindTask, map[string]any{"title": laneStripTitle})
	first := mk(data.KindLane, map[string]any{"title": "First", "task": task.Ref(), "laneStatus": "running"})
	second := mk(data.KindLane, map[string]any{"title": "Second", "task": task.Ref(), "laneStatus": "parked"})
	for _, st := range []string{"done", "review", "planned"} {
		mk(data.KindLane, map[string]any{"title": "first " + st, "parentLane": first.Ref(), "laneStatus": st})
	}
	for _, st := range []string{"merged", "cancelled", "designing", "running", "planned", "review"} {
		mk(data.KindLane, map[string]any{"title": "second " + st, "parentLane": second.Ref(), "laneStatus": st})
	}
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	enableLegacyPagesForTest(a, SpacePanes)
	d := NewDriver(a, 140, 40)
	d.Keys("2")
	return laneStripFixture{a: a, d: d, task: task}
}

func (f laneStripFixture) row(t *testing.T) tree.VisibleRow {
	t.Helper()
	tm := f.a.trees.indexModel(workTable)
	f.a.syncTreeModel(tm, data.KindTask, workTable)
	for _, row := range tm.Flatten() {
		if row.ID == f.task.ID {
			return row
		}
	}
	t.Fatalf("task row %s is not in the Work tree", f.task.ID)
	return tree.VisibleRow{}
}

// The 13-cell strip of the fixture: 4 cells, 2 spaces, 7 cells.
var laneStripRe = regexp.MustCompile(`▪ {3} {2}▪ {6}`)

// titleAndNext returns the frame line holding the task title and the line
// below it, with their escape codes.
func titleAndNext(t *testing.T, frame string) (title, next string) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	for i, line := range lines {
		if strings.Contains(ansiRe.ReplaceAllString(line, ""), laneStripTitle) && i+1 < len(lines) {
			return line, lines[i+1]
		}
	}
	t.Fatalf("frame does not show %q:\n%s", laneStripTitle, ansiRe.ReplaceAllString(frame, ""))
	return "", ""
}

var sgrRe = regexp.MustCompile(`^\x1b\[([0-9;]*)m`)

// cellBackgrounds returns the background each drawn cell of a frame line is
// on ("" for the terminal's own), one per rune.
func cellBackgrounds(line string) []string {
	var out []string
	bg := ""
	for len(line) > 0 {
		if m := sgrRe.FindStringSubmatch(line); m != nil {
			params := strings.Split(m[1], ";")
			for i := 0; i < len(params); i++ {
				switch params[i] {
				case "", "0", "49":
					bg = ""
				case "38", "48":
					n := 2
					if i+1 < len(params) && params[i+1] == "2" {
						n = 4
					}
					if params[i] == "48" && i+n < len(params) {
						bg = strings.Join(params[i+1:i+n+1], ";")
					}
					i += n
				}
			}
			line = line[len(m[0]):]
			continue
		}
		if loc := ansiRe.FindStringIndex(line); loc != nil && loc[0] == 0 {
			line = line[loc[1]:]
			continue
		}
		_, size := utf8.DecodeRuneInString(line)
		out = append(out, bg)
		line = line[size:]
	}
	return out
}

func runeCol(s, sub string) int {
	i := strings.Index(s, sub)
	if i < 0 {
		return -1
	}
	return len([]rune(s[:i]))
}

// A task with 2 top-level lanes (3 and 6 child lanes) draws its title, then
// directly below, under the title, 4 cells + 2 spaces + 7 cells on the
// theme's status backgrounds. The row's label stays the title.
func TestTaskLaneStripUnderWorkOutlineRow(t *testing.T) {
	f := newLaneStripFixture(t)
	row := f.row(t)
	if row.Node.Label != laneStripTitle {
		t.Fatalf("label = %q, want the title alone", row.Node.Label)
	}
	if row.Node.Facts["hasTaskLaneStrip"] != true || row.Node.Facts["taskLaneRootCount"] != 2 {
		t.Fatalf("facts = %+v", row.Node.Facts)
	}
	text := ""
	for _, r := range row.Node.LabelRuns {
		text += r.Text
	}
	if want := laneStripTitle + "\n" + "▪   " + "  " + "▪      "; text != want {
		t.Fatalf("label runs = %q, want %q", text, want)
	}
	tones := map[string]bool{}
	for _, r := range row.Node.LabelRuns {
		if strings.HasPrefix(r.Tone, "lane.cell.") {
			tones[r.Tone] = true
		}
	}
	if len(tones) != 7 {
		t.Fatalf("cell tones = %v, want all 7", tones)
	}

	colours := map[string][]string{}
	for _, name := range []string{"ochazuke-dark", "ochazuke-light"} {
		setAppSetting(f.a, SetTheme, name)
		frame := redraw(f.d)
		if f.a.Shell.Theme.Name != name {
			t.Fatalf("theme = %q, want %q", f.a.Shell.Theme.Name, name)
		}
		title, next := titleAndNext(t, frame)
		plainTitle, plainNext := ansiRe.ReplaceAllString(title, ""), ansiRe.ReplaceAllString(next, "")
		if !laneStripRe.MatchString(plainNext) || strings.Count(plainNext, "▪") != 2 {
			t.Fatalf("%s: line under the title = %q, want 4 cells + 2 spaces + 7 cells", name, plainNext)
		}
		if runeCol(plainNext, "▪") != runeCol(plainTitle, laneStripTitle) {
			t.Fatalf("%s: strip is not under the title:\n%s\n%s", name, plainTitle, plainNext)
		}
		// Each of the 11 lane cells is on its status' background: 7 groups,
		// 7 backgrounds of the theme, and the 2 separator cells on none of them.
		bgs := cellBackgrounds(next)
		col := runeCol(plainNext, "▪")
		if len(bgs) != len([]rune(plainNext)) {
			t.Fatalf("%s: %d cell backgrounds for %d cells", name, len(bgs), len([]rune(plainNext)))
		}
		strip := bgs[col : col+13]
		var cells []string
		for i, bg := range strip {
			if i != 4 && i != 5 && !slices.Contains(cells, bg) {
				cells = append(cells, bg)
			}
		}
		if len(cells) != 7 || slices.Contains(cells, strip[4]) || slices.Contains(cells, strip[5]) || slices.Contains(cells, "") {
			t.Fatalf("%s: lane cell backgrounds = %q (separator on %q), want 7 distinct", name, strip, strip[4])
		}
		if first := slices.Compact(slices.Sorted(slices.Values(strip[:4]))); len(first) != 4 {
			t.Fatalf("%s: the first lane's 4 cells (running, done, review, planned) are on %q", name, strip[:4])
		}
		colours[name] = cells
		if foreign := themecheck.ForeignColours(frame, f.a.Shell.Theme); len(foreign) > 0 {
			t.Fatalf("%s: colours outside the theme: %q", name, foreign)
		}
	}
	if slices.Equal(colours["ochazuke-dark"], colours["ochazuke-light"]) {
		t.Fatalf("strip colours do not follow the theme: %q", colours["ochazuke-dark"])
	}
}

// work.taskLaneStrip off: no line under the task, the label runs untouched,
// and the facts say so.
func TestTaskLaneStripSettingOff(t *testing.T) {
	f := newLaneStripFixture(t)
	if _, next := titleAndNext(t, redraw(f.d)); !strings.Contains(next, "▪") {
		t.Fatalf("setting on: no strip under the title: %q", ansiRe.ReplaceAllString(next, ""))
	}
	setAppSetting(f.a, SetWorkTaskLaneStrip, false)
	row := f.row(t)
	if row.Node.Facts["hasTaskLaneStrip"] != false || row.Node.Facts["taskLaneRootCount"] != 2 || len(row.Node.LabelRuns) != 0 {
		t.Fatalf("setting off: facts %+v, label runs %+v", row.Node.Facts, row.Node.LabelRuns)
	}
	frame := redraw(f.d)
	if plain := ansiRe.ReplaceAllString(frame, ""); strings.Contains(plain, "▪") {
		t.Fatalf("setting off: the strip is still drawn:\n%s", plain)
	}
	// The Extras drawer's settings do not hide the strip.
	setAppSetting(f.a, SetWorkTaskLaneStrip, true)
	setAppSetting(f.a, SetWorkShowExtrasInline, false)
	if row := f.row(t); row.Node.Facts["hasTaskLaneStrip"] != true {
		t.Fatalf("extras drawer off: facts %+v", row.Node.Facts)
	}
}

// A bound page tree's task rows get the same strip, once; other rows and a
// task's detail rows get none.
func TestTaskLaneStripOnBoundTreeNodes(t *testing.T) {
	f := newLaneStripFixture(t)
	ref := f.task.Ref()
	other := core.Ref{Kind: data.KindNote, ID: "n1"}
	build := func() []tree.Node {
		return []tree.Node{
			{ID: "group:x", Label: "x", Children: []tree.Node{
				{ID: f.task.ID, Label: laneStripTitle, Ref: &ref, Children: []tree.Node{{ID: f.task.ID + "/status", Label: "status: todo", Ref: &ref}}},
				{ID: "n1", Label: "A note", Ref: &other},
			}},
		}
	}
	nodes := build()
	f.a.applyTaskLaneStripsToTreeNodes(nodes)
	f.a.applyTaskLaneStripsToTreeNodes(nodes)
	task := nodes[0].Children[0]
	want := views.AppendTaskLaneStripRuns(nil, laneStripTitle, true, f.a.recordLanes(f.task.Ref()))
	if len(want) == 0 || !slices.EqualFunc(task.LabelRuns, want, func(x, y ui.InlineRun) bool { return x.Text == y.Text && x.Tone == y.Tone }) {
		t.Fatalf("task row runs = %+v, want %+v", task.LabelRuns, want)
	}
	if task.Label != laneStripTitle || task.Facts["hasTaskLaneStrip"] != true {
		t.Fatalf("task row = %+v", task)
	}
	if len(nodes[0].LabelRuns)+len(task.Children[0].LabelRuns)+len(nodes[0].Children[1].LabelRuns) != 0 {
		t.Fatalf("a row that is not a task got a strip: %+v", nodes)
	}

	setAppSetting(f.a, SetWorkTaskLaneStrip, false)
	off := build()
	f.a.applyTaskLaneStripsToTreeNodes(off)
	if len(off[0].Children[0].LabelRuns) != 0 {
		t.Fatalf("setting off: runs = %+v", off[0].Children[0].LabelRuns)
	}
}

// A Portal nav task row draws its lane strip on the line below, and
// work.taskLaneStrip off removes it.
func TestTaskLaneStripUnderPortalNavTaskRow(t *testing.T) {
	a, d := openProjectTabOnNav(t, "tasks")
	kids, err := a.Store.Query(data.Query{Kind: data.KindTask})
	if err != nil {
		t.Fatal(err)
	}
	var child data.Record
	for _, rec := range kids.Items {
		if rec.Text("title") == "Child" {
			child = rec
		}
	}
	if child.ID == "" {
		t.Fatal("no Child task")
	}
	lane, _, err := a.Store.Create(data.CreateInput{Kind: data.KindLane, Fields: map[string]any{"title": "Lane", "task": child.Ref(), "laneStatus": "running"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range []string{"done", "planned"} {
		if _, _, err := a.Store.Create(data.CreateInput{Kind: data.KindLane, Fields: map[string]any{"title": st, "parentLane": lane.Ref(), "laneStatus": st}}, User); err != nil {
			t.Fatal(err)
		}
	}
	proj, _ := child.RefField("parent")
	a.projectCtrl().setNavSectionExpanded(proj.ID, "tasks", true)
	subID := projectNavNodePrefix + "tasks." + child.ID + views.ProjectNavSubLineSuffix
	_ = redraw(d)
	root := a.View(a.State())
	sub := root.Find(subID)
	if sub == nil {
		t.Fatalf("no sub-line under the Child nav row:\n%s", d.Frame())
	}
	if text, _ := sub.Props["text"].(string); strings.TrimLeft(text, " ") != "▪  " || sub.Focusable {
		t.Fatalf("sub-line = %q focusable %v", text, sub.Focusable)
	}
	if foreign := themecheck.ForeignColours(redraw(d), a.Shell.Theme); len(foreign) > 0 {
		t.Fatalf("colours outside the theme: %q", foreign)
	}
	setAppSetting(a, SetWorkTaskLaneStrip, false)
	_ = redraw(d)
	if root := a.View(a.State()); root.Find(subID) != nil {
		t.Fatal("setting off: the nav sub-line is still drawn")
	}
}

// A parent task's strip and lane count leave out the lanes its child task
// owns (a lane linked to both, and a child lane under the parent's lane);
// the child task draws them.
func TestTaskLaneStripChildMostOwnerWins(t *testing.T) {
	f := newLaneStripFixture(t)
	mk := func(kind string, fields map[string]any) data.Record {
		t.Helper()
		rec, _, err := f.a.Store.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
		if err != nil {
			t.Fatal(err)
		}
		return *rec
	}
	child := mk(data.KindTask, map[string]any{"title": "Child item", "parent": f.task.Ref()})
	both := mk(data.KindLane, map[string]any{"title": "Both", "task": child.Ref(), "laneStatus": "running"})
	if _, _, err := f.a.Store.Relate(data.RelateInput{From: both.Ref(), Kind: data.RelTrack, To: f.task.Ref()}, User); err != nil {
		t.Fatal(err)
	}
	first := f.a.recordLanes(f.task.Ref())[0]
	mk(data.KindLane, map[string]any{"title": "Under first", "parentLane": first.Ref, "task": child.Ref(), "laneStatus": "review"})

	titles := func(lanes []data.WorkExtraLane) []string {
		var out []string
		for _, l := range lanes {
			out = append(out, l.Title)
		}
		return out
	}
	parentLanes := f.a.recordLanes(f.task.Ref())
	if got := titles(parentLanes); !slices.Equal(got, []string{"First", "Second"}) || len(parentLanes[0].Children) != 3 {
		t.Fatalf("parent lanes = %q with %d under First, want the fixture's own", got, len(parentLanes[0].Children))
	}
	if got := titles(f.a.recordLanes(child.Ref())); !slices.Equal(got, []string{"Both", "Under first"}) {
		t.Fatalf("child lanes = %q", got)
	}
	// The parent row is as the fixture drew it: 2 roots, 11 lanes, same strip.
	row := f.row(t)
	if row.Node.Facts["taskLaneRootCount"] != 2 || row.Node.Facts["extraLaneCount"] != 11 {
		t.Fatalf("parent facts = %+v", row.Node.Facts)
	}
	if _, next := titleAndNext(t, redraw(f.d)); !laneStripRe.MatchString(ansiRe.ReplaceAllString(next, "")) {
		t.Fatalf("parent strip = %q", ansiRe.ReplaceAllString(next, ""))
	}
	if n := f.a.workExtras()[child.ID].LaneCount(); n != 2 {
		t.Fatalf("child lane count = %d, want 2", n)
	}
	want := views.AppendTaskLaneStripRuns(nil, "Child item", true, f.a.recordLanes(child.Ref()))
	text := ""
	for _, r := range want {
		text += r.Text
	}
	if text != "Child item\n▪  ▪" {
		t.Fatalf("child strip = %q", text)
	}
}
