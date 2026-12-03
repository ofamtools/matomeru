package data

import (
	"context"
	"strings"
	"testing"
)

// worktreeFixture is one repository with two worktree-folder repo records
// (one inside it, one elsewhere) and a separate repository.
func worktreeFixture(t *testing.T, s *Store) (*fakeGit, *Record) {
	t.Helper()
	main := create(t, s, KindRepo, map[string]any{"name": "m", "path": "/src/m", "defaultBranch": "main"})
	create(t, s, KindRepo, map[string]any{"name": "a", "path": "/src/m/.worktrees/a"})
	create(t, s, KindRepo, map[string]any{"name": "b", "path": "/elsewhere/b"})
	create(t, s, KindRepo, map[string]any{"name": "o", "path": "/src/o"})
	refs := "main\taaa\t\t\t2026-12-01T10:00:00Z\nfeat/x\tbbb\t\t\t2026-12-02T10:00:00Z\n"
	return &fakeGit{
		common:   map[string]string{"/src/m/.worktrees/a": "/src/m/.git", "/elsewhere/b": "/src/m/.git"},
		branches: map[string]string{"/src/m": refs, "/src/m/.worktrees/a": refs, "/elsewhere/b": refs, "/src/o": "main\tccc\t\t\t2026-12-01T10:00:00Z\n"},
	}, main
}

func TestSyncReadsEachRepositoryOnce(t *testing.T) {
	s := openTest(t)
	fake, main := worktreeFixture(t, s)
	res, err := s.SyncBranches(context.Background(), GitSyncOptions{Run: fake.run}, owner)
	if err != nil || res.Created != 3 {
		t.Fatalf("sync = %+v, %v", res, err)
	}
	if n := strings.Count(strings.Join(fake.calls, "\n"), "for-each-ref"); n != 2 {
		t.Fatalf("for-each-ref ran %d times, want 2:\n%s", n, strings.Join(fake.calls, "\n"))
	}
	folders, err := s.RelatedRecords(main.Ref(), RelWorktreeOf, Incoming)
	if err != nil || len(folders) != 2 {
		t.Fatalf("main's worktree folders = %d, %v", len(folders), err)
	}
	// A lane naming a worktree folder links to the main repo's branch.
	lane := create(t, s, KindLane, map[string]any{"title": "L", "repo": "a", "branch": "feat/x"})
	br := relatedOne(t, s, lane.Ref(), RelBranch)
	if relatedOne(t, s, br.Ref(), RelRepo).ID != main.ID {
		t.Fatalf("lane linked a branch of another repo: %+v", br)
	}
	if n := countKind(t, s, KindBranch); n != 3 {
		t.Fatalf("%d branches, want 3", n)
	}
}

func TestDedupeBranchesFoldsWorktreeFolders(t *testing.T) {
	s := openTest(t)
	fake, main := worktreeFixture(t, s)
	// Records made before the folders were known: a duplicate branch and a
	// folder-only branch on folder a, a lane on the duplicate, a pr on a.
	dup := create(t, s, KindBranch, map[string]any{"name": "feat/x", "repo": "a"})
	only := create(t, s, KindBranch, map[string]any{"name": "spike", "repo": "a"})
	lane := create(t, s, KindLane, map[string]any{"title": "L", "repo": "a", "branch": "feat/x"})
	if relatedOne(t, s, lane.Ref(), RelBranch).ID != dup.ID {
		t.Fatal("fixture: lane did not link the duplicate")
	}
	pr := create(t, s, KindPR, map[string]any{"url": "https://github.com/o/m/pull/1", "repo": "a"})
	if _, err := s.SyncBranches(context.Background(), GitSyncOptions{Run: fake.run}, owner); err != nil {
		t.Fatal(err)
	}

	dry, err := s.DedupeBranches(context.Background(), GitSyncOptions{Run: fake.run, DryRun: true}, owner)
	if err != nil || dry.Archived != 1 {
		t.Fatalf("dry dedupe = %+v, %v", dry, err)
	}
	if rec, _ := s.Get(dup.Ref()); rec.IsArchived() {
		t.Fatal("dry run archived")
	}
	res, err := s.DedupeBranches(context.Background(), GitSyncOptions{Run: fake.run}, owner)
	if err != nil || res.Archived != 1 || res.Rehomed != 1 || res.PRsRehomed != 1 || res.RelationsMoved < 1 || res.ChangeSet == 0 {
		t.Fatalf("dedupe = %+v, %v", res, err)
	}
	if rec, _ := s.Get(dup.Ref()); !rec.IsArchived() {
		t.Fatal("duplicate not archived")
	}
	twin := relatedOne(t, s, lane.Ref(), RelBranch)
	if twin.ID == dup.ID || relatedOne(t, s, twin.Ref(), RelRepo).ID != main.ID {
		t.Fatalf("lane branch after dedupe = %+v", twin)
	}
	if relatedOne(t, s, only.Ref(), RelRepo).ID != main.ID || relatedOne(t, s, pr.Ref(), RelRepo).ID != main.ID {
		t.Fatal("folder-only branch or pr not moved to the main repo")
	}
	again, err := s.DedupeBranches(context.Background(), GitSyncOptions{Run: fake.run}, owner)
	if err != nil || again.Archived+again.Rehomed+again.PRsRehomed+again.RelationsMoved+again.WorktreeOf != 0 || again.ChangeSet != 0 {
		t.Fatalf("second dedupe = %+v, %v", again, err)
	}
}
