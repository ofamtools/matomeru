package views

import (
	"reflect"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/ui"
)

func stripLanes(status string, children ...string) data.WorkExtraLane {
	l := data.WorkExtraLane{Status: status}
	for _, c := range children {
		l.Children = append(l.Children, data.WorkExtraLane{Status: c})
	}
	return l
}

func stripText(runs []ui.InlineRun) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

func TestTaskLaneStripRunsWidths(t *testing.T) {
	if got := TaskLaneStripRuns(nil); got != nil {
		t.Fatalf("no lanes = %+v, want nil", got)
	}
	one := TaskLaneStripRuns([]data.WorkExtraLane{stripLanes("running")})
	if want := []ui.InlineRun{{Text: "▪", Tone: LaneCellRunning}}; !reflect.DeepEqual(one, want) {
		t.Fatalf("one lane, no children = %+v, want %+v", one, want)
	}

	// The owner's example: 3 children and 6 children draw 4 cells, 2 spaces,
	// 7 cells.
	got := TaskLaneStripRuns([]data.WorkExtraLane{
		stripLanes("running", "done", "review", "planned"),
		stripLanes("parked", "merged", "cancelled", "designing", "working", "planning", "blocked"),
	})
	want := []ui.InlineRun{
		{Text: "▪", Tone: LaneCellRunning},
		{Text: " ", Tone: LaneCellDone}, {Text: " ", Tone: LaneCellReview}, {Text: " ", Tone: LaneCellPlanned},
		{Text: "  "},
		{Text: "▪", Tone: LaneCellParked},
		{Text: " ", Tone: LaneCellDone}, {Text: " ", Tone: LaneCellCancelled}, {Text: " ", Tone: LaneCellNeutral},
		{Text: " ", Tone: LaneCellRunning}, {Text: " ", Tone: LaneCellPlanned}, {Text: " ", Tone: LaneCellCancelled},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("strip runs =\n%+v\nwant\n%+v", got, want)
	}
	text := stripText(got)
	if text != "▪   "+"  "+"▪      " || len([]rune(text)) != 13 {
		t.Fatalf("strip text = %q (%d cells), want 4 cells + 2 spaces + 7 cells", text, len([]rune(text)))
	}

	// A new child lane adds one cell on the right of its block only.
	grown := TaskLaneStripRuns([]data.WorkExtraLane{stripLanes("running"), stripLanes("done")})
	if stripText(grown) != "▪  ▪" {
		t.Fatalf("two childless lanes = %q", stripText(grown))
	}
	grown = TaskLaneStripRuns([]data.WorkExtraLane{stripLanes("running", "planned"), stripLanes("done")})
	if stripText(grown) != "▪   ▪" {
		t.Fatalf("after one child lane = %q", stripText(grown))
	}
}

func TestTaskLaneStripRunsWalksGrandchildrenDepthFirst(t *testing.T) {
	root := stripLanes("running", "review", "parked")
	root.Children[0].Children = []data.WorkExtraLane{stripLanes("done", "cancelled")}
	got := TaskLaneStripRuns([]data.WorkExtraLane{root})
	want := []ui.InlineRun{
		{Text: "▪", Tone: LaneCellRunning},
		{Text: " ", Tone: LaneCellReview},
		{Text: " ", Tone: LaneCellDone},
		{Text: " ", Tone: LaneCellCancelled},
		{Text: " ", Tone: LaneCellParked},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("nested strip =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLaneCellToneSevenStatusGroups(t *testing.T) {
	groups := map[string][]string{
		LaneCellNeutral:   {"", "designing", "rewriting", "no-such-status"},
		LaneCellPlanned:   {"planned", "planning"},
		LaneCellRunning:   {"running", "working", "active", " Running "},
		LaneCellReview:    {"review"},
		LaneCellDone:      {"done", "merged"},
		LaneCellParked:    {"parked"},
		LaneCellCancelled: {"cancelled", "canceled", "blocked"},
	}
	if len(groups) != 7 {
		t.Fatalf("%d tones, want 7 distinct", len(groups))
	}
	for tone, statuses := range groups {
		if !strings.HasPrefix(tone, "lane.cell.") {
			t.Errorf("tone %q is not a lane.cell.* tone", tone)
		}
		for _, st := range statuses {
			if got := LaneCellTone(st); got != tone {
				t.Errorf("LaneCellTone(%q) = %q, want %q", st, got, tone)
			}
		}
	}
}

func TestAppendTaskLaneStripRuns(t *testing.T) {
	base := []ui.InlineRun{{Text: "kept"}}
	if got := AppendTaskLaneStripRuns(base, "Title", true, nil); !reflect.DeepEqual(got, base) {
		t.Fatalf("no lanes changed the runs: %+v", got)
	}
	if got := AppendTaskLaneStripRuns(nil, "Title", true, nil); got != nil {
		t.Fatalf("no lanes, no base = %+v, want nil", got)
	}
	lanes := []data.WorkExtraLane{stripLanes("running", "done")}
	strip := []ui.InlineRun{{Text: "\n"}, {Text: "▪", Tone: LaneCellRunning}, {Text: " ", Tone: LaneCellDone}}

	plain := AppendTaskLaneStripRuns(nil, "a *b*", false, lanes)
	if want := append([]ui.InlineRun{{Text: "a *b*"}}, strip...); !reflect.DeepEqual(plain, want) {
		t.Fatalf("plain label = %+v, want %+v", plain, want)
	}
	md := AppendTaskLaneStripRuns(nil, "a *b*", true, lanes)
	if want := append(ui.MarkdownInlineRuns("a *b*"), strip...); !reflect.DeepEqual(md, want) {
		t.Fatalf("markdown label = %+v, want %+v", md, want)
	}
	kept := AppendTaskLaneStripRuns(base, "ignored", true, lanes)
	if want := append([]ui.InlineRun{{Text: "kept"}}, strip...); !reflect.DeepEqual(kept, want) || len(base) != 1 {
		t.Fatalf("given runs = %+v, want %+v", kept, want)
	}
}
