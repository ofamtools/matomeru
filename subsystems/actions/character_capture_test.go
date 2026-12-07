package actions_test

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems/actions"
	"ofam.dev/matomeru/subsystems/values"
)

func TestCharacterCaptureIsGenericAndImmutable(t *testing.T) {
	rule := values.BindingRule{NounKind: "list", Keys: []string{"q"}, Verb: "list.down", Args: values.Args{"forward": true}, AwaitChar: true}
	engine := actions.New(catalogOf(nil, rule), nil, nil)
	screen := screenOf(listPage("capture", 4))
	pending := engine.Evaluate(key("q"), screen)
	if pending.Outcome() != values.OutcomePending || pending.Ready() {
		t.Fatalf("capture = %v", pending.Outcome())
	}
	hints := pending.Screen().Chord().Hints()
	if len(hints) != 1 || !strings.Contains(hints[0].Key, "q<char>") {
		t.Fatalf("hints = %#v", hints)
	}
	for _, char := range []string{"a", "界", " "} {
		complete := engine.Evaluate(values.KeyEvent{Key: char, Text: char}, pending.Screen())
		command := mustCommand(t, complete, "list.down")
		if command.Args.String("char", "") != char || !complete.Screen().Chord().Idle() {
			t.Fatalf("capture %q = %#v", char, command)
		}
		command.Args["forward"] = false
		retained, _ := pending.Screen().Chord().CharacterCommand()
		if retained.Args["forward"] != true {
			t.Fatal("command arguments leaked into pending value")
		}
	}
	ignored := engine.Evaluate(key("left"), pending.Screen())
	if ignored.Outcome() != values.OutcomePending || ignored.Screen().Chord().Idle() {
		t.Fatal("non-printable key broke character capture")
	}
	cancelled := engine.Evaluate(key("esc"), pending.Screen())
	if cancelled.Outcome() != values.OutcomeCancelled || !cancelled.Screen().Chord().Idle() {
		t.Fatal("escape did not cancel character capture")
	}
	timeout := engine.Evaluate(values.TimeoutEvent{Token: pending.Screen().Chord().Token()}, pending.Screen())
	if timeout.Ready() || timeout.Screen().Chord().Idle() {
		t.Fatal("timeout consumed character capture")
	}
}

func TestCaptureBindingRequiresItsNounInPath(t *testing.T) {
	rules := []values.BindingRule{
		{NounKind: "terminal", Keys: []string{"ctrl+a"}, Verb: "terminal.leader", Capture: true},
		bind("text", "insert", "text.clear", "ctrl+a"),
	}
	globals := map[string]actions.StepFunc{"terminal.leader": func(s values.RunState, _ values.Args) values.RunState { return s }}
	engine := actions.New(catalogOf(nil, rules...), nil, globals)
	screen := screenOf(withFilterInput(listPage("capture", 3)))
	mustCommand(t, engine.Evaluate(key("ctrl+a"), screen), "text.clear")
	terminal := values.NewPage(values.PageSpec{ID: "term", Regions: []values.Region{values.NewRegion(values.RegionSpec{ID: "pty", Kind: values.RegionTerminal})}})
	mustCommand(t, engine.Evaluate(key("ctrl+a"), screenOf(terminal)), "terminal.leader")
}
