package scheduling

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"ofam.dev/matomeru/subsystems/values"
)

func TestDebounceTransitionsAndEffect(t *testing.T) {
	gate := NewDebounce(50 * time.Millisecond)
	first := gate.Arm("task", 1234)
	second := first.Arm("task", 24)
	disarmed := second.Disarm()
	if IsPending(gate) || !IsPending(second) || IsPending(disarmed) {
		t.Fatal("arm and disarm must leave the previous gate unchanged")
	}
	if !first.IsArmedFor("task") || second.IsArmedFor("lane") || first.Want() != "task" || first.Count() != 1234 {
		t.Fatal("armed gate lost its key or count")
	}
	if !Matches(first, "task", first.Token()) || Matches(second, "task", first.Token()) {
		t.Fatal("only the current request token may match")
	}
	if disarmed.Matches("task", second.Token()) || disarmed.Arm("task", 1).Token() <= second.Token() {
		t.Fatal("disarm did not preserve the sequence and invalidate the request")
	}
	effect := first.Effect("preview")
	if effect.Kind != values.EffectPreviewSettle || effect.NodeID != "preview" || effect.Ref != (values.Ref{Kind: "task"}) ||
		effect.Token != first.Token() || effect.Delay != gate.Delay() {
		t.Fatalf("unexpected effect: %+v", effect)
	}
	if first.LoadingLabel() != "Loading task (1,234 records)..." || disarmed.LoadingLabel() != "" || disarmed.Effect("preview").Kind != "" {
		t.Fatal("incorrect projection of the pending and disarmed gates")
	}
}

func TestDeadlinesAndTokens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler := New()
		old := scheduler.After("a", 0)
		pending := scheduler.After("a", time.Hour)
		scheduler.Cancel(old)
		if scheduler.Matches("a", old) || scheduler.Matches("a", pending) || !slices.Equal(scheduler.Pending(), []string{"a"}) {
			t.Fatal("stale cancellation affected the active deadline or timer fired early")
		}
		due := scheduler.After("b", time.Minute)
		time.Sleep(30 * time.Second)
		if scheduler.Matches("b", due) {
			t.Fatal("token matched before its deadline")
		}
		time.Sleep(30 * time.Second)
		if !scheduler.Matches("b", due) || scheduler.Matches("a", due) || !slices.Equal(scheduler.Pending(), []string{"a", "b"}) {
			t.Fatal("due tokens must match only their own key and stay pending until acknowledgement")
		}

		scheduler.Cancel(due)
		if scheduler.Matches("b", due) || !slices.Equal(scheduler.Pending(), []string{"a"}) {
			t.Fatal("cancellation did not remove the matching token")
		}
		scheduler.Clear()
		fresh := scheduler.After("a", 0)
		if fresh == pending || scheduler.Matches("a", pending) || !scheduler.Matches("a", fresh) {
			t.Fatal("clear allowed a stale token to match a later timer")
		}
	})
}

func TestConcurrentSchedules(t *testing.T) {
	scheduler := New()
	var workers sync.WaitGroup
	for i := range 32 {
		workers.Go(func() {
			key := fmt.Sprint(i)
			previous := scheduler.After(key, 0)
			current := scheduler.After(key, 0)
			scheduler.Cancel(previous)
			if scheduler.Matches(key, previous) || !scheduler.Matches(key, current) {
				t.Errorf("incorrect replacement for key %q", key)
			}
			scheduler.Pending()
			scheduler.Cancel(current)
		})
	}
	workers.Wait()
	if keys := scheduler.Pending(); len(keys) != 0 {
		t.Fatalf("retained cancelled keys: %v", keys)
	}
}

func TestNamedInstances(t *testing.T) {
	named := Register("named-test", New())
	Register(DefaultKey, New())
	t.Cleanup(func() {
		Remove("named-test")
		Remove(DefaultKey)
	})

	token := After("key", 0)
	if !MatchesTimer("key", token) || named.Matches("key", token) {
		t.Fatal("default shorthand scheduled the wrong instance")
	}
	if got, ok := Get("named-test"); !ok || got != named || !slices.Contains(Keys(), "named-test") {
		t.Fatal("registered name was not discoverable")
	}
	if !Remove("named-test") || Remove("named-test") {
		t.Fatal("removal did not reflect whether the name was registered")
	}
}
