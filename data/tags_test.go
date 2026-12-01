package data

import (
	"reflect"
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestTagNormalizeAndSplit(t *testing.T) {
	for raw, want := range map[string]string{
		"  #UX  ": "ux", "Needs  Review": "needs-review", "## p0": "p0", "#": "", "": "",
	} {
		if got := NormalizeTagName(raw); got != want {
			t.Errorf("NormalizeTagName(%q) = %q, want %q", raw, got, want)
		}
	}
	if got := SplitTagNames("ux, #P0,,ux , needs review"); !reflect.DeepEqual(got, []string{"ux", "p0", "needs-review"}) {
		t.Errorf("SplitTagNames = %v", got)
	}
}

func TestTagEnsureAllAndByRef(t *testing.T) {
	s := openTest(t)
	task := create(t, s, KindTask, map[string]any{"title": "a task"})
	note := create(t, s, KindNote, map[string]any{"title": "a note"})
	bare := create(t, s, KindNote, map[string]any{"title": "untagged"})

	// EnsureTag makes the tag a real record once, under its slug.
	first, err := s.EnsureTag(" #Deep Work ", owner)
	if err != nil || first.Kind != KindTag || first.ID != "deep-work" || first.Text("name") != "deep-work" {
		t.Fatalf("EnsureTag = %+v, %v", first, err)
	}
	if again, err := s.EnsureTag("deep work", owner); err != nil || again.ChangeSetNumber != first.ChangeSetNumber {
		t.Fatalf("EnsureTag twice = %+v, %v (first %+v)", again, err, first)
	}
	if _, err := s.EnsureTag(" # ", owner); err == nil {
		t.Fatal("EnsureTag accepted an empty name")
	}

	// Tag stores the slug and creates the tag record; tagging twice writes nothing.
	for _, in := range []struct {
		ref core.Ref
		tag string
	}{{task.Ref(), "#UX"}, {task.Ref(), "p0"}, {note.Ref(), "ux"}} {
		if cs, err := s.Tag(in.ref, in.tag, owner); err != nil || cs == nil {
			t.Fatalf("Tag(%v, %q) = %+v, %v", in.ref, in.tag, cs, err)
		}
	}
	if cs, err := s.Tag(task.Ref(), "UX", owner); err != nil || cs != nil {
		t.Fatalf("tagging twice = %+v, %v", cs, err)
	}
	if rec, err := s.Get(core.Ref{Kind: KindTag, ID: "ux"}); err != nil || rec.Text("name") != "ux" {
		t.Fatalf("tag record of ux = %+v, %v", rec, err)
	}
	// A tag stored before tags had records still counts and still comes off.
	if _, _, err := s.Relate(RelateInput{From: note.Ref(), Kind: RelTag, To: core.Ref{Kind: KindTag, ID: "Legacy"}}, owner); err != nil {
		t.Fatal(err)
	}

	all, err := s.AllTags()
	want := []TagSummary{{"ux", 2}, {"Legacy", 1}, {"p0", 1}, {"deep-work", 0}}
	if err != nil || !reflect.DeepEqual(all, want) {
		t.Fatalf("AllTags = %+v, %v, want %+v", all, err, want)
	}

	byRef, err := s.TagsByRef([]core.Ref{task.Ref(), note.Ref(), bare.Ref()})
	wantByRef := map[core.Ref][]string{task.Ref(): {"ux", "p0"}, note.Ref(): {"ux", "Legacy"}}
	if err != nil || !reflect.DeepEqual(byRef, wantByRef) {
		t.Fatalf("TagsByRef = %v, %v, want %v", byRef, err, wantByRef)
	}
	if none, err := s.TagsByRef(nil); err != nil || len(none) != 0 {
		t.Fatalf("TagsByRef(nil) = %v, %v", none, err)
	}

	// The tag's incoming relations are every record it tags, across nouns.
	if rels, err := s.Related(core.Ref{Kind: KindTag, ID: "ux"}, RelTag, Incoming); err != nil || len(rels) != 2 {
		t.Fatalf("records tagged ux = %+v, %v", rels, err)
	}

	for _, tag := range []string{"#UX", "Legacy"} {
		if cs, err := s.Untag(note.Ref(), tag, owner); err != nil || cs == nil {
			t.Fatalf("Untag(%q) = %+v, %v", tag, cs, err)
		}
	}
	if tags, _ := s.Tags(note.Ref()); len(tags) != 0 {
		t.Fatalf("tags left on the note: %v", tags)
	}
}
