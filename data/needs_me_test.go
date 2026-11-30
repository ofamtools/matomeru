package data

import (
	"reflect"
	"testing"
	"time"

	"ofam.dev/ochazuke/core"
)

func TestNeedsMe(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	rec := func(kind, id string, fields map[string]any) Record {
		return Record{Kind: kind, ID: id, Fields: fields, UpdatedAt: now}
	}
	task := rec(KindTask, "task", map[string]any{"title": "Task", "agentStatus": AgentStatusNeedsYou, "agentDispatchedPane": core.Ref{Kind: KindPane, ID: "pane"}})
	lane := rec(KindLane, "lane", map[string]any{"title": "Lane", "task": task.Ref(), "laneStatus": "review"})
	question := rec(KindQuestion, "question", map[string]any{"prompt": "Choose API", "status": "open", "task": task.Ref()})
	pane := rec(KindPane, "pane", map[string]any{"title": "Agent", "runStatus": "needs_input"})
	for _, tc := range []struct {
		name             string
		in               NeedsMeInput
		reason, kind, id string
	}{
		{"agent", NeedsMeInput{Tasks: []Record{task}}, "agent needs you", KindPane, "pane"},
		{"question", NeedsMeInput{Questions: []Record{question}}, "open question", KindQuestion, "question"},
		{"review", NeedsMeInput{Lanes: []Record{lane}}, "review ready", KindLane, "lane"},
		{"input", NeedsMeInput{Panes: []Record{pane}}, "waiting for input", KindPane, "pane"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := NeedsMe(tc.in)
			if len(got) != 1 || got[0].Reason != tc.reason || got[0].TargetKind != tc.kind || got[0].TargetID != tc.id || !got[0].Since.Equal(now) {
				t.Fatalf("NeedsMe = %+v", got)
			}
		})
	}
	for _, status := range []string{"gate_api", "pushback"} {
		l := lane
		l.Fields = map[string]any{"laneStatus": status}
		if got := NeedsMe(NeedsMeInput{Lanes: []Record{l}}); len(got) != 1 || got[0].Reason == "" {
			t.Fatalf("%s = %+v", status, got)
		}
	}
	done := rec(KindTask, "done", map[string]any{"workStatus": "done"})
	tracked := lane
	tracked.Fields = map[string]any{"laneStatus": "review"}
	linked := NeedsMeInput{Tasks: []Record{done}, Lanes: []Record{tracked}, Relations: []Relation{{From: tracked.Ref(), Kind: RelTrack, To: done.Ref()}}}
	got := NeedsMe(linked)
	if len(got) != 2 || got[1].Ref != done.Ref() || got[1].Reason != "finished · not reviewed" {
		t.Fatalf("done via track = %+v", got)
	}
	done.Fields[FieldOwnerReviewedAt] = now.Format(time.RFC3339)
	// Reviewing the task settles its lane's "review ready" entry as well.
	if got := NeedsMe(linked); len(got) != 0 {
		t.Fatalf("reviewed task still needs review: %+v", got)
	}

	unlinked := question
	unlinked.Fields = map[string]any{"prompt": "Question", "status": "open"}
	for _, rel := range []Relation{{From: unlinked.Ref(), Kind: RelAbout, To: task.Ref()}, {From: task.Ref(), Kind: RelAbout, To: unlinked.Ref()}} {
		if got := NeedsMe(NeedsMeInput{Questions: []Record{unlinked}, Relations: []Relation{rel, rel}}); len(got) != 1 {
			t.Fatalf("about linkage = %+v", got)
		}
	}
	if got := NeedsMe(NeedsMeInput{Questions: []Record{unlinked}}); len(got) != 0 {
		t.Fatalf("unlinked question included: %+v", got)
	}
	archived := pane
	archived.ArchiveStatus = "archived"
	answered := question
	answered.Fields = map[string]any{"status": "answered", "task": task.Ref()}
	inactive := lane
	inactive.Fields = map[string]any{"laneStatus": "running"}
	if got := NeedsMe(NeedsMeInput{Panes: []Record{archived}, Questions: []Record{answered}, Lanes: []Record{inactive}}); len(got) != 0 {
		t.Fatalf("inactive entries: %+v", got)
	}
	old := question
	old.UpdatedAt = now.Add(-time.Hour)
	ordered := NeedsMe(NeedsMeInput{Tasks: []Record{task}, Questions: []Record{old}, Lanes: []Record{lane}, Panes: []Record{pane}})
	if ordered[0].Ref != question.Ref() {
		t.Fatalf("oldest not first: %+v", ordered)
	}
	if again := NeedsMe(NeedsMeInput{Tasks: []Record{task}, Questions: []Record{old}, Lanes: []Record{lane}, Panes: []Record{pane}}); !reflect.DeepEqual(ordered, again) {
		t.Fatal("unstable ordering")
	}
}
