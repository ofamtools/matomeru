package mcpui

import (
	"context"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The git sync tools read repos' branches and pull requests into records.
const (
	ToolBranchSync   = "branch.sync"
	ToolPRSync       = "pr.sync"
	ToolBranchDedupe = "branch.dedupe"
)

// GitSyncArgs are the arguments of branch.sync and pr.sync.
type GitSyncArgs struct {
	Repos  []string `json:"repos,omitempty"`
	DryRun bool     `json:"dryRun,omitempty"`
	Limit  int      `json:"limit,omitempty"`
	By     string   `json:"by,omitempty"`
}

func dataGitSyncToolSpecs(by map[string]any) []ToolSpec {
	in := func(limit bool) map[string]any {
		p := props{
			"repos":  props{"type": "array", "items": props{"type": "string"}, "description": "repo records to read (name, path or ID); empty reads every repo"},
			"dryRun": flag("report what would be created and updated; write nothing"),
			"by":     by,
		}
		if limit {
			p["limit"] = props{"type": "integer", "description": "pull requests read per repo (default 100)"}
		} else {
			p["limit"] = props{"type": "integer", "description": "unused by branch.sync"}
		}
		return object(nil, p)
	}
	return []ToolSpec{
		{Name: ToolBranchSync, InputSchema: in(false), Description: "Read each repo record's local branches (git for-each-ref, merged into the default branch) into branch records keyed by repo and name, " +
			"related to the repo, in one undoable change set. Idempotent; dryRun writes nothing."},
		{Name: ToolPRSync, InputSchema: in(true), Description: "Read each GitHub repo record's pull requests (gh pr list --state all) into pr records keyed by URL (state, draft, checks, head and base branch), " +
			"related to the repo and head branch, in one undoable change set. Idempotent; dryRun writes nothing."},
		{Name: ToolBranchDedupe, InputSchema: in(false), Description: "Fold the branch and pr records of worktree-folder repo records (same git common dir) into the main repo record: " +
			"relate the folder to the main repo (worktreeOf), move a duplicate branch's relations to the main repo's branch and archive it (never delete), move other branches' and prs' repo relation. " +
			"One undoable change set; idempotent; dryRun writes nothing."},
	}
}

// GitSync runs branch.sync or pr.sync (data.Store.SyncBranches, SyncPRs).
func (d *DataTools) GitSync(ctx context.Context, actor core.Actor, tool string, args GitSyncArgs) (map[string]any, error) {
	opts := data.GitSyncOptions{Repos: args.Repos, DryRun: args.DryRun, Limit: args.Limit, Run: d.Run}
	if tool == ToolBranchDedupe {
		res, err := d.store.DedupeBranches(ctx, opts, actor)
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": res}, nil
	}
	sync := d.store.SyncBranches
	if tool == ToolPRSync {
		sync = d.store.SyncPRs
	}
	res, err := sync(ctx, opts, actor)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": res}, nil
}
