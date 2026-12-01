package data

import (
	"testing"

	"ofam.dev/ochazuke/core"
)

var lineageOwner = core.Actor{Kind: "user", ID: "owner"}

// testPromptSchema is a prompt-shaped noun registered by these tests only, so
// lineage stays independent of which nouns ship in data/nouns.
var testPromptSchema = Schema{
	Kind: "lineage.prompt", Title: "Prompt", Plural: "Prompts", SummaryField: "title",
	Fields: []FieldSpec{
		{Name: "title", Type: core.ParamString},
		{Name: "body", Type: core.ParamString, ShowFormat: ShowFormatMarkdown},
		{Name: "task", Type: core.ParamRef, RefKinds: []string{KindTask}},
	},
}

func openLineageStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	s.Registry().Register(testPromptSchema)
	return s
}

func mustCreate(t *testing.T, s *Store, kind string, fields map[string]any) *Record {
	t.Helper()
	rec, _, err := s.Create(CreateInput{Kind: kind, Fields: fields}, lineageOwner)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func mustRelate(t *testing.T, s *Store, from core.Ref, kind string, to core.Ref) {
	t.Helper()
	if _, _, err := s.Relate(RelateInput{From: from, Kind: kind, To: to}, lineageOwner); err != nil {
		t.Fatal(err)
	}
}

func ancestorIDs(recs []Record) []string {
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = r.ID
	}
	return out
}

func TestTaskAncestorsOrderAndEdges(t *testing.T) {
	s := openLineageStore(t)
	proj := mustCreate(t, s, KindTask, map[string]any{"title": "P"})
	feat := mustCreate(t, s, KindTask, map[string]any{"title": "F", "parent": proj.Ref()})
	leaf := mustCreate(t, s, KindTask, map[string]any{"title": "L", "parent": feat.Ref()})

	if got := ancestorIDs(s.TaskAncestors(leaf.ID)); len(got) != 3 || got[0] != leaf.ID || got[2] != proj.ID {
		t.Fatalf("TaskAncestors(leaf) = %v, want [leaf feat proj]", got)
	}
	if got := s.TaskAncestors("missing"); got != nil {
		t.Fatalf("TaskAncestors(missing) = %v, want nil", got)
	}

	// A dangling parent: RootTaskID keeps the start, RootProjectID names the
	// missing parent, exactly as the two walks did before they were unified.
	orphan := mustCreate(t, s, KindTask, map[string]any{"title": "O", "parent": core.Ref{Kind: KindTask, ID: "gone"}})
	if got := s.RootTaskID(orphan.ID); got != orphan.ID {
		t.Fatalf("RootTaskID(orphan) = %q, want %q", got, orphan.ID)
	}
	if got := s.RootProjectID(orphan.ID); got != "gone" {
		t.Fatalf("RootProjectID(orphan) = %q, want gone", got)
	}

	// A cycle a -> b -> a ends the walk.
	a := mustCreate(t, s, KindTask, map[string]any{"title": "A"})
	b := mustCreate(t, s, KindTask, map[string]any{"title": "B", "parent": a.Ref()})
	if _, _, err := s.Patch(PatchInput{Ref: a.Ref(), Fields: map[string]any{"parent": b.Ref()}}, lineageOwner); err != nil {
		t.Fatal(err)
	}
	if got := ancestorIDs(s.TaskAncestors(a.ID)); len(got) != 2 {
		t.Fatalf("TaskAncestors(cycle) = %v, want 2 records", got)
	}
	if got := s.RootTaskID(a.ID); got != a.ID {
		t.Fatalf("RootTaskID(cycle) = %q, want %q", got, a.ID)
	}
	if got := s.RootProjectID(a.ID); got != b.ID {
		t.Fatalf("RootProjectID(cycle) = %q, want %q", got, b.ID)
	}
	if got := s.RootProjectID(""); got != "" {
		t.Fatalf("RootProjectID(\"\") = %q", got)
	}
}

func TestResolvePromptAnchorAndContext(t *testing.T) {
	s := openLineageStore(t)
	proj := mustCreate(t, s, KindTask, map[string]any{"title": "P", "defaultDir": "/src/p", "repo": "org/p", "defaultHarness": "claude"})
	feat := mustCreate(t, s, KindTask, map[string]any{"title": "F", "parent": proj.Ref(), "defaultDir": "/src/p/feat"})
	leaf := mustCreate(t, s, KindTask, map[string]any{"title": "L", "parent": feat.Ref()})
	other := mustCreate(t, s, KindTask, map[string]any{"title": "Other project"})
	note := mustCreate(t, s, KindNote, map[string]any{"title": "n", "body": "note body", "task": leaf.Ref()})
	otherNote := mustCreate(t, s, KindNote, map[string]any{"title": "n2", "task": other.Ref()})

	// 1. The prompt's own task field wins.
	direct := mustCreate(t, s, testPromptSchema.Kind, map[string]any{"title": "d", "task": feat.Ref()})
	mustRelate(t, s, direct.Ref(), RelDerivedFrom, note.Ref())
	if got, ok := s.ResolvePromptAnchor(*direct); !ok || got != feat.Ref() {
		t.Fatalf("direct anchor = %v %v, want %v", got, ok, feat.Ref())
	}

	// 2. A note source contributes its schema-declared task ref.
	viaNote := mustCreate(t, s, testPromptSchema.Kind, map[string]any{"title": "v"})
	mustRelate(t, s, viaNote.Ref(), RelDerivedFrom, note.Ref())
	if got, ok := s.ResolvePromptAnchor(*viaNote); !ok || got != leaf.Ref() {
		t.Fatalf("note anchor = %v %v, want %v", got, ok, leaf.Ref())
	}
	ctx, ok := s.ResolvePromptContext(*viaNote)
	if !ok || ctx.Project != proj.Ref() || ctx.DefaultDir() != "/src/p/feat" || ctx.Repo() != "org/p" || ctx.DefaultHarness() != "claude" {
		t.Fatalf("context = %+v %v", ctx, ok)
	}

	// 3. A prompt derived from a prompt recurses; a lineage cycle ends.
	chained := mustCreate(t, s, testPromptSchema.Kind, map[string]any{"title": "c"})
	mustRelate(t, s, chained.Ref(), RelDerivedFrom, viaNote.Ref())
	mustRelate(t, s, viaNote.Ref(), RelDerivedFrom, chained.Ref())
	if got, ok := s.ResolvePromptAnchor(*chained); !ok || got != leaf.Ref() {
		t.Fatalf("chained anchor = %v %v, want %v", got, ok, leaf.Ref())
	}

	// 4. A task source in the same project keeps the first anchor.
	same := mustCreate(t, s, testPromptSchema.Kind, map[string]any{"title": "s"})
	mustRelate(t, s, same.Ref(), RelDerivedFrom, proj.Ref())
	mustRelate(t, s, same.Ref(), RelDerivedFrom, note.Ref())
	if got, ok := s.ResolvePromptAnchor(*same); !ok || got != proj.Ref() {
		t.Fatalf("same-project anchor = %v %v, want %v", got, ok, proj.Ref())
	}

	// 5. Mixed projects and no sources resolve to nothing.
	mixed := mustCreate(t, s, testPromptSchema.Kind, map[string]any{"title": "m"})
	mustRelate(t, s, mixed.Ref(), RelDerivedFrom, note.Ref())
	mustRelate(t, s, mixed.Ref(), RelDerivedFrom, otherNote.Ref())
	if got, ok := s.ResolvePromptAnchor(*mixed); ok {
		t.Fatalf("mixed anchor = %v, want none", got)
	}
	bare := mustCreate(t, s, testPromptSchema.Kind, map[string]any{"title": "b"})
	if _, ok := s.ResolvePromptContext(*bare); ok {
		t.Fatal("bare prompt resolved a context")
	}
}
