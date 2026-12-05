package main

import (
	"path/filepath"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// mtm <noun> prop cycle|set|toggle|clear runs the generic property
// operations on any property of any noun, read from its schema.
func TestCLIPropVerbs(t *testing.T) {
	t.Setenv("MTM_CONFIG_DIR", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "mtm.db")
	store, err := data.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	note, _, _ := store.Create(data.CreateInput{Kind: data.KindNote, Fields: map[string]any{"title": "n", "authorKind": "owner"}}, core.Actor{Kind: "user", ID: "owner"})
	store.Close()

	runMTMCLI(t, dbPath, "note", "prop", "cycle", note.ID, "--prop", "authorKind")
	runMTMCLI(t, dbPath, "note", "prop", "toggle", note.ID, "--prop", "starStatus")
	runMTMCLI(t, dbPath, "note", "prop", "set", note.ID, "--prop", "title", "--value", "renamed")
	runMTMCLI(t, dbPath, "note", "prop", "cycle", note.ID, "--prop", "authorKind", "--values", "agent,system")

	store, err = data.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rec, err := store.Get(note.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if rec.Text("authorKind") != "system" || !rec.IsStarred() || rec.Text("title") != "renamed" {
		t.Fatalf("after prop verbs: authorKind %q starred %v title %q", rec.Text("authorKind"), rec.IsStarred(), rec.Text("title"))
	}
}
