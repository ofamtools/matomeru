package main

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// mtm undo --change N takes back that change set alone and keeps the field
// a later one wrote; mtm change show N prints the change set.
func TestCLIUndoChange(t *testing.T) {
	t.Setenv("MTM_CONFIG_DIR", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "mtm.db")
	store, err := data.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	user := core.Actor{Kind: "user", ID: "owner"}
	rec, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "first"}}, user)
	if err != nil {
		t.Fatal(err)
	}
	_, a, _ := store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: map[string]any{"title": "second", "notes": "added"}}, user)
	_, _, _ = store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: map[string]any{"title": "third"}}, user)
	store.Close()

	var res data.UndoResult
	out := runMTMCLI(t, dbPath, "undo", "--change", strconv.FormatInt(a.Number, 10), "--json")
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.ChangeSet == nil || len(res.Kept) != 1 {
		t.Fatalf("undo --change: %v\n%s", err, out)
	}
	var shown data.ChangeSet
	out = runMTMCLI(t, dbPath, "change", "show", strconv.FormatInt(res.ChangeSet.Number, 10), "--json")
	if err := json.Unmarshal([]byte(out), &shown); err != nil || shown.UndoOf != a.Number || len(shown.Conflicts) != 1 {
		t.Fatalf("change show: %v\n%s", err, out)
	}
}
