package data

import (
	"errors"
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

// The universal properties are one list, merged into every noun's schema.
func TestUniversalFieldsAreOneSchema(t *testing.T) {
	want := []string{ColID, ColRecordKind, ColStarStatus, ColArchiveStatus, ColArchivedAt, ColSnoozedUntil,
		ColPinStatus, ColMarkStatus, ColCreatedAt, ColUpdatedAt, ColChangeSetNumber}
	if got := UniversalFieldNames(); !slices.Equal(got, want) {
		t.Fatalf("universal fields = %v, want %v", got, want)
	}
	s := openTest(t)
	schema, _ := s.Registry().Get(KindTask)
	all := schema.AllFields()
	for _, name := range want {
		if _, ok := schema.Field(name); !ok {
			t.Errorf("Schema.Field(%q) not found", name)
		}
		if !slices.ContainsFunc(all, func(f FieldSpec) bool { return f.Name == name }) {
			t.Errorf("Schema.AllFields lacks %q", name)
		}
	}
	if kinds := s.Registry().PropertySpec(KindTask, ColRecordKind).Enum; !slices.Contains(kinds, KindNote) || !slices.Contains(kinds, KindTask) {
		t.Fatalf("recordKind choices = %v", kinds)
	}
	for _, name := range []string{ColStarStatus, ColArchiveStatus, ColPinStatus, ColMarkStatus} {
		f, _ := schema.Field(name)
		if f.Style == nil || f.Style.Display != FieldDisplayBadge || f.Style.On == "" || f.Style.Off == "" {
			t.Errorf("%s is not a two-state badge: %+v", name, f.Style)
		}
	}
	if PropertyKey(KindTask, ColStarStatus) != "*.starStatus" || PropertyKey(KindTask, "title") != "task.title" {
		t.Fatal("property keys")
	}
}

// Every universal property is written through ApplyProps and reads back.
func TestApplyPropsWritesEveryUniversalProperty(t *testing.T) {
	s := openTest(t)
	ref := create(t, s, KindNote, map[string]any{"title": "n"}).Ref()
	changes := map[string]any{
		ColStarStatus:      StarStarred,
		ColArchiveStatus:   ArchiveArchived,
		ColArchivedAt:      "2020-01-02T03:04:05Z",
		ColSnoozedUntil:    "2031-01-02T03:04:05Z",
		ColPinStatus:       PinPinned,
		ColMarkStatus:      MarkMarked,
		ColCreatedAt:       "2019-01-02T03:04:05Z",
		ColUpdatedAt:       "2019-06-02T03:04:05Z",
		ColChangeSetNumber: 7,
		"title":            "renamed",
	}
	rec, cs, err := s.ApplyProps(ref, changes, owner)
	if err != nil || cs == nil {
		t.Fatalf("ApplyProps: %v", err)
	}
	statuses, err := s.WorkspaceStatusValues(ref)
	if err != nil {
		t.Fatal(err)
	}
	got := UniversalValues(*rec, statuses)
	for name, want := range changes {
		have := got[name]
		if name == "title" {
			have = rec.Text("title")
		}
		if Text(have) != Text(want) {
			t.Errorf("%s = %v, want %v", name, have, want)
		}
	}
	// One change set: one undo takes all of it back.
	if _, err := s.Undo(cs.Number, owner); err != nil {
		t.Fatal(err)
	}
	rec, _ = s.Get(ref)
	statuses, _ = s.WorkspaceStatusValues(ref)
	back := UniversalValues(*rec, statuses)
	if back[ColStarStatus] != StarUnstarred || back[ColArchiveStatus] != ArchiveActive || back[ColSnoozedUntil] != "" ||
		back[ColPinStatus] != PinUnpinned || back[ColMarkStatus] != MarkUnmarked || rec.Text("title") != "n" {
		t.Fatalf("undo left %v, title %q", back, rec.Text("title"))
	}
}

// A create carries universal properties too (a pin and a mark are not dropped).
func TestCreateWritesUniversalProperties(t *testing.T) {
	s := openTest(t)
	rec, _, err := s.Create(CreateInput{Kind: KindNote, Fields: map[string]any{
		"title": "n", ColID: "mine", ColPinStatus: PinPinned, ColMarkStatus: MarkMarked, ColStarStatus: StarStarred, ColSnoozedUntil: ""}}, owner)
	if err != nil {
		t.Fatal(err)
	}
	statuses, _ := s.WorkspaceStatusValues(rec.Ref())
	if rec.ID != "mine" || rec.StarStatus != StarStarred || statuses[ColPinStatus] != PinPinned || statuses[ColMarkStatus] != MarkMarked {
		t.Fatalf("created %+v with %v", rec, statuses)
	}
	if _, has := rec.Fields[ColPinStatus]; has {
		t.Fatalf("a universal property was stored as a field: %v", rec.Fields)
	}
}

// Changing id re-keys the record: relations, references and history follow.
func TestRekeyMovesRelationsAndReferences(t *testing.T) {
	s := openTest(t)
	note := create(t, s, KindNote, map[string]any{"title": "n"}).Ref()
	doc := create(t, s, KindDocument, map[string]any{"title": "plan"}).Ref()
	lane := create(t, s, KindLane, map[string]any{"title": "l", "refs": []any{note, RefText(note)}}).Ref()
	relate(t, s, note, RelPlan, doc)
	relate(t, s, lane, RelAbout, note)
	if _, _, err := s.ApplyProps(note, map[string]any{ColPinStatus: PinPinned}, owner); err != nil {
		t.Fatal(err)
	}

	rec, cs, err := s.ApplyProps(note, map[string]any{ColID: "renamed"}, owner)
	if err != nil || cs == nil {
		t.Fatalf("re-key: %v", err)
	}
	to := core.Ref{Kind: KindNote, ID: "renamed"}
	if rec.Ref() != to || rec.Text("title") != "n" {
		t.Fatalf("re-keyed record = %+v", rec)
	}
	if _, err := s.Get(note); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old identity still there: %v", err)
	}
	if out, _ := s.Related(to, RelPlan, Outgoing); len(out) != 1 || out[0].To != doc {
		t.Fatalf("outgoing relation not moved: %+v", out)
	}
	if in, _ := s.Related(to, RelAbout, Incoming); len(in) != 1 || in[0].From != lane {
		t.Fatalf("incoming relation not moved: %+v", in)
	}
	if st, _ := s.WorkspaceStatusValues(to); st[ColPinStatus] != PinPinned {
		t.Fatalf("pin not moved: %v", st)
	}
	holder, _ := s.Get(lane)
	refs, _ := holder.Fields["refs"].([]any)
	if first, _ := AsRef(refs[0]); len(refs) != 2 || first != to || refs[1] != RefText(to) {
		t.Fatalf("references not rewritten: %v", refs)
	}

	// A taken identity and an empty one are the only refusals.
	if _, _, err := s.ApplyProps(to, map[string]any{ColID: doc.ID, ColRecordKind: KindDocument}, owner); !errors.Is(err, ErrExists) {
		t.Fatalf("re-key onto a taken identity: %v, want ErrExists", err)
	}
	if _, _, err := s.ApplyProps(to, map[string]any{ColID: " "}, owner); !errors.Is(err, ErrEmptyID) {
		t.Fatalf("re-key to an empty id: %v, want ErrEmptyID", err)
	}

	// Kind and id change together, and one undo gives both back.
	rec, cs, err = s.ApplyProps(to, map[string]any{ColID: "again", ColRecordKind: KindTask}, owner)
	if err != nil || rec.Ref() != (core.Ref{Kind: KindTask, ID: "again"}) {
		t.Fatalf("retype and re-key: %+v, %v", rec, err)
	}
	if _, err := s.Undo(cs.Number, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(to); err != nil {
		t.Fatalf("undo did not give the identity back: %v", err)
	}
}

// A record another source serves moves copy-on-write: the user's entry
// goes to the new ID, and nothing is refused.
func TestRekeyServedRecordCopiesOnWrite(t *testing.T) {
	s := openTest(t)
	s.Registry().Register(Schema{Kind: "fake.profile", Title: "Profile", Plural: "Profiles", SummaryField: "name", RecordSource: "fake",
		Fields: []FieldSpec{{Name: "name", Type: core.ParamString}}})
	w := &fakeWriter{builtin: map[string]map[string]any{"base": {"name": "Base"}}, user: map[string]map[string]any{"mine": {"name": "Mine"}}}
	s.SetRecordWriters(func(source string) RecordWriter {
		if source == "fake" {
			return w
		}
		return nil
	})
	for _, id := range []string{"mine", "base"} {
		if _, _, err := s.Create(CreateInput{Kind: "fake.profile", ID: id, Fields: map[string]any{"name": id}}, owner); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.ApplyProps(core.Ref{Kind: "fake.profile", ID: "mine"}, map[string]any{ColID: "yours"}, owner); err != nil {
		t.Fatalf("re-key a user entry: %v", err)
	}
	if _, old := w.user["mine"]; old || w.user["yours"]["name"] != "Mine" {
		t.Fatalf("user layer after re-key: %v", w.user)
	}
	if _, _, err := s.ApplyProps(core.Ref{Kind: "fake.profile", ID: "base"}, map[string]any{ColID: "copy"}, owner); err != nil {
		t.Fatalf("re-key a built-in entry: %v", err)
	}
	if w.user["copy"]["name"] != "Base" || w.builtin["base"]["name"] != "Base" {
		t.Fatalf("built-in not copied on write: user %v", w.user)
	}
}

// A record's own field named like a universal property keeps the bare
// name; the full key "*.name" always means the universal one.
func TestOwnFieldSharesAUniversalName(t *testing.T) {
	s := openTest(t)
	row, _, err := s.Create(CreateInput{Kind: KindNote, ID: "row-1", Fields: map[string]any{"title": "a row", "id": int64(55)},
		SourceOwned: map[string]bool{"id": true}}, owner)
	if err != nil || row.ID != "row-1" || Text(row.Fields["id"]) != "55" {
		t.Fatalf("create kept neither the identity nor the own id field: %+v %v", row, err)
	}
	got, _, err := s.ApplyProps(row.Ref(), map[string]any{"id": int64(56)}, owner)
	if err != nil || got.ID != "row-1" || Text(got.MergedFields()["id"]) != "56" {
		t.Fatalf("a bare id did not write the record's own field: %+v %v", got, err)
	}
	got, _, err = s.ApplyProps(row.Ref(), map[string]any{"*.id": "row-2", "*.starStatus": StarStarred}, owner)
	if err != nil || got.ID != "row-2" || !got.IsStarred() || Text(got.MergedFields()["id"]) != "56" {
		t.Fatalf("*.id did not re-key the record: %+v %v", got, err)
	}
}
