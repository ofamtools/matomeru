package data

import (
	"testing"

	"ofam.dev/ochazuke/core"
)

// worktreeOf returns the worktree record ref's derived worktree relation
// points at, failing unless there is exactly one.
func worktreeOf(t *testing.T, s *Store, ref core.Ref) Record {
	t.Helper()
	rels, err := s.Related(ref, RelWorktree, Outgoing)
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 1 {
		t.Fatalf("%s has %d worktree relations, want 1: %+v", RefText(ref), len(rels), rels)
	}
	rec, err := s.Get(rels[0].To)
	if err != nil {
		t.Fatal(err)
	}
	return *rec
}

func TestLinkRuleCreatesTargetAndRelation(t *testing.T) {
	s := openTest(t)
	repo := create(t, s, KindRepo, map[string]any{"name": "matomeru", "path": "/src/matomeru"})
	lane := create(t, s, KindLane, map[string]any{"title": "L", "branch": "feat/x", "worktree": "/src/matomeru/.worktrees/x/"})

	wt := worktreeOf(t, s, lane.Ref())
	if wt.Kind != "worktree" || wt.Text("path") != "/src/matomeru/.worktrees/x" || wt.Text("branch") != "feat/x" {
		t.Fatalf("created worktree = %+v", wt)
	}
	rels, _ := s.Related(lane.Ref(), RelWorktree, Outgoing)
	if got := Text(rels[0].Meta[LinkMetaKey]); got != "lane.worktree:path" {
		t.Fatalf("derivedBy = %q", got)
	}
	// The created worktree's own rule linked it to the repo it is inside.
	repos, _ := s.RelatedRecords(wt.Ref(), RelRepo, Outgoing)
	if len(repos) != 1 || repos[0].ID != repo.ID {
		t.Fatalf("worktree repos = %+v, want %s", repos, repo.ID)
	}
	// A second lane on the same path reuses the record.
	lane2 := create(t, s, KindLane, map[string]any{"title": "L2", "worktree": "/src/matomeru/.worktrees/x"})
	if got := worktreeOf(t, s, lane2.Ref()); got.ID != wt.ID {
		t.Fatalf("second lane linked %s, want %s", got.ID, wt.ID)
	}
	// A pane whose cwd is inside the worktree links to it (within mode).
	pane := create(t, s, KindPane, map[string]any{"title": "p", "cwd": "/src/matomeru/.worktrees/x/data"})
	if got := worktreeOf(t, s, pane.Ref()); got.ID != wt.ID {
		t.Fatalf("pane linked %s, want %s", got.ID, wt.ID)
	}
}

func TestLinkRuleRelinksOnFieldChange(t *testing.T) {
	s := openTest(t)
	lane := create(t, s, KindLane, map[string]any{"title": "L", "worktree": "/w/a"})
	first := worktreeOf(t, s, lane.Ref())
	manual := create(t, s, "worktree", map[string]any{"path": "/w/manual"})
	if _, _, err := s.Relate(RelateInput{From: lane.Ref(), Kind: RelWorktree, To: manual.Ref()}, owner); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.Patch(PatchInput{Ref: lane.Ref(), Fields: map[string]any{"worktree": "/w/b"}}, owner); err != nil {
		t.Fatal(err)
	}
	rels, _ := s.Related(lane.Ref(), RelWorktree, Outgoing)
	paths := map[string]bool{}
	for _, rel := range rels {
		rec, _ := s.Get(rel.To)
		paths[rec.Text("path")] = true
	}
	if len(rels) != 2 || !paths["/w/b"] || !paths["/w/manual"] || paths["/w/a"] {
		t.Fatalf("after patch the lane links %v, want /w/b and the hand-made /w/manual", paths)
	}
	// The old target stays a record; only the derived relation went.
	if _, err := s.Get(first.Ref()); err != nil {
		t.Fatalf("old worktree record: %v", err)
	}
}

func TestDeriveLinksBackfillIsIdempotent(t *testing.T) {
	s := openTest(t)
	s.SetAutoLink(false)
	create(t, s, KindLane, map[string]any{"title": "L1", "worktree": "/w/one"})
	create(t, s, KindLane, map[string]any{"title": "L2", "worktree": "/w/one"})
	create(t, s, KindPane, map[string]any{"title": "p", "cwd": "/w/one/sub"})

	dry, err := s.DeriveLinks(DeriveLinksOptions{DryRun: true}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if dry.Created["worktree"] != 1 || dry.Related["worktree: lane.worktree:path"] != 2 || dry.Related["worktree: pane.cwd:path"] != 1 {
		t.Fatalf("dry run = %+v", dry)
	}
	if recs, _ := recordsOfKind(s.db, "worktree"); len(recs) != 0 {
		t.Fatalf("dry run wrote %d worktrees", len(recs))
	}

	run, err := s.DeriveLinks(DeriveLinksOptions{}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if run.Created["worktree"] != 1 || run.Related["worktree: lane.worktree:path"] != 2 || run.Related["worktree: pane.cwd:path"] != 1 || run.ChangeSet == 0 {
		t.Fatalf("run = %+v", run)
	}
	again, err := s.DeriveLinks(DeriveLinksOptions{}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Created)+len(again.Related)+len(again.Unrelated) != 0 || again.ChangeSet != 0 {
		t.Fatalf("second run changed something: %+v", again)
	}
}
