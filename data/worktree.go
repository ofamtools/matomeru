package data

import (
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// RelWorktree is the relation from a lane, task or pane to the worktree
// record its field names (the link rules in the noun files make it).
const RelWorktree = "worktree"

// ProjectWorktreeOptions picks what a project's Worktrees list is built from.
type ProjectWorktreeOptions struct {
	// Records lists the worktree records related to the scope's lanes,
	// tasks and panes, with the plain path strings of records not linked yet
	// as a fallback. Off lists only the path strings.
	Records bool
}

// ProjectScopeWorktreesWith is ProjectScopeWorktrees built from worktree
// records when opts.Records is set. Every entry says whether its path is gone.
func (s *Store) ProjectScopeWorktreesWith(scope ProjectScope, lanes []Record, opts ProjectWorktreeOptions) []ProjectWorktree {
	legacy := s.ProjectScopeWorktrees(scope, lanes)
	out := legacy
	if opts.Records {
		out = mergeWorktrees(s.projectWorktreeRecords(scope, lanes), legacy)
	}
	if exists := fieldProbe(ProbePathExists); exists != nil {
		for i := range out {
			on, _ := exists(out[i].Path).(bool)
			out[i].Gone = !on
		}
	}
	return out
}

// projectWorktreeRecords are the worktree records related to the scope's
// unarchived lanes and tasks and its panes, one per record.
func (s *Store) projectWorktreeRecords(scope ProjectScope, lanes []Record) []ProjectWorktree {
	from := map[core.Ref]bool{}
	for _, list := range [][]Record{lanes, scope.Tasks, scope.Panes} {
		for _, rec := range list {
			from[rec.Ref()] = !rec.IsArchived()
		}
	}
	rels, err := queryRelations(s.db, "kind = ?", RelWorktree)
	if err != nil {
		return nil
	}
	var out []ProjectWorktree
	seen := map[core.Ref]bool{}
	for _, rel := range rels {
		if !from[rel.From] || seen[rel.To] {
			continue
		}
		seen[rel.To] = true
		rec, err := s.Get(rel.To)
		if err != nil || rec.IsArchived() {
			continue
		}
		_, repos := RecordRepos(s, *rec)
		out = append(out, ProjectWorktree{
			Path: rec.Text("path"), Branch: strings.TrimSpace(rec.Text("branch")),
			Repo: strings.Join(repos, ", "), Source: rec.Kind, Ref: rec.Ref(),
		})
	}
	return out
}

// mergeWorktrees lists the records, then each plain path no record covers.
// A record keeps its own branch and repo and takes the plain entry's when
// it has none.
func mergeWorktrees(records, legacy []ProjectWorktree) []ProjectWorktree {
	byPath := map[string]int{}
	out := make([]ProjectWorktree, 0, len(records)+len(legacy))
	for _, wt := range records {
		wt.Path = filepath.Clean(strings.TrimSpace(wt.Path))
		if _, dup := byPath[wt.Path]; dup || wt.Path == "." {
			continue
		}
		byPath[wt.Path] = len(out)
		out = append(out, wt)
	}
	for _, wt := range legacy {
		i, covered := byPath[wt.Path]
		if !covered {
			out = append(out, wt)
			continue
		}
		if out[i].Branch == "" {
			out[i].Branch = wt.Branch
		}
		if out[i].Repo == "" {
			out[i].Repo = wt.Repo
		}
	}
	slices.SortStableFunc(out, func(a, b ProjectWorktree) int { return strings.Compare(a.Path, b.Path) })
	return out
}
