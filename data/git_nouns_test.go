package data

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"ofam.dev/ochazuke/core"
)

// relatedOne returns the one record ref relates to through relKind
// (outgoing), failing unless there is exactly one.
func relatedOne(t *testing.T, s *Store, ref core.Ref, relKind string) Record {
	t.Helper()
	recs, err := s.RelatedRecords(ref, relKind, Outgoing)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 {
		t.Fatalf("%s has %d %s relations, want 1: %+v", RefText(ref), len(recs), relKind, recs)
	}
	return recs[0]
}

func countKind(t *testing.T, s *Store, kind string) int {
	t.Helper()
	res, err := s.Query(Query{Kind: kind, IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	return len(res.Items)
}

func TestBranchLinkRuleIsScopedByRepo(t *testing.T) {
	s := openTest(t)
	mtm := create(t, s, KindRepo, map[string]any{"name": "matomeru", "path": "/src/matomeru"})
	och := create(t, s, KindRepo, map[string]any{"name": "ochazuke", "path": "/src/ochazuke"})

	a := create(t, s, KindLane, map[string]any{"title": "A", "repo": "matomeru", "branch": "main"})
	br := relatedOne(t, s, a.Ref(), RelBranch)
	if br.Text("name") != "main" || relatedOne(t, s, br.Ref(), RelRepo).ID != mtm.ID {
		t.Fatalf("lane A branch = %+v", br)
	}
	// The same name in the same repo (named by path this time) reuses it.
	b := create(t, s, KindLane, map[string]any{"title": "B", "repo": "/src/matomeru", "branch": "main"})
	if got := relatedOne(t, s, b.Ref(), RelBranch); got.ID != br.ID {
		t.Fatalf("lane B linked %s, want %s", got.ID, br.ID)
	}
	// The same name in another repo is another branch.
	c := create(t, s, KindLane, map[string]any{"title": "C", "repo": "ochazuke", "branch": "main"})
	other := relatedOne(t, s, c.Ref(), RelBranch)
	if other.ID == br.ID || relatedOne(t, s, other.Ref(), RelRepo).ID != och.ID {
		t.Fatalf("lane C branch = %+v (repo-A branch %s)", other, br.ID)
	}
	// A worktree (no repo field) scopes by the repo its path is in.
	wt := create(t, s, "worktree", map[string]any{"path": "/src/ochazuke/.worktrees/x", "branch": "main"})
	if got := relatedOne(t, s, wt.Ref(), RelBranch); got.ID != other.ID {
		t.Fatalf("worktree linked %s, want %s", got.ID, other.ID)
	}
	// Moving lane C to the other repo relinks its branch.
	if _, _, err := s.Patch(PatchInput{Ref: c.Ref(), Fields: map[string]any{"repo": "matomeru"}}, owner); err != nil {
		t.Fatal(err)
	}
	if got := relatedOne(t, s, c.Ref(), RelBranch); got.ID != br.ID {
		t.Fatalf("lane C after repo change linked %s, want %s", got.ID, br.ID)
	}
	if n := countKind(t, s, KindBranch); n != 2 {
		t.Fatalf("%d branch records, want 2", n)
	}
}

func TestPRLinkRuleExtractsEveryURL(t *testing.T) {
	s := openTest(t)
	repo := create(t, s, KindRepo, map[string]any{"name": "apollo", "path": "/src/apollo"})
	note := create(t, s, KindNote, map[string]any{"title": "n",
		"body": "see https://github.com/ofam/apollo/pull/42 and https://github.com/ofam/apollo/pull/7/files, again https://github.com/ofam/apollo/pull/42"})
	prs, err := s.RelatedRecords(note.Ref(), RelPR, Outgoing)
	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 2 {
		t.Fatalf("note links %d prs, want 2: %+v", len(prs), prs)
	}
	byURL := map[string]Record{}
	for _, pr := range prs {
		byURL[pr.Text("url")] = pr
	}
	pr42 := byURL["https://github.com/ofam/apollo/pull/42"]
	if n, _ := pr42.Value("number"); Text(n) != "42" || pr42.Text("owner") != "ofam" || pr42.Text("repo") != "apollo" {
		t.Fatalf("pr 42 = %+v", pr42.Fields)
	}
	if relatedOne(t, s, pr42.Ref(), RelRepo).ID != repo.ID {
		t.Fatal("pr 42 not linked to its repo")
	}
	// A context item naming the same URL links the same record; the title
	// is copied when the rule creates one.
	ctx := create(t, s, KindContext, map[string]any{"title": "ofam/apollo#9", "value": "https://github.com/ofam/apollo/pull/9"})
	pr9 := relatedOne(t, s, ctx.Ref(), RelPR)
	if pr9.Text("title") != "ofam/apollo#9" {
		t.Fatalf("pr 9 title = %q", pr9.Text("title"))
	}
	ctx2 := create(t, s, KindContext, map[string]any{"value": "https://github.com/ofam/apollo/pull/42#issuecomment-1"})
	if got := relatedOne(t, s, ctx2.Ref(), RelPR); got.ID != pr42.ID {
		t.Fatalf("context linked %s, want %s", got.ID, pr42.ID)
	}
	// Editing the note down to one URL unlinks the other.
	if _, _, err := s.Patch(PatchInput{Ref: note.Ref(), Fields: map[string]any{"body": "only https://github.com/ofam/apollo/pull/7"}}, owner); err != nil {
		t.Fatal(err)
	}
	if got := relatedOne(t, s, note.Ref(), RelPR); got.Text("url") != "https://github.com/ofam/apollo/pull/7" {
		t.Fatalf("note after edit links %s", got.Text("url"))
	}
}

// fakeGit answers git for-each-ref, git branch --merged and gh pr list from
// canned output, keyed by directory; it counts the calls.
// common maps a directory to its git common dir (default: dir/.git).
type fakeGit struct {
	branches, merged, prs, common map[string]string
	calls                         []string
}

func (f *fakeGit) run(_ context.Context, dir, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, dir+": "+name+" "+strings.Join(args, " "))
	switch {
	case name == "git" && args[0] == "rev-parse":
		if c, ok := f.common[dir]; ok {
			return []byte(c + "\n"), nil
		}
		return []byte(dir + "/.git\n"), nil
	case name == "git" && args[0] == "for-each-ref":
		return []byte(f.branches[dir]), nil
	case name == "git" && args[0] == "branch":
		return []byte(f.merged[dir]), nil
	case name == "gh":
		if out, ok := f.prs[dir]; ok {
			return []byte(out), nil
		}
		return nil, fmt.Errorf("gh: no repo at %s", dir)
	}
	return nil, fmt.Errorf("unexpected %s %v", name, args)
}

func TestSyncBranchesAndPRsAreIdempotent(t *testing.T) {
	s := openTest(t)
	repo := create(t, s, KindRepo, map[string]any{"name": "apollo", "path": "/src/apollo", "remoteUrl": "git@github.com:ofam/apollo.git", "defaultBranch": "main"})
	create(t, s, KindRepo, map[string]any{"name": "local", "path": "/src/local"})
	// A PR record made earlier from a pasted URL is the one the sync fills.
	early := create(t, s, KindContext, map[string]any{"value": "https://github.com/ofam/apollo/pull/42"})
	earlyPR := relatedOne(t, s, early.Ref(), RelPR)
	fake := &fakeGit{
		branches: map[string]string{"/src/apollo": "main\taaa\torigin/main\t\t2026-12-01T10:00:00-05:00\n" +
			"feat/x\tbbb\torigin/feat/x\tahead 2, behind 1\t2026-12-02T10:00:00-05:00\n" +
			"old\tccc\t\tgone\t2026-11-01T10:00:00-05:00\n"},
		merged: map[string]string{"/src/apollo": "main\nold\n"},
		prs: map[string]string{"/src/apollo": `[{"number":42,"url":"https://github.com/ofam/apollo/pull/42","title":"Add x","state":"OPEN","isDraft":false,
			"author":{"login":"me"},"headRefName":"feat/x","baseRefName":"main","updatedAt":"2026-12-02T11:00:00Z",
			"statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"},{"status":"IN_PROGRESS","conclusion":""}]},
			{"number":41,"url":"https://github.com/ofam/apollo/pull/41","title":"Old","state":"MERGED","isDraft":false,
			"author":{"login":"me"},"headRefName":"old","baseRefName":"main","updatedAt":"2026-11-02T11:00:00Z","statusCheckRollup":[]}]`},
	}
	opts := GitSyncOptions{Run: fake.run}

	dry, err := s.SyncBranches(context.Background(), GitSyncOptions{Run: fake.run, DryRun: true}, owner)
	if err != nil || dry.Created != 3 || countKind(t, s, KindBranch) != 0 {
		t.Fatalf("dry branch sync = %+v, %v (%d stored)", dry, err, countKind(t, s, KindBranch))
	}
	res, err := s.SyncBranches(context.Background(), opts, owner)
	if err != nil || res.Created != 3 || res.ChangeSet == 0 {
		t.Fatalf("branch sync = %+v, %v", res, err)
	}
	featX, err := s.GetByField(KindBranch, "name", "feat/x")
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := featX.Value("ahead"); Text(a) != "2" || featX.Bool("merged") || relatedOne(t, s, featX.Ref(), RelRepo).ID != repo.ID {
		t.Fatalf("feat/x = %+v", featX.Fields)
	}
	if old, _ := s.GetByField(KindBranch, "name", "old"); old == nil || !old.Bool("merged") {
		t.Fatalf("old branch not merged: %+v", old)
	}
	if mainBr, _ := s.GetByField(KindBranch, "name", "main"); mainBr == nil || mainBr.Bool("merged") {
		t.Fatalf("default branch marked merged: %+v", mainBr)
	}
	again, err := s.SyncBranches(context.Background(), opts, owner)
	if err != nil || again.Created != 0 || again.Updated != 0 || again.Unchanged != 3 || again.ChangeSet != 0 {
		t.Fatalf("second branch sync = %+v, %v", again, err)
	}

	prs, err := s.SyncPRs(context.Background(), opts, owner)
	if err != nil || prs.Created != 1 || prs.Updated != 1 {
		t.Fatalf("pr sync = %+v, %v", prs, err)
	}
	for _, r := range prs.Repos {
		if r.Name == "local" && r.Skipped != "no GitHub remote" {
			t.Fatalf("local repo = %+v", r)
		}
	}
	pr42, err := s.Get(earlyPR.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if pr42.Text("state") != "open" || pr42.Text("checks") != "pending" || pr42.Text("title") != "Add x" {
		t.Fatalf("pr 42 = %+v", pr42.Fields)
	}
	if relatedOne(t, s, pr42.Ref(), RelBranch).ID != featX.ID || relatedOne(t, s, pr42.Ref(), RelRepo).ID != repo.ID {
		t.Fatal("pr 42 not linked to its head branch and repo")
	}
	again, err = s.SyncPRs(context.Background(), opts, owner)
	if err != nil || again.Created != 0 || again.Updated != 0 || again.ChangeSet != 0 {
		t.Fatalf("second pr sync = %+v, %v", again, err)
	}
	if n := countKind(t, s, KindPR); n != 2 {
		t.Fatalf("%d pr records, want 2", n)
	}
}

func TestProjectPRRecordsFollowRelations(t *testing.T) {
	s := openTest(t)
	proj := create(t, s, KindTask, map[string]any{"title": "P"})
	create(t, s, KindRepo, map[string]any{"name": "apollo", "path": "/src/apollo"})
	lane := create(t, s, KindLane, map[string]any{"title": "L", "task": proj.Ref(), "repo": "apollo",
		"summary": "opened https://github.com/ofam/apollo/pull/5"})
	create(t, s, KindPR, map[string]any{"url": "https://github.com/ofam/apollo/pull/6", "repo": "apollo", "lastActivityAt": "2026-12-02"})
	create(t, s, KindPR, map[string]any{"url": "https://github.com/ofam/elsewhere/pull/1", "repo": "elsewhere"})
	scope, err := s.ProjectScope(proj.ID, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ProjectPRRecords(scope, []Record{*lane}, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, r := range got {
		urls = append(urls, r.Text("url"))
	}
	if want := "https://github.com/ofam/apollo/pull/6 https://github.com/ofam/apollo/pull/5"; strings.Join(urls, " ") != want {
		t.Fatalf("project prs = %v, want %s", urls, want)
	}
}

func TestParseGitHubPRChecks(t *testing.T) {
	rows, err := ParseGitHubPRs([]byte(`[{"url":"u1","state":"CLOSED","statusCheckRollup":[{"status":"COMPLETED","conclusion":"FAILURE"}]},
		{"url":"u2","state":"OPEN","isDraft":true,"statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"},{"state":"SUCCESS"}]},
		{"url":"u3","state":"OPEN"}]`), "r")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"closed failing", "open passing", "open none"} {
		if got := rows[i]["state"].(string) + " " + rows[i]["checks"].(string); got != want {
			t.Errorf("row %d = %q, want %q", i, got, want)
		}
	}
}
