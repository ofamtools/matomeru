package notifications

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"ofam.dev/matomeru/subsystems/values"
)

func TestToastQueueSnapshotsAndTransitions(t *testing.T) {
	toast := values.Toast{Message: "notice", Tone: "info"}
	failure := values.Toast{Message: "broken", Tone: "error"}
	empty := NewQueue()
	one := empty.Push(toast)
	both := one.Error(nil).Error(errors.New(failure.Message))

	snapshot := both.Active()
	snapshot[0] = values.Toast{}
	if !empty.Empty() || one.Len() != 1 || both.Len() != 2 || !slices.Equal(both.Active(), []values.Toast{toast, failure}) {
		t.Fatal("a toast transition or snapshot mutated the source queue")
	}
	if !both.Clear().Empty() || both.Empty() {
		t.Fatal("clear did not return an independent empty queue")
	}
}

func TestFeedUnreadAndDismiss(t *testing.T) {
	feed := New()
	read := values.Toast{Message: "read"}
	notice := values.Toast{Message: "unread"}
	failure := values.Toast{Message: "broken", Tone: "error"}
	feed.Push(read)
	feed.MarkRead()
	feed.Push(notice)
	feed.Error(nil)
	feed.Error(errors.New(failure.Message))

	if feed.UnreadCount() != 2 || !slices.Equal(feed.Active(), []values.Toast{read, notice, failure}) {
		t.Fatal("wrong order or unread count after push and mark read")
	}
	feed.Dismiss(0)
	feed.Dismiss(-1)
	feed.Dismiss(2)
	if feed.UnreadCount() != 2 || !slices.Equal(feed.Active(), []values.Toast{notice, failure}) {
		t.Fatal("dismissal decremented unread for a read toast or invalid index")
	}
	feed.Dismiss(1)
	if feed.UnreadCount() != 1 || !slices.Equal(feed.Active(), []values.Toast{notice}) {
		t.Fatal("dismissal did not decrement unread for an unread toast")
	}
	feed.Clear()
	if !feed.Empty() || feed.UnreadCount() != 0 {
		t.Fatal("clear retained a toast or unread count")
	}
}

func TestConcurrentFeed(t *testing.T) {
	feed := New()
	var workers sync.WaitGroup
	for i := range 32 {
		workers.Go(func() {
			feed.Push(values.Toast{Message: fmt.Sprint(i)})
			feed.Active()
			feed.UnreadCount()
		})
	}
	workers.Wait()
	if feed.UnreadCount() != 32 || len(feed.Active()) != 32 {
		t.Fatal("concurrent pushes lost toasts or unread count")
	}
	feed.MarkRead()
	if feed.UnreadCount() != 0 || feed.Empty() {
		t.Fatal("mark read removed active toasts or retained unread count")
	}
}

func TestNamedInstances(t *testing.T) {
	named := Register("named-test", New())
	defaultFeed := Register(DefaultKey, New())
	t.Cleanup(func() {
		Remove("named-test")
		Remove(DefaultKey)
	})

	Push(values.Toast{Message: "default"})
	if UnreadCount() != 1 || !named.Empty() || defaultFeed.Empty() {
		t.Fatal("default shorthand used the wrong feed")
	}
	if got, ok := Get("named-test"); !ok || got != named || !slices.Contains(Keys(), "named-test") {
		t.Fatal("registered name was not discoverable")
	}
	if !Remove("named-test") || Remove("named-test") {
		t.Fatal("removal did not reflect whether the name was registered")
	}
}
