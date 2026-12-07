package events_test

import (
	"encoding/json"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/values"
)

func TestEmitSnapshotsAndDeliversInOrder(t *testing.T) {
	bus := events.New()
	var calls []string
	first := bus.Subscribe("agent.done", func(ev events.Event) {
		calls = append(calls, "exact")
		ev.Payload["state"] = "callback change"
	})
	second := bus.Subscribe("*", func(ev events.Event) {
		calls = append(calls, "wildcard")
		if ev.Payload["state"] != "done" {
			t.Errorf("wildcard callback saw another subscriber's change: %v", ev.Payload)
		}
	})
	_ = bus.Subscribe("agent.needs_input", func(events.Event) {
		t.Error("callback ran for an unmatched topic")
	})
	if first == "" || second == "" || first == second {
		t.Fatalf("subscription IDs = %q and %q", first, second)
	}
	ev := events.Event{
		Topic:   "agent.done",
		Subject: values.Ref{Kind: "pane", ID: "worker"},
		Payload: values.Map{"state": "done"},
		At:      time.Unix(42, 0),
	}
	bus.Emit(ev)
	if !slices.Equal(calls, []string{"exact", "wildcard"}) {
		t.Fatalf("callback order = %q", calls)
	}

	ev.Payload["state"] = "caller change"
	history := bus.History()
	if len(history) != 1 || history[0].Topic != ev.Topic || history[0].Subject != ev.Subject ||
		!history[0].At.Equal(ev.At) || history[0].Payload["state"] != "done" {
		t.Fatalf("History() = %+v", history)
	}
	history[0].Payload["state"] = "history change"
	if state := bus.History()[0].Payload["state"]; state != "done" {
		t.Errorf("editing the history result changed the stored state to %q", state)
	}
	if !bus.Unsubscribe(first) || bus.Unsubscribe(first) || !bus.Unsubscribe(second) {
		t.Fatal("Unsubscribe should succeed once per subscription")
	}
	bus.Emit(ev)
	if len(calls) != 2 || len(bus.History()) != 2 {
		t.Fatalf("callbacks after removal: %v, history: %+v", calls, bus.History())
	}
}

func TestRulesForAndOneShotDelivery(t *testing.T) {
	bus := events.New()
	if rules := bus.RulesFor("agent.done"); len(rules) != 0 {
		t.Fatalf("default bus has unmatched caller configuration: %+v", rules)
	}
	var once events.HookRule
	if err := json.Unmarshal([]byte(`{
	  "id": "completion", "on": "agent.done, agent.blocked", "action": "ui.notify",
	  "args": {"text": "Worker completed"}
	}`), &once); err != nil {
		t.Fatal(err)
	}
	bus.RegisterRule(once)
	bus.RegisterRule(events.HookRule{ID: "audit", On: "*", Action: "audit.record", Persistent: true})
	bus.RegisterRule(events.HookRule{ID: "audit", On: "*", Action: "audit.observe", Persistent: true})
	once.Args["text"] = "caller change"

	preview := bus.RulesFor("agent.done")
	if len(preview) != 2 || preview[0].ID != "completion" || preview[1].Action != "audit.observe" ||
		preview[0].Args["text"] != "Worker completed" {
		t.Fatalf("RulesFor = %+v", preview)
	}
	preview[0].Args["text"] = "preview change"
	matched := bus.Emit(events.Event{Topic: "agent.blocked"})
	if len(matched) != 2 || matched[0].Action != "ui.notify" || matched[0].Args["text"] != "Worker completed" {
		t.Fatalf("Emit(blocked) = %+v", matched)
	}
	if next := bus.Emit(events.Event{Topic: "agent.done"}); len(next) != 1 || next[0].ID != "audit" {
		t.Fatalf("second Emit = %+v", next)
	}
}

func TestReentrantSubscriber(t *testing.T) {
	bus := events.New()
	var id string
	id = bus.Subscribe("outer", func(events.Event) {
		if !bus.Unsubscribe(id) {
			t.Error("subscriber could not unsubscribe itself")
		}
		bus.Emit(events.Event{Topic: "inner"})
	})
	bus.Emit(events.Event{Topic: "outer"})
	bus.Emit(events.Event{Topic: "outer"})
	got := bus.History()
	if len(got) != 3 || got[0].Topic != "outer" || got[1].Topic != "inner" || got[2].Topic != "outer" {
		t.Fatalf("reentrant History() = %+v", got)
	}
}

func TestConcurrentPublishConsumesOneShotOnce(t *testing.T) {
	const workers = 32
	bus := events.New()
	bus.RegisterRule(events.HookRule{ID: "once", On: "work", Action: "work.run"})
	var matches, calls atomic.Int32
	bus.Subscribe("work", func(events.Event) { calls.Add(1) })
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			id := bus.Subscribe("other", func(events.Event) {})
			matches.Add(int32(len(bus.Emit(events.Event{Topic: "work"}))))
			bus.Unsubscribe(id)
			_ = bus.History()
		})
	}
	group.Wait()
	if matches.Load() != 1 || calls.Load() != workers || len(bus.History()) != workers {
		t.Fatalf("matches=%d callbacks=%d history=%d", matches.Load(), calls.Load(), len(bus.History()))
	}
}

func TestNamedEvents(t *testing.T) {
	t.Cleanup(func() { events.Remove(events.DefaultKey) })
	t.Cleanup(func() { events.Remove("worker") })
	defaultBus, worker := events.New(), events.New()
	events.Register("", defaultBus)
	events.Register("worker", worker)
	if got, ok := events.Get("worker"); !ok || got != worker ||
		!slices.Equal(events.Keys(), []string{events.DefaultKey, "worker"}) {
		t.Fatalf("registry Get returned %p, %t and keys %q", got, ok, events.Keys())
	}
	events.Emit(events.Event{Topic: "agent.done"})
	if len(events.History()) != 1 || len(defaultBus.History()) != 1 || len(worker.History()) != 0 {
		t.Fatal("package Emit did not route to the default instance")
	}
	if !events.Remove("worker") || events.Remove("worker") {
		t.Fatal("Remove did not report the previous registration")
	}
}
