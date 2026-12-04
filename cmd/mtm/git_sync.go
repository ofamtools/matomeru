package main

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/oden"
)

// mtmGitSyncCommand is `mtm branch sync` and `mtm pr sync`: they read each
// repo record's branches (git for-each-ref) or pull requests (gh pr list)
// and write one record each, in one undoable change set.
func mtmGitSyncCommand(kind string, g globalOpts) oden.Command {
	params := []oden.Parameter{
		{Name: "repo", Type: "string", Repeatable: true, Description: "Repo record to read (name, path or ID); every repo when omitted"},
		{Name: "dry-run", Type: "bool", Description: "Report what would be created and updated; write nothing"},
	}
	summary := "read each repo's local branches into branch records (idempotent)"
	if kind == data.KindPR {
		params = append(params, oden.Parameter{Name: "limit", Type: "int", Default: "100", Description: "Pull requests read per repo"})
		summary = "read each GitHub repo's pull requests (every state) into pr records (idempotent)"
	}
	return oden.Command{
		Name: "sync", Summary: summary, Usage: "[--repo NAME]... [--dry-run]", Parameters: params,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(params)
			if err != nil {
				return err
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			opts := data.GitSyncOptions{Repos: p.Strings("repo"), DryRun: p.Bool("dry-run")}
			sync := store.SyncBranches
			if kind == data.KindPR {
				opts.Limit = p.Int("limit")
				sync = store.SyncPRs
			}
			res, err := sync(c.Context, opts, cliActor)
			if err != nil {
				return err
			}
			return emit(c.Stdout, p, res, oden.View{})
		},
	}
}

// mtmBranchDedupeCommand is `mtm branch dedupe`: it folds the branch and pr
// records of worktree-folder repo records into the main repo record of the
// same repository (data.Store.DedupeBranches), archiving duplicates.
func mtmBranchDedupeCommand(g globalOpts) oden.Command {
	params := []oden.Parameter{
		{Name: "repo", Type: "string", Repeatable: true, Description: "Repo record whose repository to fold (name, path or ID); every repo when omitted"},
		{Name: "dry-run", Type: "bool", Description: "Report what would be archived and moved; write nothing"},
	}
	return oden.Command{
		Name: "dedupe", Summary: "fold worktree-folder repos' branches and pull requests into the main repo; archive duplicate branches (idempotent)",
		Usage: "[--repo NAME]... [--dry-run]", Parameters: params,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(params)
			if err != nil {
				return err
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			res, err := store.DedupeBranches(c.Context, data.GitSyncOptions{Repos: p.Strings("repo"), DryRun: p.Bool("dry-run")}, cliActor)
			if err != nil {
				return err
			}
			return emit(c.Stdout, p, res, oden.View{})
		},
	}
}
