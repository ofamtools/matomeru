package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// mtm <noun> star --over list:ID stars every member of the list (records of
// any noun), prints one line per member, and mtm undo --change N --to takes
// the whole run back.
func TestCLIStarOverList(t *testing.T) {
	t.Setenv("MTM_CONFIG_DIR", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "mtm.db")
	store, err := data.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	user := core.Actor{Kind: "user", ID: "owner"}
	list, _, _ := store.Create(data.CreateInput{Kind: "list", Fields: map[string]any{"name": "Errands"}}, user)
	task, _, _ := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "buy milk"}}, user)
	note, _, _ := store.Create(data.CreateInput{Kind: data.KindNote, Fields: map[string]any{"title": "receipt"}}, user)
	for _, m := range []*data.Record{task, note} {
		if _, _, err := store.Relate(data.RelateInput{From: list.Ref(), Kind: "member", To: m.Ref()}, user); err != nil {
			t.Fatal(err)
		}
	}
	store.Close()

	text := runMTMCLI(t, dbPath, "task", "star", "--over", data.RefText(list.Ref()))
	if !strings.Contains(text, "starred buy milk (task:"+task.ID+")") || !strings.Contains(text, "star over list:"+list.ID+": 2 of 2 members") {
		t.Fatalf("text output:\n%s", text)
	}
	var rep overReport
	if err := json.Unmarshal([]byte(runMTMCLI(t, dbPath, "task", "unstar", "--over", data.RefText(list.Ref()), "--json")), &rep); err != nil || rep.Done != 2 || rep.Undo == "" {
		t.Fatalf("json: %+v %v", rep, err)
	}
	runMTMCLI(t, dbPath, strings.Fields(strings.TrimPrefix(rep.Undo, "mtm "))...)
	store, err = data.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, ref := range []core.Ref{task.Ref(), note.Ref()} {
		if rec, _ := store.Get(ref); rec.StarStatus != data.StarStarred {
			t.Fatalf("%s: the undo of the unstar run left it %s", data.RefText(ref), rec.StarStatus)
		}
	}
}
