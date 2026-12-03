package data

import (
	"context"
	"fmt"

	"ofam.dev/ochazuke/core"
)

// BranchDedupeResult is what a branch dedupe did (or, dry, would do).
type BranchDedupeResult struct {
	DryRun bool `json:"dryRun"`
	// WorktreeOf counts worktree-folder repo records newly related to
	// their main repo record.
	WorktreeOf int `json:"worktreeOf"`
	// Archived counts branch records of a worktree folder that duplicated
	// a branch of the main repo; their relations moved to that branch first.
	Archived int `json:"archived"`
	// Rehomed counts branch records of a worktree folder with no twin in
	// the main repo: their repo relation moved to the main repo.
	Rehomed int `json:"rehomed"`
	// RelationsMoved counts relations moved from an archived branch to its
	// main-repo twin.
	RelationsMoved int `json:"relationsMoved"`
	// PRsRehomed counts pr records whose repo relation moved to the main repo.
	PRsRehomed int `json:"prsRehomed"`
	// Branches is the active branch count per repo record name, before and
	// after.
	Branches   map[string][2]int `json:"branches"`
	Repos      []GitSyncRepo     `json:"repos"`
	Unresolved []GitSyncRepo     `json:"unresolved,omitempty"`
	ChangeSet  int64             `json:"changeSet,omitempty"`
}

// DedupeBranches folds the branch and pull request records a worktree
// folder's repo record holds into the main repo record of the same
// repository (same git common dir), in one change set. It deletes nothing:
// a duplicate branch is archived after its relations move to the main
// repo's branch of the same name; a branch with no such twin and every pr
// move their repo relation to the main repo. Idempotent; DryRun writes
// nothing.
func (s *Store) DedupeBranches(ctx context.Context, opts GitSyncOptions, actor core.Actor) (BranchDedupeResult, error) {
	res := BranchDedupeResult{DryRun: opts.DryRun, Branches: map[string][2]int{}}
	run := opts.Run
	if run == nil {
		run = ExecRunner
	}
	groups, unresolved, err := s.syncRepoGroups(ctx, run, opts.Repos)
	if err != nil {
		return res, err
	}
	res.Unresolved = unresolved
	for _, g := range groups {
		entry := GitSyncRepo{Repo: g.main.Ref(), Name: g.main.Text("name"), Path: g.main.Text("path")}
		for _, o := range g.others {
			entry.Worktrees = append(entry.Worktrees, o.Text("name"))
		}
		res.Repos = append(res.Repos, entry)
	}
	build := func(t *txn) error {
		if err := t.countRepoBranches(groups, res.Branches, 0); err != nil {
			return err
		}
		for _, g := range groups {
			if err := t.dedupeGroup(g, &res); err != nil {
				return err
			}
		}
		return t.countRepoBranches(groups, res.Branches, 1)
	}
	if opts.DryRun {
		return res, s.dryWrite(actor, build)
	}
	cs, err := s.write(actor, "branch.dedupe", fmt.Sprintf("branch dedupe: %d repos", len(groups)), 0, false, build)
	if cs != nil {
		res.ChangeSet = cs.Number
	}
	return res, err
}

// dedupeGroup folds each worktree folder of g into its main record.
func (t *txn) dedupeGroup(g gitRepoGroup, res *BranchDedupeResult) error {
	n, err := t.linkWorktreeFolders(g)
	if err != nil {
		return err
	}
	res.WorktreeOf += n
	mainBranches, err := t.activeBranchesOf(g.main.Ref())
	if err != nil {
		return err
	}
	for _, folder := range g.others {
		if err := t.foldBranches(folder.Ref(), g.main, mainBranches, res); err != nil {
			return err
		}
		if err := t.foldPRs(folder.Ref(), g.main.Ref(), res); err != nil {
			return err
		}
	}
	return nil
}

// activeBranchesOf maps the names of repo's active branch records to them.
func (t *txn) activeBranchesOf(repo core.Ref) (map[string]core.Ref, error) {
	recs, err := t.repoMembers(repo, KindBranch)
	if err != nil {
		return nil, err
	}
	out := map[string]core.Ref{}
	for _, rec := range recs {
		if _, ok := out[rec.Text("name")]; !ok {
			out[rec.Text("name")] = rec.Ref()
		}
	}
	return out, nil
}

// repoMembers are the active records of kind with a repo relation to repo.
func (t *txn) repoMembers(repo core.Ref, kind string) ([]Record, error) {
	rels, err := relationsOf(t.tx, repo, RelRepo, Incoming)
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, rel := range rels {
		if rel.From.Kind != kind {
			continue
		}
		rec, err := t.s.loadRecord(t.tx, rel.From)
		if err != nil {
			return nil, err
		}
		if !rec.IsArchived() {
			out = append(out, *rec)
		}
	}
	return out, nil
}

// foldBranches moves folder's branches to main: a twin of a main branch
// hands its relations over and is archived; any other moves its repo
// relation to main.
func (t *txn) foldBranches(folder core.Ref, main Record, mainBranches map[string]core.Ref, res *BranchDedupeResult) error {
	branches, err := t.repoMembers(folder, KindBranch)
	if err != nil {
		return err
	}
	for _, b := range branches {
		name := b.Text("name")
		twin, ok := mainBranches[name]
		switch {
		case ok && twin == b.Ref():
			continue // already main's (related to both)
		case ok:
			moved, err := t.handOverRelations(b.Ref(), twin, func(rel Relation) bool { return rel.Kind == RelRepo && rel.From == b.Ref() })
			if err != nil {
				return err
			}
			res.RelationsMoved += moved
			if err := t.patch(PatchInput{Ref: b.Ref(), Fields: map[string]any{ColArchiveStatus: ArchiveArchived}}); err != nil {
				return err
			}
			res.Archived++
		default:
			if err := t.rehome(b.Ref(), folder, main.Ref()); err != nil {
				return err
			}
			if b.Text("repo") != main.Text("name") {
				if err := t.patch(PatchInput{Ref: b.Ref(), Fields: map[string]any{"repo": main.Text("name")}}); err != nil {
					return err
				}
			}
			mainBranches[name] = b.Ref()
			res.Rehomed++
		}
	}
	return nil
}

// foldPRs moves the repo relation of folder's pull requests to main.
func (t *txn) foldPRs(folder, main core.Ref, res *BranchDedupeResult) error {
	prs, err := t.repoMembers(folder, KindPR)
	if err != nil {
		return err
	}
	for _, pr := range prs {
		if err := t.rehome(pr.Ref(), folder, main); err != nil {
			return err
		}
		res.PRsRehomed++
	}
	return nil
}

// rehome replaces ref's repo relation to from with one to to (kept meta).
func (t *txn) rehome(ref, from, to core.Ref) error {
	rel, err := findRelation(t.tx, ref, RelRepo, from)
	if err != nil || rel == nil {
		return err
	}
	if err := t.apply(FieldChange{Ref: ref, Op: OpUnrelate, Old: *rel}); err != nil {
		return err
	}
	if have, err := findRelation(t.tx, ref, RelRepo, to); err != nil || have != nil {
		return err
	}
	moved := Relation{From: ref, Kind: RelRepo, To: to, Meta: rel.Meta}
	return t.apply(FieldChange{Ref: ref, Op: OpRelate, New: moved})
}

// handOverRelations moves every relation of from (but those keep says stay) to
// to: the same kind and meta with to in from's place, unless to already has
// it. It returns how many it moved.
func (t *txn) handOverRelations(from, to core.Ref, keep func(Relation) bool) (int, error) {
	rels, err := relationsOf(t.tx, from, "", Both)
	if err != nil {
		return 0, err
	}
	moved := 0
	for _, rel := range rels {
		if keep(rel) {
			continue
		}
		next := rel
		next.ID = ""
		if next.From == from {
			next.From = to
		}
		if next.To == from {
			next.To = to
		}
		if err := t.apply(FieldChange{Ref: rel.From, Op: OpUnrelate, Old: rel}); err != nil {
			return moved, err
		}
		if have, err := findRelation(t.tx, next.From, next.Kind, next.To); err != nil {
			return moved, err
		} else if have == nil && next.From != next.To {
			if err := t.apply(FieldChange{Ref: next.From, Op: OpRelate, New: next}); err != nil {
				return moved, err
			}
		}
		moved++
	}
	return moved, nil
}

// countRepoBranches records, at slot (0 before, 1 after), the active branch
// count of each repo record of the groups.
func (t *txn) countRepoBranches(groups []gitRepoGroup, into map[string][2]int, slot int) error {
	for _, g := range groups {
		for _, repo := range append([]Record{g.main}, g.others...) {
			recs, err := t.repoMembers(repo.Ref(), KindBranch)
			if err != nil {
				return err
			}
			key := repo.Text("name") + " (" + repo.ID + ")"
			counts := into[key]
			counts[slot] = len(recs)
			into[key] = counts
		}
	}
	return nil
}
