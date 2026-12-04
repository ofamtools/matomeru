package main

import (
	"path/filepath"
	"testing"

	"ofam.dev/matomeru/data"
)

func TestTaskLineageCLI(t *testing.T) {
	c := cli{t: t, db: filepath.Join(t.TempDir(), "mtm.db")}
	source := decode[data.Record](t, c.json("task", "create", "--title", "Original", "--body", "Keep this"))
	rewrite := decode[data.Record](t, c.json("task", "rewrite", source.ID, "--title", "Rewrite", "--body", "New body"))
	if rewrite.Text(data.FieldTaskType) != data.TaskTypeRewrite || rewrite.Text("description") != "New body" {
		t.Fatalf("rewrite result: %+v", rewrite)
	}
	parts := decode[[]data.Record](t, c.json("task", "split", source.ID, "--parts", `[{"title":"Part one","body":"This is part one"},{"title":"Part two"}]`))
	if len(parts) != 2 || parts[0].Text("description") != "This is part one" {
		t.Fatalf("split results: %+v", parts)
	}
	joined := decode[data.Record](t, c.json("task", "join", parts[0].ID, parts[1].ID, "--title", "Joined"))
	if joined.Text(data.FieldTaskType) != data.TaskTypeJoin {
		t.Fatalf("join result: %+v", joined)
	}
	if original := decode[data.Record](t, c.json("task", "get", source.ID)); original.Text("description") != "Keep this" {
		t.Fatalf("source was changed: %+v", original)
	}
}

func TestConceptCLI(t *testing.T) {
	c := cli{t: t, db: filepath.Join(t.TempDir(), "mtm.db")}
	concept := decode[data.Record](t, c.json("concept", "create", "--title", "Workflow idea", "--field", "conceptKind=workflow", "--body", "## Proposal"))
	if concept.Kind != data.KindConcept || concept.Text(data.FieldConceptKind) != data.ConceptKindWorkflow ||
		concept.Text(data.FieldConceptStatus) != data.ConceptStatusIdea || concept.Text("body") != "## Proposal" {
		t.Fatalf("concept CLI result: %+v", concept)
	}
}

func TestTaskLineageCLIActorFromPane(t *testing.T) {
	c := cli{t: t, db: filepath.Join(t.TempDir(), "mtm.db")}
	source := decode[data.Record](t, c.json("task", "create", "--title", "Original"))
	t.Setenv("MTM_PANE_ID", "pane-7")
	rewrite := decode[data.Record](t, c.json("task", "rewrite", source.ID, "--title", "Rewrite"))
	store, err := data.Open(c.db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if cs, err := store.ChangeSet(rewrite.ChangeSetNumber); err != nil || cs.Actor.Kind != "agent" || cs.Actor.ID != "pane-7" {
		t.Fatalf("actor = %+v, %v", cs.Actor, err)
	}
}
