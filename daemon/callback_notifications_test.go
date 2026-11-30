package daemon

import (
	"context"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
)

func TestOnDoneNotificationOnce(t *testing.T) {
	testOnDoneNotifications(t, false, 1)
}

func TestOnDoneNotificationPersistent(t *testing.T) {
	testOnDoneNotifications(t, true, 2)
}

func testOnDoneNotifications(t *testing.T, persistent bool, wantDone int) {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	bus := newCallbackBus("", nil)
	srv := &Server{cfg: Config{Store: store}, callbacks: bus, clock: time.Now}
	srv.wireMailbox()
	for _, rule := range OnDoneRules("worker", mcpui.PaneOnDone{NotifyPane: "orchestrator", Persistent: persistent}) {
		if err := bus.register(rule); err != nil {
			t.Fatal(err)
		}
	}
	counts := map[string]int{}
	for _, event := range []string{EventAgentNeedsInput, EventAgentDone, EventAgentDone, EventAgentNeedsInput, EventAgentBlocked, EventAgentBlocked} {
		bus.dispatch(AgentDoneEvent{Event: event, PaneID: "worker"})
		for len(bus.jobs) > 0 {
			job := <-bus.jobs
			if delivery := bus.deliver(context.Background(), job); !delivery.OK {
				t.Fatalf("delivery failed: %+v", delivery)
			}
			counts[job.ev.Event]++
		}
	}
	if counts[EventAgentDone] != wantDone || counts[EventAgentNeedsInput] != 2 || counts[EventAgentBlocked] != 2 {
		t.Fatalf("delivered events = %v", counts)
	}
	inbox, err := store.Inbox(data.InboxQuery{Pane: "orchestrator"})
	if err != nil || len(inbox) != wantDone+4 {
		t.Fatalf("mailbox delivery: %d messages, err=%v", len(inbox), err)
	}
	remaining := bus.memoryRules()
	wantRules := 1
	if persistent {
		wantRules = 2
	}
	if len(remaining) != wantRules {
		t.Fatalf("remaining rules: %+v", remaining)
	}
}
