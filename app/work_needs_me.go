package app

import (
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/ui"
)

// workNeedsMeStrip projects the cached attention entries for this project.
// An empty queue still shows the calm zero count; an unavailable queue does not.
func (a *App) workNeedsMeStrip(projectID string) *ui.ViewNode {
	if !a.workFlag(SetWorkNeedsMeStrip, true) {
		return nil
	}
	entries, err := a.loadNeedsMe(projectID)
	if err != nil {
		return nil
	}
	strip := views.NeedsMeStripView(entries, -1)
	return &strip
}
