package data

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
)

// RelWorktreeOf relates the repo record of a worktree folder (or of any
// other path of the same repository) to the main repo record: the one whose
// path is the repository's own working tree.
const RelWorktreeOf = "worktreeOf"

// gitRepoGroup is one real repository: the repo records whose paths share
// a git common dir. main owns the branches and pull requests; others relate
// to it through RelWorktreeOf.
type gitRepoGroup struct {
	commonDir string
	main      Record
	others    []Record
}

// gitRepoGroups resolves each repo record to its git common dir (git
// rev-parse --git-common-dir in its path) and groups the records of each
// repository. main is the record whose path is the common dir's working
// tree (the parent of .git, or the common dir of a bare repository); when no
// record has that path, the oldest record of the group. Records git cannot
// resolve come back as unresolved, with the reason.
func gitRepoGroups(ctx context.Context, run CommandRunner, repos []Record) ([]gitRepoGroup, []GitSyncRepo) {
	byDir := map[string][]Record{}
	var order []string
	var unresolved []GitSyncRepo
	for _, repo := range repos {
		dir := strings.TrimSpace(repo.Text("path"))
		if dir == "" {
			unresolved = append(unresolved, GitSyncRepo{Repo: repo.Ref(), Name: repo.Text("name"), Skipped: "no path"})
			continue
		}
		dir = cleanLinkPath(dir)
		out, err := run(ctx, dir, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
		common := strings.TrimSpace(string(out))
		if err != nil || common == "" {
			entry := GitSyncRepo{Repo: repo.Ref(), Name: repo.Text("name"), Path: dir, Skipped: "not a git repository"}
			if err != nil {
				entry.Error = err.Error()
			}
			unresolved = append(unresolved, entry)
			continue
		}
		if !filepath.IsAbs(common) {
			common = filepath.Join(dir, common)
		}
		common = filepath.Clean(common)
		if _, seen := byDir[common]; !seen {
			order = append(order, common)
		}
		byDir[common] = append(byDir[common], repo)
	}
	groups := make([]gitRepoGroup, 0, len(order))
	for _, common := range order {
		groups = append(groups, newGitRepoGroup(common, byDir[common]))
	}
	return groups, unresolved
}

// newGitRepoGroup picks the group's main record.
func newGitRepoGroup(common string, recs []Record) gitRepoGroup {
	slices.SortStableFunc(recs, func(a, b Record) int { return a.CreatedAt.Compare(b.CreatedAt) })
	root := common
	if filepath.Base(common) == ".git" {
		root = filepath.Dir(common)
	}
	main := 0
	if i := slices.IndexFunc(recs, func(r Record) bool { return cleanLinkPath(r.Text("path")) == root }); i >= 0 {
		main = i
	}
	g := gitRepoGroup{commonDir: common, main: recs[main]}
	for i, r := range recs {
		if i != main {
			g.others = append(g.others, r)
		}
	}
	return g
}

// linkWorktreeFolders relates each of the group's other records to main
// (RelWorktreeOf) unless they are; it reports how many it related.
func (t *txn) linkWorktreeFolders(g gitRepoGroup) (int, error) {
	n := 0
	spec := RelationSpec{Kind: RelWorktreeOf}
	for _, other := range g.others {
		before := len(t.changes)
		if err := t.ensureLinked(other.Ref(), spec, "git.commonDir", g.main.Ref()); err != nil {
			return n, err
		}
		if len(t.changes) > before {
			n++
		}
	}
	return n, nil
}
