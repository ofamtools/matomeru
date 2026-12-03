package data

import (
	"path/filepath"
	"testing"

	"ofam.dev/ochazuke/core"
)

func gutterGlyphs(cells []WorkGutterCell) string {
	out := ""
	for _, c := range cells {
		out += c.Glyph
	}
	return out
}

// Every column projects independently: one cell each, blank when it has
// nothing to say, with the stated precedence inside a column.
func TestWorkGutterCells(t *testing.T) {
	// The Work default: its own columns, with the flags group standing for
	// the default flag columns.
	defaultCols := ExpandGutterColumns([]string{WorkGutterAttention, WorkGutterRefinement, WorkGutterPipeline, WorkGutterFlags, WorkGutterSubtasks}, FlagGutterColumnNames())
	for _, tc := range []struct {
		name string
		in   WorkGutterInput
		want string
	}{
		{"legacy refined", WorkGutterInput{WorkMarkInput: WorkMarkInput{Readiness: ReadinessRefined}}, " ◆     "},
		{"raw", WorkGutterInput{WorkMarkInput: WorkMarkInput{Readiness: ReadinessRaw}}, " ≈     "},
		{"idea", WorkGutterInput{WorkMarkInput: WorkMarkInput{Readiness: ReadinessIdea}}, " ◇     "},
		{"queued proposal keeps both", WorkGutterInput{WorkMarkInput: WorkMarkInput{Readiness: ReadinessProposed, Queued: true}}, " ✦◎    "},
		{"unread note is no longer overwritten", WorkGutterInput{WorkMarkInput: WorkMarkInput{Readiness: ReadinessRaw, Queued: true}, UnreadAgentNotes: 2}, "•≈◎    "},
		{"needs you over unread", WorkGutterInput{WorkMarkInput: WorkMarkInput{NeedsYou: true}, UnreadAgentNotes: 1}, "!◆     "},
		{"blocked and needs you keeps !", WorkGutterInput{WorkMarkInput: WorkMarkInput{WorkStatus: "blocked", LaneStates: []string{"pushback"}}}, "!◆     "},
		{"running over sent, queued and done", WorkGutterInput{WorkMarkInput: WorkMarkInput{WorkStatus: "done", Queued: true, Dispatched: true, AgentWorking: true, OwnerReviewed: true}}, " ◆●    "},
		{"sent over queued", WorkGutterInput{WorkMarkInput: WorkMarkInput{Queued: true, Dispatched: true}}, " ◆◐    "},
		{"done", WorkGutterInput{WorkMarkInput: WorkMarkInput{WorkStatus: "cancelled", OwnerReviewed: true}}, " ◆✓    "},
		{"starred, pinned and archived show together", WorkGutterInput{Starred: true, Pinned: true, Snoozed: true, Archived: true}, " ◆ ★⌖▣ "},
		{"pinned", WorkGutterInput{Pinned: true}, " ◆  ⌖  "},
		{"archived", WorkGutterInput{Archived: true}, " ◆   ▣ "},
		{"subtasks are blank until folded", WorkGutterInput{HasSubtasks: true}, " ◆     "},
	} {
		cells := WorkGutterCells(tc.in, defaultCols, "")
		if got := gutterGlyphs(cells); got != tc.want || len(cells) != 7 {
			t.Errorf("%s: gutter = %q (%d cells), want %q", tc.name, got, len(cells), tc.want)
		}
	}
	sub := WorkGutterCells(WorkGutterInput{HasSubtasks: true}, []string{WorkGutterSubtasks}, "")[0]
	if sub.Glyph != WorkGutterBlank || sub.CollapsedGlyph != "+" || sub.CollapsedTone != "accent" {
		t.Fatalf("subtasks cell = %+v, want blank with a folded +", sub)
	}
	if leaf := WorkGutterCells(WorkGutterInput{}, []string{WorkGutterSubtasks}, "")[0]; leaf.Glyph != WorkGutterBlank || leaf.CollapsedGlyph != "" {
		t.Fatalf("leaf subtasks cell = %+v, want blank", leaf)
	}
	// Chosen columns keep their order; unknown names are skipped.
	if got := gutterGlyphs(WorkGutterCells(WorkGutterInput{WorkMarkInput: WorkMarkInput{Queued: true}}, []string{"pipeline", "nope", "refinement"}, "")); got != "◎◆" {
		t.Fatalf("chosen columns = %q", got)
	}
	// The pipeline cell yields to a status icon that already draws its glyph,
	// and keeps its key; the attention column never yields.
	done := WorkGutterInput{WorkMarkInput: WorkMarkInput{WorkStatus: "done", OwnerReviewed: true}}
	if cells := WorkGutterCells(done, defaultCols, "✓"); gutterGlyphs(cells) != " ◆     " || WorkGutterKey(cells, WorkGutterPipeline) != "done" {
		t.Fatalf("deduped done = %q key %q", gutterGlyphs(cells), WorkGutterKey(cells, WorkGutterPipeline))
	}
	if cells := WorkGutterCells(WorkGutterInput{WorkMarkInput: WorkMarkInput{NeedsYou: true, WorkStatus: "blocked"}}, defaultCols, "!"); gutterGlyphs(cells) != "!◆     " {
		t.Fatalf("needs-you beside the blocked icon = %q, want the ! kept", gutterGlyphs(cells))
	}
	if names := WorkGutterColumnNames(); len(names) != 8 || names[0] != WorkGutterAttention || names[7] != WorkGutterSubtasks {
		t.Fatalf("column order = %v", names)
	}
}

// A task that leaves idea readiness drops the legacy idea markers, so it is
// never shown as raw while still refused as an idea.
func TestSetTaskReadinessClearsLegacyIdeaMarkers(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	actor := core.Actor{Kind: "user", ID: "owner"}
	legacy, _, err := s.Create(CreateInput{Kind: KindTask, Fields: map[string]any{"title": "Old idea", "workStatus": IdeaMarker, IdeaMarker: true}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if !IsIdea(*legacy) {
		t.Fatal("fixture is not a legacy idea")
	}
	if _, err := s.SetTaskReadiness([]core.Ref{legacy.Ref()}, ReadinessRaw, actor); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(legacy.Ref())
	if err != nil || IsIdea(*got) || Readiness(*got) != ReadinessRaw || !CanRefine(*got) || got.Text("workStatus") != "todo" {
		t.Fatalf("after raw: %+v (%v), want a plain raw todo task", got.Fields, err)
	}
	// Marking it an idea again by readiness leaves the status alone.
	if _, err := s.SetTaskReadiness([]core.Ref{legacy.Ref()}, ReadinessIdea, actor); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(legacy.Ref()); !IsIdea(*got) || got.Text("workStatus") != "todo" {
		t.Fatalf("after idea: %+v", got.Fields)
	}
}
