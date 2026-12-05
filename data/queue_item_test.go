package data

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// treeFixture builds P > P1 > P1a, P > P2 (queued alone), Q > Q1, and an
// unrelated R, in that order.
func treeFixture(t *testing.T, s *Store) map[string]*Record {
	t.Helper()
	recs := map[string]*Record{}
	for i, row := range [][2]string{{"P", ""}, {"P1", "P"}, {"P1a", "P1"}, {"P2", "P"}, {"Q", ""}, {"Q1", "Q"}, {"R", ""}} {
		fields := map[string]any{"title": row[0], "order": int64(i + 1)}
		if row[1] != "" {
			fields["parent"] = recs[row[1]].Ref()
		}
		recs[row[0]] = create(t, s, KindTask, fields)
	}
	if _, err := s.AddTaskToQueue(recs["P2"].ID, "", nil, owner); err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestQueueItemTwoSubtreesAreOneItem(t *testing.T) {
	s := openTest(t)
	recs := treeFixture(t, s)
	id := func(name string) string { return recs[name].ID }

	if _, _, err := s.EnqueueTask(EnqueueRequest{TaskID: id("P"), With: []string{id("Q")}, Group: QueueGroupOne}, nil, owner); err != nil {
		t.Fatal(err)
	}
	items, err := s.QueryNamedQueue(DefaultQueueName, "")
	if err != nil {
		t.Fatal(err)
	}
	var leads []string
	for _, it := range items {
		leads = append(leads, it.Task.Text("title"))
	}
	// P2 was queued alone first: it stays its own item, outside P's.
	if !slices.Equal(leads, []string{"P", "P2"}) {
		t.Fatalf("queue items = %v, want [P P2]", leads)
	}
	item := items[slices.IndexFunc(items, func(it AgentQueueItem) bool { return it.Task.ID == id("P") })]
	if item.Extra() != 4 {
		t.Fatalf("P item carries +%d, want +4 (P1, P1a, Q, Q1)", item.Extra())
	}

	prompt := BuildQueueDispatchPrompt(QueueDispatchPromptInput{QueueName: DefaultQueueName, Items: []AgentQueueItem{item}})
	outline := strings.Join([]string{
		"- `task:" + id("P") + "` P · todo",
		"  - `task:" + id("P1") + "` P1 · todo",
		"    - `task:" + id("P1a") + "` P1a · todo",
		"- `task:" + id("Q") + "` Q · todo",
		"  - `task:" + id("Q1") + "` Q1 · todo",
	}, "\n")
	for _, want := range []string{"`task:" + id("P") + "` P (+4 tasks with it)", "### Outline\n" + outline + "\n"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt is missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "`task:"+id("P2")+"`") || strings.Contains(prompt, "`task:"+id("R")+"`") {
		t.Fatalf("prompt carries a task outside the item:\n%s", prompt)
	}

	// Dispatching the lead stamps the whole item.
	if n, err := s.MarkTasksDispatched([]string{id("P")}, "", time.Now(), owner); err != nil || n != 5 {
		t.Fatalf("MarkTasksDispatched stamped %d (%v), want 5", n, err)
	}
	// Removing the item from the queue clears every task of it, and only those.
	if _, err := s.SetTaskAgentFlag(recs["P"].Ref(), false, AgentStatusNone, "", owner); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"P", "P1", "P1a", "Q", "Q1"} {
		rec, _ := s.Get(recs[name].Ref())
		_, member := rec.RefField(FieldQueueItem)
		if rec.Bool("forAgent") || effectiveAgentStatus(*rec) != AgentStatusNone || member || rec.Text("agentDispatchedAt") != "" {
			t.Fatalf("after dequeue %s: forAgent %v status %q queueItem %v dispatched %q", name, rec.Bool("forAgent"), rec.Text("agentStatus"), member, rec.Text("agentDispatchedAt"))
		}
	}
	if rec, _ := s.Get(recs["P2"].Ref()); effectiveAgentStatus(*rec) != AgentStatusQueued {
		t.Fatalf("dequeuing P cleared P2, its own item (status %q)", rec.Text("agentStatus"))
	}
}

func TestQueueItemGroups(t *testing.T) {
	if got := QueueItemRoots([]string{"a", "b"}, QueueGroupOne); len(got) != 1 || !slices.Equal(got[0], []string{"a", "b"}) {
		t.Fatalf("one = %v", got)
	}
	for _, group := range []string{QueueGroupEach, QueueGroupTask} {
		if got := QueueItemRoots([]string{"a", "b"}, group); len(got) != 2 {
			t.Fatalf("%s = %v", group, got)
		}
	}

	s := openTest(t)
	recs := treeFixture(t, s)
	extra := map[string]int{}
	for name, group := range map[string]string{"P": QueueGroupEach, "Q": QueueGroupTask} {
		if _, _, err := s.EnqueueTask(EnqueueRequest{TaskID: recs[name].ID, Group: group}, nil, owner); err != nil {
			t.Fatal(err)
		}
	}
	items, err := s.QueryNamedQueue(DefaultQueueName, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		extra[it.Task.Text("title")] = it.Extra()
	}
	// each: P with its subtree (P2 is its own item); task: Q alone.
	want := map[string]int{"P": 2, "P2": 0, "Q": 0}
	if len(extra) != len(want) {
		t.Fatalf("items = %v, want %v", extra, want)
	}
	for k, v := range want {
		if extra[k] != v {
			t.Fatalf("items = %v, want %v", extra, want)
		}
	}
}
