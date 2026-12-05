package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// queueItemExtras is every open default-queue item's lead title and "+N".
func queueItemExtras(t *testing.T, a *App) map[string]int {
	t.Helper()
	items, err := a.Store.QueryNamedQueue(data.DefaultQueueName, "")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, it := range items {
		out[it.Task.Text("title")] = it.Extra()
	}
	return out
}

// g Q over two marked subtrees (P > P1 > P1a, a 3-level tree, and Q) makes
// ONE queue item, which the Queue page shows as "P +3"; group each splits
// it into one item per root.
func TestQueueTaskAddSelectionIsOneItem(t *testing.T) {
	a, d, recs := newRootsTestApp(t)
	tm := a.trees.indexModel(workTable)
	a.syncTreeModel(tm, data.KindTask, workTable)
	tm.UnfoldAll()
	mark := func() {
		tm.Marked = map[string]bool{recs["P"].ID: true, recs["P1a"].ID: true, recs["Q"].ID: true}
	}
	add := func(args map[string]any) {
		t.Helper()
		args["queue"] = data.DefaultQueueName
		d.Send(core.CommandEvent{Command: core.Command{ID: CmdQueueTaskAdd, Args: args, Actor: User}})
	}

	mark()
	add(map[string]any{})
	if got := queueItemExtras(t, a); len(got) != 1 || got["P"] != 3 {
		t.Fatalf("g Q over P and Q made %v, want one item P +3 (status %q)", got, a.Status())
	}
	d.Keys("g", "q")
	if frame := d.Frame(); !strings.Contains(frame, "P +3") {
		t.Fatalf("Queue page is missing the item row %q:\n%s", "P +3", frame)
	}

	d.Keys("2")
	mark()
	add(map[string]any{"group": data.QueueGroupEach})
	if got := queueItemExtras(t, a); len(got) != 2 || got["P"] != 2 || got["Q"] != 0 {
		t.Fatalf("group each made %v, want P +2 and Q +0", got)
	}
}

// queue.groupSelection task queues the selected roots alone, as before tree
// items.
func TestQueueGroupSelectionSetting(t *testing.T) {
	a, d, recs := newRootsTestApp(t)
	setSettingForTest(t, a, SetQueueGroupSelection, data.QueueGroupTask)
	tm := a.trees.indexModel(workTable)
	a.syncTreeModel(tm, data.KindTask, workTable)
	tm.UnfoldAll()
	tm.Marked = map[string]bool{recs["P"].ID: true, recs["Q"].ID: true}
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdQueueTaskAdd, Args: map[string]any{"queue": data.DefaultQueueName}, Actor: User}})
	if got := queueItemExtras(t, a); len(got) != 2 || got["P"] != 0 || got["Q"] != 0 {
		t.Fatalf("queue.groupSelection task made %v, want P and Q alone", got)
	}
}
