package app

import (
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// queueSubmission is what a queueing verb submits: the roots it read (in
// the verb's selection shape) and how they group into queue items
// (data.QueueGroupOne, data.QueueGroupEach or data.QueueGroupTask).
type queueSubmission struct {
	roots []string
	group string
}

// queueGroup is how c groups its roots: its group arg, else the
// queue.groupSelection setting.
func (a *App) queueGroup(c core.Command) string {
	if v := data.NormalizeQueueGroup(c.Arg("group")); v != "" {
		return v
	}
	return a.queueGroupSetting()
}

// queueGroupSetting is the queue.groupSelection setting, one by default.
func (a *App) queueGroupSetting() string {
	if a != nil && a.cfg != nil && a.cfg.Settings != nil {
		if v := data.NormalizeQueueGroup(a.cfg.Settings.String(SetQueueGroupSelection, data.QueueGroupOne)); v != "" {
			return v
		}
	}
	return data.QueueGroupOne
}

// queueSubmissionLabel names a submission for a picker title: the one
// root's title, else the items it makes.
func (a *App) queueSubmissionLabel(sub queueSubmission) string {
	if len(sub.roots) == 1 {
		return a.title(core.Ref{Kind: data.KindTask, ID: sub.roots[0]})
	}
	items := data.QueueItemRoots(sub.roots, sub.group)
	if len(items) == 1 {
		return fmt.Sprintf("%d tasks as one item", len(sub.roots))
	}
	return fmt.Sprintf("%d items", len(items))
}

// queueItemLabel names a queued item by its lead's title and, when tasks
// go with it, "+N".
func (a *App) queueItemLabel(lead data.Record) string {
	title := a.title(lead.Ref())
	if n := a.queueItemExtra(lead.ID); n > 0 {
		return fmt.Sprintf("%s +%d", title, n)
	}
	return title
}

// queueItemExtra counts the tasks that go with lead.
func (a *App) queueItemExtra(lead string) int {
	items, err := a.Store.QueryAgentQueue(data.AgentQueueFilter{Status: "all"})
	if err != nil {
		return 0
	}
	for _, it := range items {
		if it.Task.ID == lead {
			return it.Extra()
		}
	}
	return 0
}
