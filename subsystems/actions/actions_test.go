package actions_test

import (
	"errors"
	"testing"

	"ofam.dev/matomeru/subsystems/actions"
	"ofam.dev/matomeru/subsystems/values"
)

type fakeCatalog struct{ cat values.Catalog }

func (f fakeCatalog) ForNoun(kind string) values.NounProfile { return f.cat.Noun(kind) }
func (f fakeCatalog) Open() values.Catalog                   { return f.cat }

func key(k string) values.KeyEvent { return values.KeyEvent{Key: k} }

func bind(noun, mode, verb string, keys ...string) values.BindingRule {
	return values.BindingRule{NounKind: noun, Mode: mode, Keys: keys, Verb: verb}
}

func catalogOf(verbs []values.VerbSpec, rules ...values.BindingRule) fakeCatalog {
	byNoun := map[string][]values.BindingRule{}
	var captures []values.BindingRule
	for _, r := range rules {
		if r.Capture {
			captures = append(captures, r)
			continue
		}
		byNoun[r.NounKind] = append(byNoun[r.NounKind], r)
	}
	profiles := map[string]values.NounProfile{}
	for kind, rs := range byNoun {
		profiles[kind] = values.NewNounProfile(kind, nil, rs, nil, nil)
	}
	return fakeCatalog{cat: values.NewCatalog(verbs, profiles, captures, nil)}
}

func listBindings() []values.BindingRule {
	return []values.BindingRule{
		bind("list", "", "list.down", "j"),
		bind("list", "", "list.down", "down"),
		bind("list", "", "list.up", "k"),
		bind("list", "", "list.top", "g", "g"),
		bind("list", "", "list.bottom", "G"),
		bind("page", "", "page.close", "q"),
		{NounKind: "text", Mode: "insert", Class: "printable", Verb: "text.insert"},
		bind("text", "insert", "text.backspace", "backspace"),
	}
}

func tasks(n int) values.RecordSet {
	var recs []values.Record
	for i := 0; i < n; i++ {
		id := string(rune('a' + i))
		recs = append(recs, values.NewRecord(values.Ref{Kind: "task", ID: id}, values.Schema{Kind: "task"}, values.Map{"title": "task " + id}, nil, nil))
	}
	return values.NewRecordSet(recs, nil)
}

func listPage(id string, n int) values.Page {
	region := values.NewRegion(values.RegionSpec{ID: id + ".list", Kind: values.RegionList, Nav: values.NewNav("Tasks", tasks(n))})
	return values.NewPage(values.PageSpec{ID: id, Regions: []values.Region{region}})
}

// withCursor moves the first region's cursor to n via Motion.
func withCursor(p values.Page, n int) values.Page {
	r := p.Regions()[0]
	if n <= 0 {
		return p
	}
	return p.UpdateRegion(r.ID(), func(cur values.Region) values.Region {
		return cur.Move(values.Motion{Direction: values.DirDown, Unit: values.UnitItem, Count: n})
	})
}

// withFilterInput focuses an insert-mode filter TextInput in the first region.
func withFilterInput(p values.Page) values.Page {
	r := p.Regions()[0]
	return p.UpdateRegion(r.ID(), values.Region.OpenFilter)
}

func screenOf(p values.Page) values.Screen { return values.NewScreen(p, "", values.Size{}) }

func cursor(t *testing.T, s values.Screen, regionID string) int {
	t.Helper()
	r, ok := s.Top().Page().RegionByID(regionID)
	if !ok {
		t.Fatalf("region %s missing", regionID)
	}
	return r.Nav().Window().Cursor
}

func mustCommand(t *testing.T, ev values.Evaluation, verb string) values.Command {
	t.Helper()
	cmd, ok := ev.Command()
	if !ok || !ev.Ready() {
		t.Fatalf("want Ready %s, got outcome %v (%s)", verb, ev.Outcome(), ev.Trace().Note)
	}
	if cmd.Verb != verb {
		t.Fatalf("verb = %s, want %s", cmd.Verb, verb)
	}
	return cmd
}

func TestChildClassBeatsParentExactKey(t *testing.T) {
	eng := actions.New(catalogOf(nil, listBindings()...), nil, nil)
	page := listPage("p", 3)
	s := screenOf(withFilterInput(page))

	ev := eng.Evaluate(key("j"), s)
	cmd := mustCommand(t, ev, "text.insert")
	if cmd.Args.String("text", "") != "j" {
		t.Fatalf("text arg = %v, want j", cmd.Args["text"])
	}
	if cmd.Owner.Kind != "text" {
		t.Fatalf("owner = %v, want the text input", cmd.Owner)
	}
	run := eng.Execute(ev)
	r, _ := run.Screen().Top().Page().RegionByID("p.list")
	if in, ok := r.Input(); !ok || in.Value() != "j" {
		t.Fatalf("text input not updated: %+v", in)
	}

	var shadowedJ bool
	for _, lb := range ev.Shadowed() {
		if len(lb.Keys) == 1 && lb.Keys[0] == "j" && lb.ShadowedBy != nil && lb.ShadowedBy.Kind == "text" {
			shadowedJ = true
		}
	}
	if !shadowedJ {
		t.Fatalf("parent j not reported as shadowed by the text input: %+v", ev.Shadowed())
	}

	down := eng.Evaluate(key("down"), s)
	if c := mustCommand(t, down, "list.down"); c.Owner.Kind != "list" {
		t.Fatalf("down owner = %v, want list", c.Owner)
	}
	if got := cursor(t, eng.Execute(down).Screen(), "p.list"); got != 1 {
		t.Fatalf("cursor after down = %d, want 1", got)
	}
}

func TestOmittedCapabilityAtBottom(t *testing.T) {
	page := listPage("p", 2)
	s := screenOf(withCursor(page, 1))

	eng := actions.New(catalogOf(nil, listBindings()...), nil, nil)
	if ev := eng.Evaluate(key("j"), s); ev.Outcome() != values.OutcomeUnmatched {
		t.Fatalf("j at bottom = %v, want Unmatched", ev.Outcome())
	}

	withParent := append(listBindings(), bind("page", "", "page.focusNext", "j"))
	eng = actions.New(catalogOf(nil, withParent...), nil, nil)
	cmd := mustCommand(t, eng.Evaluate(key("j"), s), "page.focusNext")
	if cmd.Owner.Kind != "ui.page" {
		t.Fatalf("fallback owner = %v, want the page", cmd.Owner)
	}
}

func TestMultiKeySequence(t *testing.T) {
	eng := actions.New(catalogOf(nil, listBindings()...), nil, nil)
	page := listPage("p", 3)
	s := screenOf(withCursor(page, 2))

	first := eng.Evaluate(key("g"), s)
	if !first.Pending() {
		t.Fatalf("g = %v, want Pending", first.Outcome())
	}
	if _, ok := first.Screen().Chord().NextKeys()["g"]; !ok {
		t.Fatalf("NextKeys missing g: %+v", first.Screen().Chord().NextKeys())
	}
	if fx, ok := first.TimeoutEffect(); !ok || fx.Token != first.Screen().Chord().Token() {
		t.Fatalf("timeout effect = %+v %v", fx, ok)
	}
	second := eng.Evaluate(key("g"), first.Screen())
	mustCommand(t, second, "list.top")
	if !second.Screen().Chord().Idle() {
		t.Fatalf("chord not cleared after match")
	}
	if got := cursor(t, eng.Execute(second).Screen(), "p.list"); got != 0 {
		t.Fatalf("cursor after gg = %d, want 0", got)
	}
}

func ambiguousEngine() *actions.Actions {
	rules := append(listBindings(), bind("list", "", "list.bottom", "g"))
	return actions.New(catalogOf(nil, rules...), nil, nil)
}

func TestAmbiguousPrefix(t *testing.T) {
	eng := ambiguousEngine()
	s := screenOf(listPage("p", 3))

	pending := eng.Evaluate(key("g"), s)
	if !pending.Pending() {
		t.Fatalf("g = %v, want Pending", pending.Outcome())
	}
	chord := pending.Screen().Chord()
	if fb, ok := chord.Fallback(); !ok || fb.Verb != "list.bottom" {
		t.Fatalf("fallback = %+v, want list.bottom", fb)
	}

	t.Run("continuation wins", func(t *testing.T) {
		mustCommand(t, eng.Evaluate(key("g"), pending.Screen()), "list.top")
	})
	t.Run("timeout fires fallback", func(t *testing.T) {
		ev := eng.Evaluate(values.TimeoutEvent{Token: chord.Token()}, pending.Screen())
		mustCommand(t, ev, "list.bottom")
		if !ev.Screen().Chord().Idle() {
			t.Fatalf("chord not cleared on timeout")
		}
	})
	t.Run("stale timeout ignored", func(t *testing.T) {
		ev := eng.Evaluate(values.TimeoutEvent{Token: chord.Token() - 1}, pending.Screen())
		if ev.Outcome() != values.OutcomeUnmatched {
			t.Fatalf("stale timeout = %v, want Unmatched", ev.Outcome())
		}
	})
	t.Run("unrelated key fires fallback and replays", func(t *testing.T) {
		ev := eng.Evaluate(key("k"), pending.Screen())
		mustCommand(t, ev, "list.bottom")
		if !ev.NeedsReplay() {
			t.Fatalf("NeedsReplay = false")
		}
		if !ev.Screen().Chord().Idle() {
			t.Fatalf("chord not cleared")
		}
	})
	t.Run("esc cancels", func(t *testing.T) {
		ev := eng.Evaluate(key("esc"), pending.Screen())
		if ev.Outcome() != values.OutcomeCancelled || !ev.Screen().Chord().Idle() {
			t.Fatalf("esc = %v idle=%v", ev.Outcome(), ev.Screen().Chord().Idle())
		}
		if ev.Screen().Chord().Token() != chord.Token() {
			t.Fatalf("token reset on cancel")
		}
	})
}

func TestTopLayerTrapsInput(t *testing.T) {
	rules := append(listBindings(), bind("region", "browse", "list.down", "j"))
	eng := actions.New(catalogOf(nil, rules...), nil, nil)
	base := screenOf(withCursor(listPage("base", 3), 1))
	baseWindow := base.Top().Page().Regions()[0].Nav().Window()
	body := values.NewRegion(values.RegionSpec{
		ID: "modal.body", Kind: values.RegionMarkdown, ViewKey: "markdown",
		Markdown: "first\n\nsecond\n\nthird\n\nfourth",
	}).WithViewport(3, 0)
	modal := values.NewPage(values.PageSpec{ID: "modal", Regions: []values.Region{body}})
	s := base.Push(modal)

	ev := eng.Evaluate(key("j"), s)
	if command := mustCommand(t, ev, "list.down"); command.Owner != body.Ref() {
		t.Fatalf("motion owner = %v, want %v", command.Owner, body.Ref())
	}
	scrolled := eng.Execute(ev).Screen()
	active, ok := scrolled.Top().Page().FocusedRegion()
	if !ok || active.ID() != body.ID() || active.ScrollOffset() != 1 {
		t.Fatalf("j did not scroll the modal: region=%s offset=%d", active.ID(), active.ScrollOffset())
	}
	underlying := scrolled.Layers()[0].Page().Regions()[0]
	if got := underlying.Nav().Window(); got != baseWindow {
		t.Fatalf("modal motion changed background viewport: got %+v, want %+v", got, baseWindow)
	}
	for _, obj := range ev.Chain().Path() {
		if obj.Ref().ID == "base.list" || obj.Ref().ID == "base" {
			t.Fatalf("chain walked into Z=0 layer: %v", obj.Ref())
		}
	}

	closeEv := eng.Evaluate(key("q"), scrolled)
	if c := mustCommand(t, closeEv, "page.close"); c.Owner.ID != "modal" {
		t.Fatalf("close owner = %v, want modal", c.Owner)
	}
	closed := eng.Execute(closeEv).Screen()
	if top := closed.Top(); top.Z() != 0 || top.Page().ID() != "base" {
		t.Fatalf("after close top = %d %s", top.Z(), top.Page().ID())
	}
	if got := closed.Top().Page().Regions()[0].Nav().Window(); got != baseWindow {
		t.Fatalf("closing the modal changed the background viewport: got %+v, want %+v", got, baseWindow)
	}
}

type appRoot struct{ quit *bool }

func (a appRoot) NounKind() string  { return "app" }
func (a appRoot) LocalMode() string { return "normal" }
func (a appRoot) Ref() values.Ref   { return values.Ref{Kind: "app", ID: "mtm"} }
func (a appRoot) Capabilities() []values.Capability {
	return []values.Capability{{Name: "app.quit", Owner: a.Ref(), Apply: func(rs values.RunState, _ values.Args) values.RunState {
		*a.quit = true
		return rs
	}}}
}

func TestCaptureAndAppRoot(t *testing.T) {
	quit := false
	rules := append(listBindings(),
		values.BindingRule{NounKind: "app", Keys: []string{"ctrl+c"}, Verb: "app.quit", Capture: true},
		bind("app", "", "app.quit", "Q"),
	)
	page := listPage("p", 3)
	eng := actions.New(catalogOf(nil, rules...), appRoot{quit: &quit}, nil)
	s := screenOf(withFilterInput(page))

	ev := eng.Evaluate(key("ctrl+c"), s)
	mustCommand(t, ev, "app.quit")
	eng.Execute(ev)
	if !quit {
		t.Fatalf("app.quit not applied")
	}
	help := ev.Help()
	if help[0].Rule.NounKind != "text" || !help[len(help)-1].Capture {
		t.Fatalf("Help should start at the input and put the app capture last: %v", help)
	}
	// The text input's printable class claims Q before the app root sees it.
	mustCommand(t, eng.Evaluate(key("Q"), s), "text.insert")
}

func TestTerminalPassThrough(t *testing.T) {
	eng := actions.New(catalogOf(nil, listBindings()...), nil, nil)
	page := values.NewPage(values.PageSpec{ID: "t", Regions: []values.Region{values.NewRegion(values.RegionSpec{ID: "t.pty", Kind: values.RegionTerminal, PaneID: "p1", Mode: values.TerminalInputMode})}})
	if ev := eng.Evaluate(key("x"), screenOf(page)); !ev.PassThrough() {
		t.Fatalf("terminal key = %v, want PassThrough", ev.Outcome())
	}
}

func TestComposedWorkflow(t *testing.T) {
	var notified []any
	globals := map[string]actions.StepFunc{
		"records.related": func(rs values.RunState, a values.Args) values.RunState {
			if _, ok := a["subject"].(values.Record); !ok {
				return rs.Fail(errors.New("subject not resolved"))
			}
			return rs.WithValue("", tasks(2))
		},
		"records.none": func(rs values.RunState, _ values.Args) values.RunState {
			return rs.WithValue("", values.NewRecordSet(nil, nil))
		},
		"ui.notify": func(rs values.RunState, a values.Args) values.RunState {
			notified = append(notified, a["message"])
			return rs
		},
		"ui.boom": func(rs values.RunState, _ values.Args) values.RunState {
			return rs.Fail(errors.New("boom"))
		},
	}
	verbs := []values.VerbSpec{
		{ID: "task.triage", NounKind: "task", Method: "triage", ComposedOf: []values.StepSpec{
			{Verb: "records.related", Args: values.Args{"subject": "$subject"}, As: "kids"},
			{Verb: "ui.notify", When: "$step.kids.len > 0", Args: values.Args{"message": "$step.kids.first"}},
			{Verb: "ui.notify", When: "$step.kids.len == 0", Args: values.Args{"message": "none"}},
			{Verb: "records.none", As: "empty"},
			{Verb: "ui.notify", When: "$step.empty.len == 0", Args: values.Args{"message": "$step.kids.len"}},
			{Verb: "list.down", When: "$prev != nil"},
		}},
		{ID: "task.explode", NounKind: "task", Method: "explode", ComposedOf: []values.StepSpec{
			{Verb: "ui.boom"},
			{Verb: "ui.notify", Args: values.Args{"message": "unreachable"}},
		}},
	}
	rules := append(listBindings(), bind("task", "", "task.triage", "t"), bind("task", "", "task.explode", "X"))
	eng := actions.New(catalogOf(verbs, rules...), nil, globals)
	s := screenOf(listPage("p", 3))

	run := eng.Execute(eng.Evaluate(key("t"), s))
	if run.Failed() || !run.Completed() {
		t.Fatalf("triage failed: %v", run.Err())
	}
	if len(notified) != 2 {
		t.Fatalf("notified = %v, want 2 messages", notified)
	}
	if rec, ok := notified[0].(values.Record); !ok || rec.Ref().ID != "a" {
		t.Fatalf("first notify = %v, want record a", notified[0])
	}
	if notified[1] != 2 {
		t.Fatalf("len notify = %v, want 2", notified[1])
	}
	steps := run.Steps()
	if len(steps) != 6 || !steps[2].Skipped || steps[5].Skipped {
		t.Fatalf("steps = %+v", steps)
	}
	if got := cursor(t, run.Screen(), "p.list"); got != 1 {
		t.Fatalf("cursor = %d, want 1 (list.down ran from the chain)", got)
	}
	if _, ok := run.Values()["$step.kids"]; !ok {
		t.Fatalf("$step.kids not recorded: %v", run.Values())
	}

	notified = nil
	boom := eng.Execute(eng.Evaluate(key("X"), s))
	if !boom.Failed() || boom.Err().Error() != "boom" || boom.ErrorToast().Tone != "error" {
		t.Fatalf("explode = %v", boom.Err())
	}
	if len(notified) != 0 || len(boom.Steps()) != 1 {
		t.Fatalf("did not short-circuit: notified=%v steps=%+v", notified, boom.Steps())
	}
}

func TestCommandEventAndCancel(t *testing.T) {
	eng := actions.New(catalogOf(nil, listBindings()...), nil, nil)
	s := screenOf(listPage("p", 3))

	ev := eng.Evaluate(values.CommandEvent{Command: values.Command{Verb: "list.bottom"}}, s)
	run := eng.Execute(ev)
	if got := cursor(t, run.Screen(), "p.list"); got != 2 {
		t.Fatalf("cursor = %d, want 2", got)
	}

	missing := eng.Execute(eng.Evaluate(values.CommandEvent{Command: values.Command{Verb: "nope.verb"}}, s))
	if !missing.Failed() {
		t.Fatalf("unknown verb did not fail")
	}

	pending := eng.Evaluate(key("g"), s)
	cancelled := eng.Cancel(eng.Execute(pending))
	if !cancelled.Cancelled() || !cancelled.Screen().Chord().Idle() {
		t.Fatalf("cancel did not clear chord")
	}
}

func TestAsyncStepResumes(t *testing.T) {
	globals := map[string]actions.StepFunc{
		"ui.pick": func(rs values.RunState, _ values.Args) values.RunState {
			return rs.WithEffect(values.Effect{Kind: "async", Slot: "picked"})
		},
		"ui.notify": func(rs values.RunState, a values.Args) values.RunState {
			return rs.WithValue("notified", a["message"])
		},
	}
	verbs := []values.VerbSpec{{ID: "task.pick", NounKind: "task", ComposedOf: []values.StepSpec{
		{Verb: "ui.pick"},
		{Verb: "ui.notify", Args: values.Args{"message": "$step.picked"}},
	}}}
	eng := actions.New(catalogOf(verbs), nil, globals)
	run := eng.Execute(eng.Evaluate(values.CommandEvent{Command: values.Command{Verb: "task.pick"}}, screenOf(listPage("p", 1))))
	if run.Completed() {
		t.Fatalf("run completed before async result")
	}
	done := run.Resume(values.EffectResultEvent{Slot: "picked", Value: "choice"})
	if !done.Completed() || done.Values()["$step.notified"] != "choice" {
		t.Fatalf("resume = %v %v", done.Completed(), done.Values())
	}
}

type duplicateMotionRoot struct{ appRoot }

func (root duplicateMotionRoot) Capabilities() []values.Capability {
	return []values.Capability{{
		Name: "list.down", Owner: root.Ref(),
		Apply: func(rs values.RunState, _ values.Args) values.RunState {
			return rs.WithValue("movedBy", root.Ref())
		},
	}}
}

func TestDirectCommandResolvesItsExplicitOwner(t *testing.T) {
	root := duplicateMotionRoot{}
	eng := actions.New(catalogOf(nil, listBindings()...), root, nil)
	screen := screenOf(listPage("p", 3))
	cases := []struct {
		name  string
		owner values.Ref
		pos   int
	}{
		{name: "explicit app owner", owner: root.Ref(), pos: 0},
		{name: "focused list owner", pos: 1},
		{name: "unknown owner", owner: values.Ref{Kind: "list", ID: "elsewhere"}, pos: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := values.Command{Verb: "list.down", Owner: tc.owner}
			run := eng.Execute(eng.Evaluate(values.CommandEvent{Command: cmd}, screen))
			if got := cursor(t, run.Screen(), "p.list"); got != tc.pos {
				t.Errorf("cursor = %d, want %d", got, tc.pos)
			}
			if tc.owner == root.Ref() && run.Values()["$step.movedBy"] != root.Ref() {
				t.Errorf("explicit owner's action was lost: %v", run.Values())
			}
			if run.Failed() != (tc.owner.ID == "elsewhere") {
				t.Errorf("unexpected error state: %v", run.State().Err())
			}
		})
	}
}

func TestInvokedCommandResumesBeforeCallerSteps(t *testing.T) {
	globals := map[string]actions.StepFunc{
		"test.invoke": func(rs values.RunState, _ values.Args) values.RunState {
			return rs.WithScreen(rs.Screen().Pop()).Invoke(values.Command{Verb: "test.child"})
		},
		"test.wait": func(rs values.RunState, _ values.Args) values.RunState {
			return rs.WithEffect(values.Effect{Kind: "async", Slot: "awaited"})
		},
		"test.save": func(rs values.RunState, args values.Args) values.RunState {
			return rs.WithValue(args.String("slot", ""), args["value"])
		},
	}
	verbs := []values.VerbSpec{
		{ID: "test.parent", ComposedOf: []values.StepSpec{
			{Verb: "test.invoke"},
			{Verb: "test.save", Args: values.Args{"slot": "caller", "value": "$step.child"}},
		}},
		{ID: "test.child", ComposedOf: []values.StepSpec{
			{Verb: "list.down"}, {Verb: "test.wait"},
			{Verb: "test.save", Args: values.Args{"slot": "child", "value": "$step.awaited"}},
		}},
	}
	eng := actions.New(catalogOf(verbs), nil, globals)
	overlay := values.NewPage(values.PageSpec{ID: "chooser"})
	screen := screenOf(listPage("p", 3)).Push(overlay)
	ev := values.CommandEvent{Command: values.Command{Verb: "test.parent"}}
	run := eng.Execute(eng.Evaluate(ev, screen))
	if run.Completed() || cursor(t, run.Screen(), "p.list") != 1 {
		t.Fatalf("child did not pause after acting on the underlying list: %+v", run.Steps())
	}
	done := run.Resume(values.EffectResultEvent{Slot: "awaited", Value: "result"})
	if !done.Completed() || done.Values()["$step.caller"] != "result" {
		t.Fatalf("caller did not resume after the child: %v, %+v", done.Completed(), done.Values())
	}
}

func TestModeBindingsHonorLocalOverridesAndInheritedRules(t *testing.T) {
	cat := catalogOf(
		[]values.VerbSpec{{ID: "outline.top", NounKind: "outline", ComposedOf: []values.StepSpec{{Verb: "list.top"}}}},
		values.BindingRule{NounKind: "list", Mode: "browse", Keys: []string{"g", "g"}, Unbind: true},
		bind("list", "browse", "list.down", "j"),
		bind("list", "outline", "outline.top", "g", "g"),
		values.BindingRule{NounKind: "list", Mode: "outline", Keys: []string{"/"}, Unbind: true},
		bind("list", "browse", "list.filter", "/"),
	)
	eng := actions.New(cat, nil, nil)
	region := values.NewRegion(values.RegionSpec{
		ID: "items", Kind: values.RegionList, Mode: "outline", BaseMode: "browse",
		Nav: values.NewNav("Tasks", tasks(3)),
	})
	screen := screenOf(values.NewPage(values.PageSpec{Regions: []values.Region{region}}))

	mustCommand(t, eng.Evaluate(key("j"), screen), "list.down")
	pending := eng.Evaluate(key("g"), screen)
	mustCommand(t, eng.Evaluate(key("g"), pending.Screen()), "outline.top")
	if ev := eng.Evaluate(key("/"), screen); ev.Ready() {
		t.Fatalf("inherited filter remained bound after the local unbind: %+v", ev)
	}
}
