package app

import "ofam.dev/matomeru/data"

// Settings of the link rules (data/link_rules.go) and of the Portal's
// Worktrees section built on them.
const (
	SetRelationsAutoLink   = "relations.autoLink"
	SetProjectWorktreeRecs = "project.worktreeRecords"
	SetProjectPRRecords    = "project.prRecords"
)

// syncStoreLinkSettings hands relations.autoLink to the store, which runs the
// link rules on every create and patch while it is on.
func (a *App) syncStoreLinkSettings() {
	if a.Store != nil {
		a.Store.SetAutoLink(a.settingBool(SetRelationsAutoLink))
	}
}

// projectWorktreeOptions are the Portal Worktrees section's options.
func (a *App) projectWorktreeOptions() data.ProjectWorktreeOptions {
	return data.ProjectWorktreeOptions{Records: a.settingBool(SetProjectWorktreeRecs)}
}

// worktreeGoneTone is the theme token of a Worktrees row whose path is gone.
const worktreeGoneTone = "row.dim"
