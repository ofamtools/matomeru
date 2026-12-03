package data

import (
	"maps"
	"testing"

	"ofam.dev/ochazuke/core"
)

// fakeWriter is a config file of one built-in entry: built-in fields under
// a user layer that holds only what was written.
type fakeWriter struct {
	builtin map[string]map[string]any
	user    map[string]map[string]any
}

func (f *fakeWriter) Current(_, id string) (map[string]any, map[string]any, bool, error) {
	base, inBase := f.builtin[id]
	owned, inUser := f.user[id]
	served := maps.Clone(base)
	if served == nil && inUser {
		served = map[string]any{}
	}
	maps.Copy(served, owned)
	return served, maps.Clone(owned), inBase || inUser, nil
}

func (f *fakeWriter) Write(_, id string, set map[string]any, unset []string) error {
	entry := maps.Clone(f.user[id])
	if entry == nil {
		entry = map[string]any{}
	}
	maps.Copy(entry, set)
	for _, k := range unset {
		delete(entry, k)
	}
	if len(entry) == 0 {
		delete(f.user, id)
	} else {
		f.user[id] = entry
	}
	return nil
}

func (f *fakeWriter) ArchiveField(string) string { return "disabled" }

// A served kind with a writer: a patch writes only the changed field to the
// writer's layer (an unchanged one is skipped), archive sets the archive
// field as well as the shadow's status, a new id is created in the source,
// and undo takes each write back out of the file.
func TestStoreRoutesServedWritesToWriter(t *testing.T) {
	s := openTest(t)
	s.Registry().Register(Schema{Kind: "fake.profile", Title: "Profile", Plural: "Profiles", SummaryField: "name", RecordSource: "fake",
		Fields: []FieldSpec{{Name: "name", Type: core.ParamString}, {Name: "level", Type: core.ParamString}}})
	w := &fakeWriter{builtin: map[string]map[string]any{"p": {"name": "P", "level": "high"}}, user: map[string]map[string]any{}}
	s.SetRecordWriters(func(source string) RecordWriter {
		if source == "fake" {
			return w
		}
		return nil
	})
	ref := core.Ref{Kind: "fake.profile", ID: "p"}
	// The shadow (ext.Shadow) of a record the source serves: no file write.
	if _, _, err := s.Create(CreateInput{Kind: ref.Kind, ID: ref.ID, Fields: map[string]any{"name": "P", "level": "high"},
		SourceOwned: map[string]bool{"name": true, "level": true}}, owner); err != nil {
		t.Fatal(err)
	}
	if len(w.user) != 0 {
		t.Fatalf("shadowing wrote the file: %v", w.user)
	}
	_, edit, err := s.Patch(PatchInput{Ref: ref, Fields: map[string]any{"name": "P", "level": "low"}}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.user["p"]; len(got) != 1 || got["level"] != "low" {
		t.Fatalf("user layer after patch = %v, want only level low", got)
	}
	if rec, _ := s.Get(ref); len(rec.Local) != 0 {
		t.Fatalf("patch left local overrides %v", rec.Local)
	}
	_, archive, err := s.Archive(ref, owner)
	if err != nil {
		t.Fatal(err)
	}
	if rec, _ := s.Get(ref); w.user["p"]["disabled"] != true || rec.ArchiveStatus != ArchiveArchived {
		t.Fatalf("archive: user %v, status %q", w.user["p"], rec.ArchiveStatus)
	}
	for _, cs := range []*ChangeSet{archive, edit} {
		if _, err := s.Undo(cs.Number, owner); err != nil {
			t.Fatal(err)
		}
	}
	if len(w.user) != 0 {
		t.Fatalf("after undo the user layer = %v, want empty", w.user)
	}
	if rec, _ := s.Get(ref); rec.ArchiveStatus != ArchiveActive {
		t.Fatalf("archive status after undo = %q", rec.ArchiveStatus)
	}
	created, _, err := s.Create(CreateInput{Kind: ref.Kind, ID: "mine", Fields: map[string]any{"name": "Mine"}}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if w.user["mine"]["name"] != "Mine" || created.ID != "mine" {
		t.Fatalf("create: user %v, record %v", w.user, created.Ref())
	}
}
