package main

import (
	"path/filepath"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
)

func TestWorkIdeasCLI(t *testing.T) {
	c := cli{t: t, db: filepath.Join(t.TempDir(), "mtm.db")}
	task := decode[data.Record](t, c.json("task", "create", "--title", "Someday"))
	c.ok("work", "idea", "mark", task.ID)
	first := decode[mcpui.WorkIdeaResult](t, c.json("work", "idea", "promote", task.ID))
	second := decode[mcpui.WorkIdeaResult](t, c.json("work", "idea", "promote", task.ID))
	if len(first.Tasks) != 1 || len(second.Tasks) != 1 || first.Tasks[0].ID == second.Tasks[0].ID || data.Readiness(first.Tasks[0]) != data.ReadinessRaw {
		t.Fatalf("CLI promotion = %+v %+v", first, second)
	}
	c.ok("work", "mark_reviewed", task.ID)
	got := decode[data.Record](t, c.json("task", "get", task.ID))
	if !data.IsIdea(got) || !data.IsOwnerReviewed(got) {
		t.Fatalf("CLI source = %+v", got)
	}
	c.ok("undo")
	got = decode[data.Record](t, c.json("task", "get", task.ID))
	if data.IsOwnerReviewed(got) {
		t.Fatal("CLI review was not undoable")
	}
}
