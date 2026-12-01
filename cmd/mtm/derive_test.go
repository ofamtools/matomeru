package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
)

func TestCLIRecordDerive(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mtm.db")
	var task, note data.Record
	if err := json.Unmarshal([]byte(runMTMCLI(t, dbPath, "task", "create", "--title", "Fix login")), &task); err != nil {
		t.Fatal(err)
	}
	raw := runMTMCLI(t, dbPath, "record", "derive", "--from", "task:"+task.ID, "--to", "note", "--field", "authorLabel=cli")
	if err := json.Unmarshal([]byte(raw), &note); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	if note.Kind != data.KindNote || note.Text("title") != "Fix login" || note.Text("authorLabel") != "cli" {
		t.Fatalf("derived %+v", note)
	}
	if !strings.Contains(note.Text("body"), "Work on task:"+task.ID+" — Fix login.") {
		t.Fatalf("body %q", note.Text("body"))
	}
	if ref, _ := note.RefField("task"); ref != task.Ref() {
		t.Fatalf("note.task = %v", ref)
	}
}
