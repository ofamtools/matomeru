package app

import (
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// The Project Portal's PRs section lists the pr records related to the
// project (data.Store.ProjectPRRecords) while project.prRecords is on, and
// the PR context items when it is off.

// projectPRsAsRecords reports whether the PRs section lists pr records.
func (a *App) projectPRsAsRecords() bool { return a.settingBool(SetProjectPRRecords) }

// projectPRCount is the number of entries the PRs section lists.
func (a *App) projectPRCount(ws projectWorkspaceData) int {
	if a.projectPRsAsRecords() {
		return len(ws.prRecords)
	}
	return len(ws.prItems)
}

// populateDurablePRs lists the pr records related to the project.
func (a *App) populateDurablePRs(snap *projectDurableSnapshot, scope data.ProjectScope) {
	snap.prRecords = nil
	if snap.projectID == "" || a.Store == nil || !a.projectPRsAsRecords() {
		return
	}
	var repos []data.Record
	if snap.projRec != nil {
		repos, _ = data.RecordRepos(a.Store, *snap.projRec)
	}
	ctx := make([]data.Record, 0, len(snap.contextRecords))
	for _, rec := range snap.contextRecords {
		ctx = append(ctx, rec)
	}
	snap.prRecords, _ = a.Store.ProjectPRRecords(scope, snap.allLanes, ctx, repos, a.nav.showArchived)
}

// projectSectionPRs is the PRs section's panel.
func (a *App) projectSectionPRs(ws projectWorkspaceData) ui.ViewNode {
	if a.projectPRsAsRecords() {
		return a.projectRecordPanel("project.prs", projectPRsTable, data.KindPR, "prs", "PRs", views.ScopeProjectContent, ws, ws.prRecords,
			[]ui.Badge{{Text: fmt.Sprintf("%d PRs", len(ws.prRecords)), Tone: "accent"}})
	}
	return a.projectContextPanel("project.prs", projectPRsTable, "prs", "PRs", ws, ws.prItems, a.projectContextColumns(),
		[]ui.Badge{{Text: fmt.Sprintf("%d PRs", len(ws.prItems)), Tone: "accent"}})
}

// projectPRNavNodes are the PRs section's left nav entries: the same list
// the section shows.
func (a *App) projectPRNavNodes(ws projectWorkspaceData, focusID, lockedFocus string, expanded, allowPeek bool) ([]views.ProjectNavNode, int) {
	if a.projectPRsAsRecords() {
		return a.projectRecordNavNodes(ws, "prs", data.KindPR, ws.prRecords, focusID, lockedFocus, expanded, allowPeek)
	}
	return a.projectContextNavNodes(ws, "prs", ws.prItems, focusID, lockedFocus, expanded, allowPeek)
}

// markContextItemsRead marks the context records behind items read and
// returns how many changed.
func (a *App) markContextItemsRead(items []CollectedContextItem) int {
	marked := 0
	for _, it := range items {
		if it.RecordID != "" && a.markRecordRead(core.Ref{Kind: data.KindContext, ID: it.RecordID}) {
			marked++
		}
	}
	return marked
}
