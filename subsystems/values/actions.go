package values

import (
	"maps"
	"slices"
	"time"
)

// InputEvent is any input entering actions.Evaluate.
type InputEvent interface{ isInputEvent() }

// KeyEvent represents one keyboard event.
type KeyEvent struct {
	Key  string
	Text string
}

// TimeoutEvent fires when a Pending Chord's PrefixTimeout elapses.
type TimeoutEvent struct {
	Token uint64
}

// EffectResultEvent delivers the output of an async Effect back to ActionRun.
type EffectResultEvent struct {
	RunID string
	Slot  string
	Value any
	Err   error
}

// CommandEvent invokes a verb directly (CLI, MCP, palette, tests).
type CommandEvent struct {
	Command Command
}

// SettleEvent fires when a previewSettle Effect's Delay elapses: the
// debounced preview in RegionID may now load Kind, if Token is still the
// one it is waiting on.
type SettleEvent struct {
	RegionID string
	Kind     string
	Token    uint64
}

func (SettleEvent) isInputEvent()       {}
func (KeyEvent) isInputEvent()          {}
func (TimeoutEvent) isInputEvent()      {}
func (EffectResultEvent) isInputEvent() {}
func (CommandEvent) isInputEvent()      {}

// Outcome classifies the result of evaluating an InputEvent.
type Outcome uint8

const (
	OutcomeUnmatched Outcome = iota
	OutcomeMatched
	OutcomePending
	OutcomeCancelled
	OutcomePassThrough
)

// String returns the human name of Outcome.
func (o Outcome) String() string {
	switch o {
	case OutcomeMatched:
		return "Matched"
	case OutcomePending:
		return "Pending"
	case OutcomeCancelled:
		return "Cancelled"
	case OutcomePassThrough:
		return "PassThrough"
	default:
		return "Unmatched"
	}
}

// Capable is implemented by every interactive Value Object (TextInput, Table, Record, Page, Screen, App).
type Capable interface {
	NounKind() string
	LocalMode() string
	Ref() Ref
	Capabilities() []Capability
}

// Capability is one live Noun.method offered by an object instance for its current state.
type Capability struct {
	Name  string
	Hint  string
	Owner Ref
	Apply func(RunState, Args) RunState
}

// Command is one resolved verb invocation.
type Command struct {
	Verb  string `json:"verb"`
	Args  Args   `json:"args,omitempty"`
	Owner Ref    `json:"owner,omitempty"`
	Count int    `json:"count,omitempty"`
}

// LiveBinding is one active binding entry produced by walking Child -> Parent -> Top Z -> App.
type LiveBinding struct {
	Keys       []string
	Class      string
	Rule       BindingRule
	Capability Capability
	Depth      int // 0 = focused leaf; capture precedes the ordinary depth walk
	Capture    bool
	ShadowedBy *Ref // non-nil when an earlier claim or exclusive scope blocks the binding
}

// ResponderChain is the walked live capability table (drives BOTH dispatch and ? Help).
type ResponderChain struct {
	path     []Capable
	byName   map[string]Capability // first object to claim "Noun.method" wins
	bindings []LiveBinding
	shadowed []LiveBinding
}

// NewResponderChain constructs a ResponderChain (inputs are cloned).
func NewResponderChain(path []Capable, byName map[string]Capability, bindings, shadowed []LiveBinding) ResponderChain {
	return ResponderChain{
		path:     slices.Clone(path),
		byName:   maps.Clone(byName),
		bindings: slices.Clone(bindings),
		shadowed: slices.Clone(shadowed),
	}
}

func (rc ResponderChain) Path() []Capable         { return slices.Clone(rc.path) }
func (rc ResponderChain) Bindings() []LiveBinding { return slices.Clone(rc.bindings) }
func (rc ResponderChain) Shadowed() []LiveBinding { return slices.Clone(rc.shadowed) }

// Lookup finds the winning Capability for a Noun.method name.
func (rc ResponderChain) Lookup(verb string) (Capability, bool) {
	c, ok := rc.byName[verb]
	return c, ok
}

// OwnedCapability resolves an explicitly selected responder's live capability.
func (rc ResponderChain) OwnedCapability(verb string, owner Ref) (Capability, bool) {
	for _, responder := range rc.path {
		if responder.Ref() != owner {
			continue
		}
		for _, capability := range responder.Capabilities() {
			if capability.Name == verb {
				return capability, true
			}
		}
	}
	return Capability{}, false
}

// Help orders the resolved bindings by responder depth, independently of
// dispatch precedence for capture and exact keys.
func (rc ResponderChain) Help() []LiveBinding {
	bindings := rc.Bindings()
	slices.SortStableFunc(bindings, func(a, b LiveBinding) int { return a.Depth - b.Depth })
	return bindings
}

// Hints returns formatted key hints for the footer / ? Help bar.
func (rc ResponderChain) Hints() []Hint {
	out := make([]Hint, 0, len(rc.bindings))
	for _, lb := range rc.bindings {
		label := lb.Rule.Hint
		if label == "" {
			label = lb.Capability.Hint
		}
		if label == "" {
			label = lb.Capability.Name
		}
		keyLabel := lb.Class
		if len(lb.Keys) > 0 {
			keyLabel = joinKeys(lb.Keys)
		}
		out = append(out, Hint{Key: keyLabel, Label: label, Target: lb.Capability.Owner})
	}
	return out
}

func joinKeys(keys []string) string {
	out := ""
	for i, k := range keys {
		if i > 0 {
			out += " "
		}
		out += k
	}
	return out
}

// Chord is the pure value object for in-flight multi-key sequences and ambiguous fallback.
type Chord struct {
	keys      []string
	fallback  *Command
	character *Command
	nextKeys  map[string]LiveBinding
	token     uint64
}

func (c Chord) Keys() []string                   { return slices.Clone(c.keys) }
func (c Chord) NextKeys() map[string]LiveBinding { return maps.Clone(c.nextKeys) }
func (c Chord) Token() uint64                    { return c.token }

// Fallback returns the command fired when the sequence breaks or times out.
func (c Chord) Fallback() (Command, bool) {
	if c.fallback == nil {
		return Command{}, false
	}
	return *c.fallback, true
}

// Extend appends key, advances the Token, replaces the continuation table,
// and adopts fallback when non-nil (otherwise keeps the existing fallback).
func (c Chord) Extend(key string, fallback *Command, nextKeys map[string]LiveBinding) Chord {
	next := Chord{
		keys:     append(slices.Clone(c.keys), key),
		fallback: c.fallback,
		nextKeys: maps.Clone(nextKeys),
		token:    c.token + 1,
	}
	if fallback != nil {
		fb := *fallback
		next.fallback = &fb
	}
	return next
}

// AwaitCharacter stores a resolved command until the next printable rune arrives.
func (c Chord) AwaitCharacter(key string, command Command) Chord {
	command.Args = maps.Clone(command.Args)
	return Chord{keys: append(slices.Clone(c.keys), key), character: &command, token: c.token + 1}
}

// CharacterCommand returns the pending command without sharing its argument map.
func (c Chord) CharacterCommand() (Command, bool) {
	if c.character == nil {
		return Command{}, false
	}
	command := *c.character
	command.Args = maps.Clone(command.Args)
	return command, true
}

// Idle reports whether no multi-key sequence is in flight.
func (c Chord) Idle() bool { return len(c.keys) == 0 }

// Clear resets the Chord while preserving its monotonic Token counter.
func (c Chord) Clear() Chord { return Chord{token: c.token} }

// Hints returns which-key continuation hints for an active Chord.
func (c Chord) Hints() []Hint {
	if command, ok := c.CharacterCommand(); ok {
		return []Hint{{Key: joinKeys(c.keys) + "<char>", Label: "type a character; esc cancels", Target: command.Owner}}
	}
	out := make([]Hint, 0, len(c.nextKeys))
	for k, lb := range c.nextKeys {
		label := lb.Rule.Hint
		if label == "" {
			label = lb.Capability.Hint
		}
		if label == "" {
			label = lb.Capability.Name
		}
		out = append(out, Hint{Key: k, Label: label, Target: lb.Capability.Owner})
	}
	return out
}

// Candidate records one binding considered during key resolution for debugging.
type Candidate struct {
	Rule   BindingRule
	Depth  int
	Active bool
}

// KeyTrace preserves full debugging context for one resolved key.
type KeyTrace struct {
	Key        string
	Prefix     []string
	Outcome    Outcome
	Winner     *LiveBinding
	Candidates []Candidate
	Note       string
}

// Effect represents one side effect emitted outside pure Value Objects.
type Effect struct {
	Kind    string // "timeout" | "passToWidget" | "pty.attach" | "pty.detach" | "pty.resize" | "pty.send" | "pty.spawn" | "async" | "previewSettle"
	Token   uint64
	NodeID  string
	Delay   time.Duration // how long to wait before delivering the effect's event
	Ref     Ref           // what the effect is about (previewSettle: Ref.Kind is the noun kind to load)
	PaneID  string
	Key     KeyEvent
	Width   int
	Height  int
	Slot    string
	Payload Map
}

// StepTrace records one atomic step executed during an ActionRun.
type StepTrace struct {
	Verb    string
	Owner   Ref
	Skipped bool
	Err     string
}

// RunState is the immutable value object threaded across composedOf steps.
type RunState struct {
	screen     Screen
	values     Map
	effects    []Effect
	steps      []StepTrace
	err        error
	invocation *Command
}

// NewRunState constructs a RunState over screen seeded with initial values.
func NewRunState(screen Screen, initial Map) RunState {
	return RunState{screen: screen, values: maps.Clone(initial)}
}

func (rs RunState) Screen() Screen     { return rs.screen }
func (rs RunState) Values() Map        { return maps.Clone(rs.values) }
func (rs RunState) Effects() []Effect  { return slices.Clone(rs.effects) }
func (rs RunState) Steps() []StepTrace { return slices.Clone(rs.steps) }
func (rs RunState) Err() error         { return rs.err }

// Value returns one threaded value by key.
func (rs RunState) Value(key string) (any, bool) {
	v, ok := rs.values[key]
	return v, ok
}

// WithScreen returns a copy with s.
func (rs RunState) WithScreen(s Screen) RunState { rs.screen = s; return rs }

// Invoke asks the action interpreter to run a command against the updated
// screen before continuing with the remaining steps.
func (rs RunState) Invoke(cmd Command) RunState {
	rs.invocation = &cmd
	return rs
}

func (rs RunState) TakeInvocation() (RunState, Command, bool) {
	if rs.invocation == nil {
		return rs, Command{}, false
	}
	cmd := *rs.invocation
	rs.invocation = nil
	return rs, cmd, true
}

// WithSubject changes the input of a nested command without replacing its
// caller's accumulated values, steps or effects.
func (rs RunState) WithSubject(subject any) RunState {
	rs.values = maps.Clone(rs.values)
	if rs.values == nil {
		rs.values = make(Map)
	}
	rs.values["$subject"] = subject
	return rs
}

// WithValue stores v under "$prev" and (when name != "") "$step.<name>".
func (rs RunState) WithValue(name string, v any) RunState {
	next := make(Map, len(rs.values)+2)
	maps.Copy(next, rs.values)
	next["$prev"] = v
	if name != "" {
		next["$step."+name] = v
	}
	rs.values = next
	return rs
}

// WithEffect appends one or more side effects.
func (rs RunState) WithEffect(fx ...Effect) RunState {
	rs.effects = append(slices.Clone(rs.effects), fx...)
	return rs
}

// WithStep appends one StepTrace entry.
func (rs RunState) WithStep(st StepTrace) RunState {
	rs.steps = append(slices.Clone(rs.steps), st)
	return rs
}

// Fail records an error and short-circuits remaining steps.
func (rs RunState) Fail(err error) RunState { rs.err = err; return rs }

// Evaluation is the rich result object returned by actions.Evaluate(ev, screen).
type Evaluation struct {
	outcome   Outcome
	screen    Screen
	command   *Command
	replay    bool
	timeoutFx *Effect
	chain     ResponderChain
	trace     KeyTrace
}

// NewEvaluation constructs an Evaluation result object.
func NewEvaluation(outcome Outcome, screen Screen, cmd *Command, replay bool, timeoutFx *Effect, chain ResponderChain, trace KeyTrace) Evaluation {
	return Evaluation{
		outcome:   outcome,
		screen:    screen,
		command:   cmd,
		replay:    replay,
		timeoutFx: timeoutFx,
		chain:     chain,
		trace:     trace,
	}
}

func (e Evaluation) Outcome() Outcome        { return e.outcome }
func (e Evaluation) Ready() bool             { return e.outcome == OutcomeMatched && e.command != nil }
func (e Evaluation) Pending() bool           { return e.outcome == OutcomePending }
func (e Evaluation) PassThrough() bool       { return e.outcome == OutcomePassThrough }
func (e Evaluation) NeedsReplay() bool       { return e.replay }
func (e Evaluation) Screen() Screen          { return e.screen }
func (e Evaluation) Chain() ResponderChain   { return e.chain }
func (e Evaluation) Help() []LiveBinding     { return e.chain.Help() }
func (e Evaluation) Shadowed() []LiveBinding { return e.chain.Shadowed() }
func (e Evaluation) Trace() KeyTrace         { return e.trace }

// PassThroughEffect delivers an unmatched key to the focused widget.
func (e Evaluation) PassThroughEffect(ev InputEvent) (Effect, bool) {
	key, ok := ev.(KeyEvent)
	if !ok || !e.PassThrough() {
		return Effect{}, false
	}
	if paneID := e.Screen().TerminalInputPane(); paneID != "" {
		return Effect{Kind: "pty.send", PaneID: paneID, Key: key}, true
	}
	return Effect{Kind: "passToWidget", NodeID: e.Screen().Top().Page().FocusID(), Key: key}, true
}

// Command returns the resolved Command when Ready().
func (e Evaluation) Command() (Command, bool) {
	if e.command == nil {
		return Command{}, false
	}
	return *e.command, true
}

// TimeoutEffect returns the timer Effect when Pending().
func (e Evaluation) TimeoutEffect() (Effect, bool) {
	if e.timeoutFx == nil {
		return Effect{}, false
	}
	return *e.timeoutFx, true
}

// ActionRun is the accumulating result object returned by actions.Execute(eval) / actions.Cancel(run).
type ActionRun struct {
	state     RunState
	completed bool
	cancelled bool
	resumeFn  func(RunState, EffectResultEvent) ActionRun
}

// NewActionRun constructs an ActionRun result object.
func NewActionRun(state RunState, completed bool, resumeFn func(RunState, EffectResultEvent) ActionRun) ActionRun {
	return ActionRun{state: state, completed: completed, resumeFn: resumeFn}
}

func (r ActionRun) Screen() Screen     { return r.state.Screen() }
func (r ActionRun) Values() Map        { return r.state.Values() }
func (r ActionRun) Effects() []Effect  { return r.state.Effects() }
func (r ActionRun) Steps() []StepTrace { return r.state.Steps() }
func (r ActionRun) Completed() bool    { return r.completed }
func (r ActionRun) Cancelled() bool    { return r.cancelled }
func (r ActionRun) Failed() bool       { return r.state.Err() != nil }
func (r ActionRun) Err() error         { return r.state.Err() }
func (r ActionRun) State() RunState    { return r.state }

// ErrorToast converts the run's error into a Toast notification.
func (r ActionRun) ErrorToast() Toast { return ErrorToast(r.Err()) }

// Resume continues an ActionRun after an async Effect completes.
func (r ActionRun) Resume(ev EffectResultEvent) ActionRun {
	if r.resumeFn == nil {
		return r
	}
	return r.resumeFn(r.state, ev)
}

// MarkCancelled returns a cancelled copy of ActionRun.
func (r ActionRun) MarkCancelled() ActionRun {
	r.cancelled = true
	r.completed = true
	return r
}
