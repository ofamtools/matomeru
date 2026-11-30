package data

import (
	"reflect"
	"testing"
)

func TestDeriveWorkMark(t *testing.T) {
	tests := []struct {
		name       string
		in         WorkMarkInput
		key        string
		unreviewed bool
	}{
		{"explicit attention wins", WorkMarkInput{NeedsYou: true, LaneStates: []string{"running"}, Dispatched: true, Queued: true, Readiness: "proposed"}, "needs-you", false},
		{"API gate wins", WorkMarkInput{LaneStates: []string{"running", "gate_api"}}, "needs-you", false},
		{"pushback wins", WorkMarkInput{LaneStates: []string{"running", "pushback"}}, "needs-you", false},
		{"done awaiting review wins", WorkMarkInput{WorkStatus: "done", LaneStates: []string{"running", "review"}}, "needs-you", false},
		{"running beats sent", WorkMarkInput{LaneStates: []string{"planned", "running"}, Dispatched: true, Queued: true, Readiness: "raw"}, "running", false},
		{"agent working is running without a lane", WorkMarkInput{AgentWorking: true, Queued: true}, "running", false},
		{"sent beats queued", WorkMarkInput{Dispatched: true, Queued: true, Readiness: "idea"}, "sent", false},
		{"queued beats readiness", WorkMarkInput{Queued: true, Readiness: "proposed"}, "queued", false},
		{"proposal", WorkMarkInput{Readiness: "proposed"}, "proposal", false},
		{"raw", WorkMarkInput{Readiness: "raw"}, "raw", false},
		{"idea", WorkMarkInput{Readiness: "idea"}, "idea", false},
		{"done reviewed", WorkMarkInput{WorkStatus: "done", OwnerReviewed: true, LaneStates: []string{"review"}}, "done", false},
		{"done unreviewed", WorkMarkInput{WorkStatus: "done"}, "done", true},
		{"done beats proposed and queue", WorkMarkInput{WorkStatus: "done", Readiness: "proposed", Queued: true}, "done", true},
		{"done beats raw", WorkMarkInput{WorkStatus: "done", Readiness: "raw"}, "done", true},
		{"done beats idea", WorkMarkInput{WorkStatus: "done", Readiness: "idea"}, "done", true},
		{"cancelled beats readiness and queue", WorkMarkInput{WorkStatus: "cancelled", Readiness: "idea", Queued: true, OwnerReviewed: true}, "done", false},
		{"cancelled unreviewed", WorkMarkInput{WorkStatus: "cancelled", LaneStates: []string{"review"}}, "done", true},
		{"running beats completion", WorkMarkInput{WorkStatus: "done", LaneStates: []string{"running"}}, "running", false},
		{"sent beats completion", WorkMarkInput{WorkStatus: "done", Dispatched: true}, "sent", false},
		{"default readiness", WorkMarkInput{}, "ready", false},
		{"refined", WorkMarkInput{Readiness: "refined", WorkStatus: "todo"}, "ready", false},
		{"unknown readiness falls back", WorkMarkInput{Readiness: "future"}, "ready", false},
		{"inactive lanes do not imply running", WorkMarkInput{WorkStatus: "active", LaneStates: []string{"planned", "review", "merged", "done", "parked", "cancelled"}}, "ready", false},
		{"blocked alone does not imply attention", WorkMarkInput{WorkStatus: "blocked"}, "ready", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DeriveWorkMark(tt.in)
			if got.Key != tt.key || got.Unreviewed != tt.unreviewed {
				t.Fatalf("DeriveWorkMark(%+v) = %+v, want key %q, unreviewed %t", tt.in, got, tt.key, tt.unreviewed)
			}
		})
	}
}

func TestWorkMarkCatalogAndTheme(t *testing.T) {
	want := []WorkMark{
		{Glyph: "!", Key: "needs-you", Tone: "work.mark.needs", Label: "Needs you", Meaning: "Waiting on you: agent question, API gate, pushback or review"},
		{Glyph: "●", Key: "running", Tone: "work.mark.running", Label: "Running", Meaning: "Picked up by an agent in a pane"},
		{Glyph: "◐", Key: "sent", Tone: "work.mark.sent", Label: "Sent", Meaning: "Dispatched; awaiting pickup"},
		{Glyph: "◎", Key: "queued", Tone: "work.mark.queued", Label: "Queued", Meaning: "Waiting for the next queue tick"},
		{Glyph: "✓", Key: "done", Tone: "work.mark.done", Label: "Done", Meaning: "Done or cancelled; ◦ = unreviewed"},
		{Glyph: "✦", Key: "proposal", Tone: "work.mark.proposal", Label: "Proposal", Meaning: "Refiner proposal"},
		{Glyph: "≈", Key: "raw", Tone: "work.mark.raw", Label: "Raw", Meaning: "Raw brain-dump"},
		{Glyph: "◇", Key: "idea", Tone: "work.mark.idea", Label: "Idea", Meaning: "Idea; agents locked out"},
		{Glyph: "○", Key: "ready", Tone: "work.mark.ready", Label: "Ready", Meaning: "Refined backlog"},
	}
	if got := WorkMarkCatalog(); !reflect.DeepEqual(got, want) {
		t.Fatalf("catalog = %+v, want %+v", got, want)
	}
	wantColors := map[string]string{
		"work.mark.needs": "#e0af68", "work.mark.running": "#9ece6a",
		"work.mark.sent": "#7dcfff", "work.mark.queued": "#7aa2f7",
		"work.mark.done": "#5e8050", "work.mark.proposal": "#e0af68",
		"work.mark.raw": "#f7768e", "work.mark.idea": "#bb9af7", "work.mark.ready": "#727d9e",
	}
	if got := DefaultWorkMarkTheme(); !reflect.DeepEqual(got, wantColors) {
		t.Fatalf("theme = %v, want %v", got, wantColors)
	}
	WorkMarkCatalog()[0].Glyph = "changed"
	DefaultWorkMarkTheme()["work.mark.needs"] = "changed"
	if !reflect.DeepEqual(WorkMarkCatalog(), want) || !reflect.DeepEqual(DefaultWorkMarkTheme(), wantColors) {
		t.Fatal("editing returned catalog/theme changed the defaults")
	}
}
